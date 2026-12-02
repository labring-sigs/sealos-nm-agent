package traffic

import (
	"context"
	"sync"
	"testing"

	structsapi "github.com/dinoallo/sealos-networkmanager-agent/api/structs"
	"github.com/dinoallo/sealos-networkmanager-agent/modules"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// handlerTestClassifier only implements what the pod egress handler uses; the
// embedded nil interface makes any unexpected call panic loudly.
type handlerTestClassifier struct {
	modules.Classifier
	addrTypes    map[string]modules.AddrType
	podMeta      map[string]structsapi.PodMeta
	exposedPorts map[string]map[uint32]struct{}
	nodePorts    map[string]map[uint32]struct{}
	gatewayPods  map[string][]modules.GatewayPodPolicy
}

func (c *handlerTestClassifier) GetAddrType(addr string) (modules.AddrType, error) {
	addrType, ok := c.addrTypes[addr]
	if !ok {
		return modules.AddrTypeUnknown, nil
	}
	return addrType, nil
}

func (c *handlerTestClassifier) GetPodMeta(addr string) (structsapi.PodMeta, bool) {
	podMeta, ok := c.podMeta[addr]
	return podMeta, ok
}

func (c *handlerTestClassifier) IsPortExposed(podAddr string, podPort uint32) (bool, error) {
	_, exposed := c.exposedPorts[podAddr][podPort]
	return exposed, nil
}

func (c *handlerTestClassifier) IsPortNodePort(podAddr string, podPort uint32) (bool, error) {
	_, nodePort := c.nodePorts[podAddr][podPort]
	return nodePort, nil
}

func (c *handlerTestClassifier) GetGatewayPodPolicies(addr string) ([]modules.GatewayPodPolicy, bool, error) {
	policies, isGateway := c.gatewayPods[addr]
	return policies, isGateway, nil
}

type recordedPodTraffic struct {
	hash   string
	meta   structsapi.PodTrafficMeta
	metric structsapi.PodMetric
}

type recordingTrafficStore struct {
	mu      sync.Mutex
	records []recordedPodTraffic
}

func (s *recordingTrafficStore) UpdatePodTraffic(_ context.Context, hash string, meta structsapi.PodTrafficMeta, metric structsapi.PodMetric) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, recordedPodTraffic{hash: hash, meta: meta, metric: metric})
	return nil
}

func (s *recordingTrafficStore) UpdateHostTraffic(context.Context, string, structsapi.HostTrafficMeta, structsapi.HostTrafficMetric) error {
	return nil
}

func (s *recordingTrafficStore) CleanupExpiredTraffic(context.Context) error {
	return nil
}

func (s *recordingTrafficStore) podTraffic() []recordedPodTraffic {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedPodTraffic(nil), s.records...)
}

const (
	backendPodAddr = "10.0.0.2"
	gatewayPodAddr = "10.0.0.3"
	sshgatePodAddr = "10.0.0.4"
	nodeAddr       = "192.0.2.10"
	worldAddr      = "8.8.8.8"
)

// exposedIngressPolicy mirrors the default Higress rule: only responses from
// Ingress-exposed ports are accounted.
var exposedIngressPolicy = modules.GatewayPodPolicy{RequireExposedPort: true}

// sshgatePolicy mirrors the default DevBox sshgate rule: responses from source
// port 22 are accounted regardless of Ingress exposure.
func sshgatePolicy() modules.GatewayPodPolicy {
	return modules.GatewayPodPolicy{SrcPorts: map[uint32]struct{}{22: {}}}
}

func sshgateAnyPortPolicy() modules.GatewayPodPolicy {
	return modules.GatewayPodPolicy{}
}

// newPodEgressHandler builds a handler whose backend pod has port 8080
// registered as an ingress-exposed port. dstAddr gets dstAddrType and the given
// gateway policies (nil/absent means an ordinary pod, not a gateway).
func newPodEgressHandler(t *testing.T, dstAddr string, dstAddrType modules.AddrType, gatewayPolicies ...[]modules.GatewayPodPolicy) (*TrafficEventHandler, *recordingTrafficStore) {
	t.Helper()
	classifier := &handlerTestClassifier{
		addrTypes: map[string]modules.AddrType{
			backendPodAddr: modules.AddrTypePod,
			dstAddr:        dstAddrType,
			worldAddr:      modules.AddrTypeWorld,
		},
		podMeta: map[string]structsapi.PodMeta{
			backendPodAddr: {Name: "backend", Namespace: "app"},
		},
		exposedPorts: map[string]map[uint32]struct{}{
			backendPodAddr: {8080: {}},
		},
		nodePorts:   map[string]map[uint32]struct{}{},
		gatewayPods: map[string][]modules.GatewayPodPolicy{},
	}
	if len(gatewayPolicies) > 0 && len(gatewayPolicies[0]) > 0 {
		classifier.gatewayPods[dstAddr] = gatewayPolicies[0]
	}
	store := &recordingTrafficStore{}
	h := &TrafficEventHandler{
		TrafficEventHandlerParams: TrafficEventHandlerParams{
			TrafficStore: store,
			Classifier:   classifier,
		},
	}
	return h, store
}

