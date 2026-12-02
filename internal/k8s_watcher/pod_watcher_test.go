package k8s_watcher

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/dinoallo/sealos-networkmanager-agent/api/structs"
	"github.com/dinoallo/sealos-networkmanager-agent/internal/conf"
	zaplog "github.com/dinoallo/sealos-networkmanager-agent/pkg/log/zap"
	"github.com/puzpuzpuz/xsync"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"
)

type retryingPodClassifier struct {
	*recordingClassifier
	registerErr   error
	unregisterErr error
	unregistered  []string
}

func (c *retryingPodClassifier) RegisterPod(addr string, meta structs.PodMeta) error {
	if c.registerErr != nil {
		return c.registerErr
	}
	return c.recordingClassifier.RegisterPod(addr, meta)
}

func (c *retryingPodClassifier) UnregisterPod(addr string) error {
	c.unregistered = append(c.unregistered, addr)
	if c.unregisterErr != nil {
		return c.unregisterErr
	}
	return c.recordingClassifier.UnregisterPod(addr)
}

func newRetryingPodWatcher(t *testing.T) (*PodWatcher, *retryingPodClassifier, ctrl.Request) {
	t.Helper()
	scheme := k8sruntime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "pod", Namespace: "default"},
		Status:     corev1.PodStatus{PodIP: "10.0.0.2", HostIP: "192.0.2.1"},
	}
	k8sClient := fake.NewClientBuilder().WithScheme(scheme).
		WithStatusSubresource(&corev1.Pod{}).WithObjects(pod).Build()
	classifier := &retryingPodClassifier{recordingClassifier: newRecordingClassifier()}
	watcher := &PodWatcher{
		podAddrs: xsync.NewMapOf[string](),
		PodWatcherParams: PodWatcherParams{
			Client: k8sClient, Classifier: classifier,
		},
	}
	return watcher, classifier, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(pod)}
}

func TestPodWatcherRetriesAddressChange(t *testing.T) {
	ctx := context.Background()
	w, classifier, req := newRetryingPodWatcher(t)
	failure := errors.New("classifier unavailable")

	classifier.registerErr = failure
	_, err := w.Reconcile(ctx, req)
	require.ErrorIs(t, err, failure)
	require.False(t, classifier.hasPod("10.0.0.2"))
	require.Zero(t, w.podAddrs.Size())

	classifier.registerErr = nil
	_, err = w.Reconcile(ctx, req)
	require.NoError(t, err)
	require.True(t, classifier.hasPod("10.0.0.2"))

	updatePodIP(t, w.Client, req.NamespacedName, "10.0.0.3")
	classifier.unregisterErr = failure
	_, err = w.Reconcile(ctx, req)
	require.ErrorIs(t, err, failure)
	require.True(t, classifier.hasPod("10.0.0.2"))
	require.False(t, classifier.hasPod("10.0.0.3"))
	addr, tracked := w.podAddrs.Load(req.NamespacedName.String())
	require.True(t, tracked)
	require.Equal(t, "10.0.0.2", addr)

	classifier.unregisterErr = nil
	classifier.registerErr = failure
	_, err = w.Reconcile(ctx, req)
	require.ErrorIs(t, err, failure)
	require.False(t, classifier.hasPod("10.0.0.2"))
	require.False(t, classifier.hasPod("10.0.0.3"))
	require.Zero(t, w.podAddrs.Size())

	classifier.registerErr = nil
	_, err = w.Reconcile(ctx, req)
	require.NoError(t, err)
	require.True(t, classifier.hasPod("10.0.0.3"))
	require.Equal(t, []string{"10.0.0.2", "10.0.0.2"}, classifier.unregistered)

	// An unchanged address must not clear classifier port state by unregistering it.
	_, err = w.Reconcile(ctx, req)
	require.NoError(t, err)
	require.Len(t, classifier.unregistered, 2)
	require.Equal(t, 1, w.podAddrs.Size())
}

