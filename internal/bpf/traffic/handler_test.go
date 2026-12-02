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
	ingressAddrs map[string]struct{}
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

func (c *handlerTestClassifier) IsIngressProviderAddr(addr string) (bool, error) {
	_, isProvider := c.ingressAddrs[addr]
	return isProvider, nil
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
	nodeAddr       = "192.0.2.10"
	worldAddr      = "8.8.8.8"
)

// newPodEgressHandler builds a handler whose backend pod has port 8080
// registered as an ingress-exposed port, and whose destination is dstAddr with
// the given address type. dstIsIngressProvider marks dstAddr as an ingress
// provider pod address.
func newPodEgressHandler(t *testing.T, dstAddr string, dstAddrType modules.AddrType, dstIsIngressProvider bool) (*TrafficEventHandler, *recordingTrafficStore) {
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
		nodePorts: map[string]map[uint32]struct{}{},
	}
	if dstIsIngressProvider {
		classifier.ingressAddrs = map[string]struct{}{dstAddr: {}}
	} else {
		classifier.ingressAddrs = map[string]struct{}{}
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

// useNodePortOnly re-registers the backend port as a node port instead of an
// ingress-exposed port.
func useNodePortOnly(h *TrafficEventHandler) {
	classifier := h.Classifier.(*handlerTestClassifier)
	classifier.exposedPorts = map[string]map[uint32]struct{}{}
	classifier.nodePorts = map[string]map[uint32]struct{}{backendPodAddr: {8080: {}}}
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
	h, store := newPodEgressHandler(t, gatewayPodAddr, modules.AddrTypePod, true)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, gatewayPodAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, "10.0.0.2/src:port-8080", records[0].hash)
	assert.Equal(t, "src:port-8080", records[0].meta.TrafficTag)
	assert.Equal(t, "backend", records[0].meta.PodName)
	assert.Equal(t, uint64(100), records[0].metric.SentBytes)
}

func TestHandlePodEgressItemSkipsOrdinaryPodTraffic(t *testing.T) {
	h, store := newPodEgressHandler(t, gatewayPodAddr, modules.AddrTypePod, false)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, gatewayPodAddr, 100)))

	assert.Empty(t, store.podTraffic(), "pod-to-pod traffic must not be accounted")
}

func TestHandlePodEgressItemRequiresExposedPortForIngressProvider(t *testing.T) {
	h, store := newPodEgressHandler(t, gatewayPodAddr, modules.AddrTypePod, true)
	h.Classifier.(*handlerTestClassifier).exposedPorts = map[string]map[uint32]struct{}{}

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, gatewayPodAddr, 100)))

	assert.Empty(t, store.podTraffic(), "traffic to an ingress provider must still come from an ingress-exposed port")
}

func TestHandlePodEgressItemSkipsNodePortTrafficToIngressProvider(t *testing.T) {
	h, store := newPodEgressHandler(t, gatewayPodAddr, modules.AddrTypePod, true)
	useNodePortOnly(h)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, gatewayPodAddr, 100)))

	assert.Empty(t, store.podTraffic(), "nodeport traffic must not be treated as ingress traffic just because its destination is an ingress provider pod")
}

func TestHandlePodEgressItemAccountsNodePortTrafficToNode(t *testing.T) {
	h, store := newPodEgressHandler(t, nodeAddr, modules.AddrTypeNode, false)
	useNodePortOnly(h)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, nodeAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, "10.0.0.2/src:port-8080", records[0].hash)
	assert.Equal(t, "src:port-8080", records[0].meta.TrafficTag)
}

func TestHandlePodEgressItemKeepsWorldTraffic(t *testing.T) {
	h, store := newPodEgressHandler(t, worldAddr, modules.AddrTypeWorld, true)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, worldAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, "10.0.0.2/dst:world", records[0].hash)
	assert.Equal(t, "dst:world", records[0].meta.TrafficTag)
}

func TestHandlePodEgressItemRequiresPodTypeForIngressProvider(t *testing.T) {
	// hostPort mode: an ingress provider destination that is not classified as
	// a pod address must not fall back to the host network mode
	h, store := newPodEgressHandler(t, nodeAddr, modules.AddrTypeNode, true)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, nodeAddr, 100)))

	assert.Empty(t, store.podTraffic(), "ingress traffic in hostPort mode must be destined for a pod address")
}

func TestHandlePodEgressItemAccountsHostNetworkIngressTraffic(t *testing.T) {
	// host network mode: the ingress controller is a non-pod address
	h, store := newPodEgressHandler(t, nodeAddr, modules.AddrTypeNode, false)

	require.NoError(t, h.handlePodEgressItem(context.Background(), podEgressItem(backendPodAddr, 8080, nodeAddr, 100)))

	records := store.podTraffic()
	require.Len(t, records, 1)
	assert.Equal(t, "10.0.0.2/src:port-8080", records[0].hash)
	assert.Equal(t, "src:port-8080", records[0].meta.TrafficTag)
}