// handlerTestClassifierOf extracts the test classifier. It panics on a foreign
// classifier so a wiring mistake fails the test instead of silently passing.
func handlerTestClassifierOf(h *TrafficEventHandler) *handlerTestClassifier {
	classifier, ok := h.Classifier.(*handlerTestClassifier)
	if !ok || classifier == nil {
		panic("handler classifier must be a *handlerTestClassifier in tests")
	}
	return classifier
}

// useNodePortOnly re-registers the backend port as a node port instead of an
// ingress-exposed port.
func useNodePortOnly(h *TrafficEventHandler) {
	classifier := handlerTestClassifierOf(h)
	classifier.exposedPorts = map[string]map[uint32]struct{}{}
	classifier.nodePorts = map[string]map[uint32]struct{}{backendPodAddr: {8080: {}}}
}

// clearExposedPorts removes the ingress-exposed port registration from the
// backend pod.
func clearExposedPorts(h *TrafficEventHandler) {
	classifier := handlerTestClassifierOf(h)
	classifier.exposedPorts = map[string]map[uint32]struct{}{}
}

func podEgressItem(srcAddr string, srcPort uint32, dstAddr string, bytes uint32) *structsapi.RawTraffic {
	return &structsapi.RawTraffic{
		Meta: structsapi.RawTrafficMetaData{
			Src: structsapi.RawTrafficAddrInfo{IP: srcAddr, Port: srcPort},
			Dst: structsapi.RawTrafficAddrInfo{IP: dstAddr},
		},
		DataBytes: bytes,
	}
}

func TestHandlePodEgressItemAccountsTrafficToIngressProvider(t *testing.T) {
	h, store := newPodEgressHandler(t, gatewayPodAddr, modules.AddrTypePod, []modules.GatewayPodPolicy{exposedIngressPolicy})

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, gatewayPodAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, "10.0.0.2/src:port-8080", records[0].hash)
	assert.Equal(t, "src:port-8080", records[0].meta.TrafficTag)
	assert.Equal(t, "backend", records[0].meta.PodName)
	assert.Equal(t, uint64(100), records[0].metric.SentBytes)
}

func TestHandlePodEgressItemSkipsOrdinaryPodTraffic(t *testing.T) {
	h, store := newPodEgressHandler(t, gatewayPodAddr, modules.AddrTypePod)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, gatewayPodAddr, 100)))

	assert.Empty(t, store.podTraffic(), "pod-to-pod traffic must not be accounted")
}

func TestHandlePodEgressItemSkipsGatewayPodWithoutPolicies(t *testing.T) {
	// A gateway pod whose policies were not (yet) registered behaves like an
	// ordinary pod.
	h, store := newPodEgressHandler(t, gatewayPodAddr, modules.AddrTypePod, []modules.GatewayPodPolicy{})

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, gatewayPodAddr, 100)))

	assert.Empty(t, store.podTraffic())
}

func TestHandlePodEgressItemRequiresExposedPortForIngressProvider(t *testing.T) {
	h, store := newPodEgressHandler(t, gatewayPodAddr, modules.AddrTypePod, []modules.GatewayPodPolicy{exposedIngressPolicy})
	clearExposedPorts(h)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, gatewayPodAddr, 100)))

	assert.Empty(t, store.podTraffic(), "traffic to an ingress provider must still come from an ingress-exposed port")
}

func TestHandlePodEgressItemSkipsNodePortTrafficToIngressProvider(t *testing.T) {
	h, store := newPodEgressHandler(t, gatewayPodAddr, modules.AddrTypePod, []modules.GatewayPodPolicy{exposedIngressPolicy})
	useNodePortOnly(h)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, gatewayPodAddr, 100)))

	assert.Empty(t, store.podTraffic(), "nodeport traffic must not be treated as ingress traffic just because its destination is a gateway pod")
}

func TestHandlePodEgressItemAccountsNodePortTrafficToNode(t *testing.T) {
	h, store := newPodEgressHandler(t, nodeAddr, modules.AddrTypeNode)
	useNodePortOnly(h)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, nodeAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, "10.0.0.2/src:port-8080", records[0].hash)
	assert.Equal(t, "src:port-8080", records[0].meta.TrafficTag)
}