func TestPodWatcherRetriesAddressRemoval(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		t.Run(fmt.Sprintf("deleted=%t", deleted), func(t *testing.T) {
			ctx := context.Background()
			w, classifier, req := newRetryingPodWatcher(t)
			_, err := w.Reconcile(ctx, req)
			require.NoError(t, err)
			if deleted {
				require.NoError(t, w.Delete(ctx, &corev1.Pod{
					ObjectMeta: metav1.ObjectMeta{Name: req.Name, Namespace: req.Namespace},
				}))
			} else {
				updatePodIP(t, w.Client, req.NamespacedName, "")
			}
			failure := errors.New("classifier unavailable")
			classifier.unregisterErr = failure
			_, err = w.Reconcile(ctx, req)
			require.ErrorIs(t, err, failure)
			require.True(t, classifier.hasPod("10.0.0.2"))
			require.Equal(t, 1, w.podAddrs.Size())

			classifier.unregisterErr = nil
			_, err = w.Reconcile(ctx, req)
			require.NoError(t, err)
			require.False(t, classifier.hasPod("10.0.0.2"))
			require.Zero(t, w.podAddrs.Size())
			_, err = w.Reconcile(ctx, req)
			require.NoError(t, err)
			require.Len(t, classifier.unregistered, 2)
		})
	}
}

func TestPodWatcherConcurrentKeys(t *testing.T) {
	params, requests := benchmarkPodWatcherParams(t, 100)
	classifier := newRecordingClassifier()
	params.Classifier = classifier
	w, err := NewPodWatcher(params)
	require.NoError(t, err)
	errs := make(chan error, len(requests))
	var wg sync.WaitGroup
	for _, req := range requests {
		wg.Add(1)
		go func(req ctrl.Request) {
			defer wg.Done()
			_, err := w.Reconcile(context.Background(), req)
			errs <- err
		}(req)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.Equal(t, len(requests), w.podAddrs.Size())
	require.Len(t, classifier.pods, len(requests))
}

func updatePodLabels(t *testing.T, k8sClient client.Client, key types.NamespacedName, labels map[string]string) {
	t.Helper()
	var pod corev1.Pod
	require.NoError(t, k8sClient.Get(context.Background(), key, &pod))
	pod.Labels = labels
	require.NoError(t, k8sClient.Update(context.Background(), &pod))
}

var higressGatewayRule = conf.GatewayPodRule{
	Namespace: "ingress",
	Labels:    map[string]string{"app": "higress-gateway"},
}

var sshgateRule = conf.GatewayPodRule{
	Namespace:          "devbox-system",
	Labels:             map[string]string{"app.kubernetes.io/name": "sshgate"},
	RequireExposedPort: ruleNotRequiredExposedPort(),
	SrcPorts:           []uint32{22},
}

func ruleNotRequiredExposedPort() *bool {
	v := false
	return &v
}

func TestPodWatcherTracksGatewayPodAddress(t *testing.T) {
	scheme := k8sruntime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	gatewayPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "higress-gateway",
			Namespace: "ingress",
			Labels:    map[string]string{"app": "higress-gateway"},
		},
		Status: corev1.PodStatus{PodIP: "10.0.0.2", HostIP: "192.0.2.1"},
	}
	plainPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "backend", Namespace: "ingress"},
		Status:     corev1.PodStatus{PodIP: "10.0.0.4", HostIP: "192.0.2.1"},
	}
	otherNamespacePod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "higress-gateway",
			Namespace: "default",
			Labels:    map[string]string{"app": "higress-gateway"},
		},
		Status: corev1.PodStatus{PodIP: "10.0.0.5", HostIP: "192.0.2.1"},
	}
	k8sClient := fake.NewClientBuilder().WithScheme(scheme).
		WithStatusSubresource(&corev1.Pod{}).
		WithObjects(gatewayPod, plainPod, otherNamespacePod).Build()
	classifier := newRecordingClassifier()
	watcher := &PodWatcher{
		podAddrs: xsync.NewMapOf[string](),
		PodWatcherParams: PodWatcherParams{
			Client:      k8sClient,
			Classifier:  classifier,
			GatewayPods: conf.GatewayPodRules{higressGatewayRule},
		},
	}
	ctx := context.Background()
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(gatewayPod)}

	_, err := watcher.Reconcile(ctx, req)
	require.NoError(t, err)
	require.True(t, classifier.hasPod("10.0.0.2"))
	require.True(t, classifier.hasGatewayPod("10.0.0.2"))
	policies, ok, err := classifier.GetGatewayPodPolicies("10.0.0.2")
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, policies, 1)
	require.True(t, policies[0].RequireExposedPort)
	require.Empty(t, policies[0].SrcPorts)

	// pods that do not match the rules or the namespace are not gateway pods
	_, err = watcher.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(plainPod)})
	require.NoError(t, err)
	assert.False(t, classifier.hasGatewayPod("10.0.0.4"))
	_, err = watcher.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(otherNamespacePod)})
	require.NoError(t, err)
	assert.False(t, classifier.hasGatewayPod("10.0.0.5"))

	// an address change must move the gateway pod address
	updatePodIP(t, k8sClient, req.NamespacedName, "10.0.0.3")
	_, err = watcher.Reconcile(ctx, req)
	require.NoError(t, err)
	assert.False(t, classifier.hasGatewayPod("10.0.0.2"))
	assert.True(t, classifier.hasGatewayPod("10.0.0.3"))

	// losing the rule labels must clear the gateway pod address
	updatePodLabels(t, k8sClient, req.NamespacedName, nil)
	_, err = watcher.Reconcile(ctx, req)
	require.NoError(t, err)
	assert.False(t, classifier.hasGatewayPod("10.0.0.3"))
	assert.True(t, classifier.hasPod("10.0.0.3"))

	// deleting the pod must clear it as well
	updatePodLabels(t, k8sClient, req.NamespacedName, map[string]string{"app": "higress-gateway"})
	_, err = watcher.Reconcile(ctx, req)
	require.NoError(t, err)
	require.True(t, classifier.hasGatewayPod("10.0.0.3"))
	require.NoError(t, k8sClient.Delete(ctx, gatewayPod))
	_, err = watcher.Reconcile(ctx, req)
	require.NoError(t, err)
	assert.False(t, classifier.hasGatewayPod("10.0.0.3"))
}

func TestPodWatcherHostNetworkPodIsNotGatewayPod(t *testing.T) {
	// Host-network gateways use the node IP and the host traffic path; they
	// must not register pod addresses as gateway pods.
	scheme := k8sruntime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "higress-gateway",
			Namespace: "ingress",
			Labels:    map[string]string{"app": "higress-gateway"},
		},
		Spec:   corev1.PodSpec{HostNetwork: true},
		Status: corev1.PodStatus{PodIP: "192.0.2.1", HostIP: "192.0.2.1"},
	}
	k8sClient := fake.NewClientBuilder().WithScheme(scheme).
		WithStatusSubresource(&corev1.Pod{}).WithObjects(pod).Build()
	classifier := newRecordingClassifier()
	watcher := &PodWatcher{
		podAddrs: xsync.NewMapOf[string](),
		PodWatcherParams: PodWatcherParams{
			Client:      k8sClient,
			Classifier:  classifier,
			GatewayPods: conf.GatewayPodRules{higressGatewayRule},
		},
	}

	_, err := watcher.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(pod)})
	require.NoError(t, err)
	assert.False(t, classifier.hasGatewayPod("192.0.2.1"))
}

func TestPodWatcherMultipleRulesProduceMultiplePolicies(t *testing.T) {
	scheme := k8sruntime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	// A pod matching two rules at once (e.g. two sshgate variants in one ns).
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "sshgate",
			Namespace: "devbox-system",
			Labels: map[string]string{
				"app.kubernetes.io/name": "sshgate",
				"custom":                 "gw",
			},
		},
		Status: corev1.PodStatus{PodIP: "10.0.0.6", HostIP: "192.0.2.1"},
	}
	k8sClient := fake.NewClientBuilder().WithScheme(scheme).
		WithStatusSubresource(&corev1.Pod{}).WithObjects(pod).Build()
	classifier := newRecordingClassifier()
	watcher := &PodWatcher{
		podAddrs: xsync.NewMapOf[string](),
		PodWatcherParams: PodWatcherParams{
			Client:     k8sClient,
			Classifier: classifier,
			GatewayPods: conf.GatewayPodRules{
				sshgateRule,
				{Labels: map[string]string{"custom": "gw"}},
			},
		},
	}

	_, err := watcher.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(pod)})
	require.NoError(t, err)
	require.True(t, classifier.hasGatewayPod("10.0.0.6"))
	policies, ok, err := classifier.GetGatewayPodPolicies("10.0.0.6")
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, policies, 2)
}