func TestHandlePodEgressItemKeepsWorldTraffic(t *testing.T) {
	h, store := newPodEgressHandler(t, worldAddr, modules.AddrTypeWorld, []modules.GatewayPodPolicy{exposedIngressPolicy})

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, worldAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, "10.0.0.2/dst:world", records[0].hash)
	assert.Equal(t, "dst:world", records[0].meta.TrafficTag)
}

func TestHandlePodEgressItemRequiresPodTypeForIngressProvider(t *testing.T) {
	// hostPort mode: a gateway destination that is not classified as a pod
	// address must not fall back to the host network mode
	h, store := newPodEgressHandler(t, nodeAddr, modules.AddrTypeNode, []modules.GatewayPodPolicy{exposedIngressPolicy})

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, nodeAddr, 100)))

	assert.Empty(t, store.podTraffic(), "gateway traffic in hostPort mode must be destined for a pod address")
}

func TestHandlePodEgressItemAccountsHostNetworkIngressTraffic(t *testing.T) {
	// host network mode: the ingress controller is a non-pod address
	h, store := newPodEgressHandler(t, nodeAddr, modules.AddrTypeNode)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, nodeAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, "10.0.0.2/src:port-8080", records[0].hash)
	assert.Equal(t, "src:port-8080", records[0].meta.TrafficTag)
}

func TestHandlePodEgressItemAccountsSSHGateTrafficFromSrcPort(t *testing.T) {
	// DevBox sshgate: no Ingress exposure, only responses from source port 22.
	h, store := newPodEgressHandler(t, sshgatePodAddr, modules.AddrTypePod, []modules.GatewayPodPolicy{sshgatePolicy()})

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 22, sshgatePodAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, "10.0.0.2/src:port-22", records[0].hash)
	assert.Equal(t, uint64(100), records[0].metric.SentBytes)
}

func TestHandlePodEgressItemSkipsSSHGateTrafficFromOtherPorts(t *testing.T) {
	h, store := newPodEgressHandler(t, sshgatePodAddr, modules.AddrTypePod, []modules.GatewayPodPolicy{sshgatePolicy()})

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, sshgatePodAddr, 100)))

	assert.Empty(t, store.podTraffic(), "non-SSH responses to the sshgate must not be accounted")
}

func TestHandlePodEgressItemSkipsSSHGateTrafficWithoutSrcPortRestrictionPolicy(t *testing.T) {
	// A policy with no restrictions (empty SrcPorts, no RequireExposedPort)
	// accounts any response port.
	h, store := newPodEgressHandler(t, sshgatePodAddr, modules.AddrTypePod, []modules.GatewayPodPolicy{sshgateAnyPortPolicy()})

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, sshgatePodAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, uint64(100), records[0].metric.SentBytes)
}

func TestHandlePodEgressItemRequiresOnlyOnePolicyToMatch(t *testing.T) {
	// Multiple policies are OR-ed; the sshgate-style policy matches even when
	// the ingress-exposed one does not.
	h, store := newPodEgressHandler(t, sshgatePodAddr, modules.AddrTypePod, []modules.GatewayPodPolicy{
		exposedIngressPolicy,
		sshgatePolicy(),
	})

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 22, sshgatePodAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, uint64(100), records[0].metric.SentBytes)
}

func TestHandlePodEgressItemSkipsWhenNoPolicyMatches(t *testing.T) {
	h, store := newPodEgressHandler(t, sshgatePodAddr, modules.AddrTypePod, []modules.GatewayPodPolicy{
		exposedIngressPolicy,
		sshgatePolicy(),
	})
	clearExposedPorts(h)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, sshgatePodAddr, 100)))

	assert.Empty(t, store.podTraffic(), "traffic that matches no gateway policy must not be accounted")
}

func TestGatewayPodPolicyMatches(t *testing.T) {
	assert.True(t, exposedIngressPolicy.Matches(8080, true))
	assert.False(t, exposedIngressPolicy.Matches(8080, false))
	assert.False(t, exposedIngressPolicy.Matches(22, true))

	assert.True(t, sshgatePolicy().Matches(22, false))
	assert.True(t, sshgatePolicy().Matches(22, true))
	assert.False(t, sshgatePolicy().Matches(8080, true))

	assert.True(t, sshgateAnyPortPolicy().Matches(12345, false))
}

func TestGatewayPodPolicyEqual(t *testing.T) {
	a := sshgatePolicy()
	b := sshgatePolicy()
	assert.True(t, a.Equal(b))

	b.SrcPorts[2222] = struct{}{}
	assert.False(t, a.Equal(b))

	c := modules.GatewayPodPolicy{RequireExposedPort: true}
	assert.False(t, sshgatePolicy().Equal(c))
	assert.True(t, c.Equal(modules.GatewayPodPolicy{RequireExposedPort: true}))
}