func TestPodWatcherRejectsEmptyLabelRules(t *testing.T) {
	w := &PodWatcher{}
	w.GatewayPods = conf.GatewayPodRules{{Namespace: "higress-system"}}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name: "gateway", Namespace: "higress-system",
		Labels: map[string]string{"app": "higress-gateway"},
	}}
	assert.Empty(t, w.matchGatewayPodPolicies(pod), "rules without labels never match")
}

func TestPodWatcherUpdateEventFilterTracksGatewayPodChanges(t *testing.T) {
	w := &PodWatcher{
		PodWatcherParams: PodWatcherParams{
			GatewayPods: conf.GatewayPodRules{higressGatewayRule},
		},
	}
	plainPod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name: "gateway", Namespace: "ingress",
	}, Status: corev1.PodStatus{PodIP: "10.0.0.2"}}
	providerPod := plainPod.DeepCopy()
	providerPod.Labels = map[string]string{"app": "higress-gateway"}
	otherIPPod := plainPod.DeepCopy()
	otherIPPod.Status.PodIP = "10.0.0.3"

	assert.False(t, w.updateEventFilter(event.UpdateEvent{ObjectOld: plainPod, ObjectNew: plainPod}))
	assert.True(t, w.updateEventFilter(event.UpdateEvent{ObjectOld: plainPod, ObjectNew: providerPod}))
	assert.True(t, w.updateEventFilter(event.UpdateEvent{ObjectOld: providerPod, ObjectNew: plainPod}))
	assert.True(t, w.updateEventFilter(event.UpdateEvent{ObjectOld: plainPod, ObjectNew: otherIPPod}))
	assert.False(t, w.updateEventFilter(event.UpdateEvent{ObjectOld: providerPod, ObjectNew: nil}))
}

func TestPodWatcherUpdateEventFilterTracksHostNetworkChange(t *testing.T) {
	w := &PodWatcher{
		PodWatcherParams: PodWatcherParams{
			GatewayPods: conf.GatewayPodRules{higressGatewayRule},
		},
	}
	podNetPod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name: "gateway", Namespace: "ingress",
		Labels: map[string]string{"app": "higress-gateway"},
	}, Status: corev1.PodStatus{PodIP: "10.0.0.2"}}
	hostNetPod := podNetPod.DeepCopy()
	hostNetPod.Spec.HostNetwork = true

	assert.True(t, w.updateEventFilter(event.UpdateEvent{ObjectOld: podNetPod, ObjectNew: hostNetPod}))
	assert.True(t, w.updateEventFilter(event.UpdateEvent{ObjectOld: hostNetPod, ObjectNew: podNetPod}))
	assert.False(t, w.updateEventFilter(event.UpdateEvent{ObjectOld: podNetPod, ObjectNew: podNetPod}))
}

func TestRuleMatchesPod(t *testing.T) {
	labels := map[string]string{"app": "higress-gateway", "tier": "edge"}

	assert.True(t, ruleMatchesPod(conf.GatewayPodRule{Labels: map[string]string{"app": "higress-gateway"}}, "ingress", labels))
	assert.True(t, ruleMatchesPod(conf.GatewayPodRule{Namespace: "ingress", Labels: map[string]string{"app": "higress-gateway", "tier": "edge"}}, "ingress", labels))
	assert.False(t, ruleMatchesPod(conf.GatewayPodRule{Namespace: "other", Labels: map[string]string{"app": "higress-gateway"}}, "ingress", labels))
	assert.False(t, ruleMatchesPod(conf.GatewayPodRule{Labels: map[string]string{"app": "higress-gateway", "missing": "x"}}, "ingress", labels))
	assert.False(t, ruleMatchesPod(conf.GatewayPodRule{Labels: map[string]string{"app": "other"}}, "ingress", labels))
}

func TestGatewayPodLabelKeys(t *testing.T) {
	rules := conf.GatewayPodRules{
		{Namespace: "a", Labels: map[string]string{"app": "higress-gateway", "b.b": "x"}},
		{Namespace: "b", Labels: map[string]string{"app.kubernetes.io/name": "sshgate", "a.a": "y"}},
	}
	assert.Equal(t, []string{"a.a", "app", "app.kubernetes.io/name", "b.b"}, gatewayPodLabelKeys(rules))
	assert.Empty(t, gatewayPodLabelKeys(nil))
}

func newZapLoggerForTest(t *testing.T) {
	t.Helper()
	_, err := zaplog.NewZap(false)
	require.NoError(t, err)
}
