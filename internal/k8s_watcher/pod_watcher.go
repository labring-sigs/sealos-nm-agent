package k8s_watcher

import (
	"context"
	"slices"

	"github.com/dinoallo/sealos-networkmanager-agent/api/structs"
	"github.com/dinoallo/sealos-networkmanager-agent/internal/conf"
	"github.com/dinoallo/sealos-networkmanager-agent/modules"
	"github.com/dinoallo/sealos-networkmanager-agent/pkg/log"
	podlib "github.com/dinoallo/sealos-networkmanager-agent/pkg/pod"
	"github.com/puzpuzpuz/xsync"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// TODO: add logger
type PodWatcherParams struct {
	ParentLogger log.Logger
	client.Client
	*runtime.Scheme
	modules.Classifier
	conf.PodWatcherConfig
	// GatewayPods lists rules selecting pod-network gateway pods (e.g. Higress
	// gateway or DevBox sshgate). Rules are OR-ed; namespace and labels within
	// a single rule are AND-ed.
	GatewayPods conf.GatewayPodRules
}

type PodWatcher struct {
	log.Logger
	// Each Pod has one tracked Status.PodIP; the workqueue serializes reconciles per key.
	podAddrs *xsync.MapOf[string, string]
	PodWatcherParams
}

func NewPodWatcher(params PodWatcherParams) (*PodWatcher, error) {
	logger, err := params.ParentLogger.WithCompName("pod_watcher")
	if err != nil {
		return nil, err
	}
	return &PodWatcher{
		Logger:           logger,
		podAddrs:         xsync.NewMapOf[string](),
		PodWatcherParams: params,
	}, nil
}

// implements Reconciler
func (w *PodWatcher) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var pod corev1.Pod
	podHash := req.NamespacedName.String()
	if err := w.Get(ctx, req.NamespacedName, &pod); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, w.unregisterPodAddress(podHash, "")
		}
		return ctrl.Result{}, err
	}
	//TODO: support multiple PodIPs
	addr := pod.Status.PodIP
	if addr == "" {
		return ctrl.Result{}, w.unregisterPodAddress(podHash, "")
	}
	labels := pod.GetLabels()
	podType, podTypeName := podlib.GetPodTypeAndTypeName(ctx, labels)
	podMeta := structs.PodMeta{
		Name:      pod.Name,
		Namespace: pod.Namespace,
		Type:      int(podType),
		TypeName:  podTypeName,
		Node:      pod.Status.HostIP,
	}
	if err := w.unregisterPodAddress(podHash, addr); err != nil {
		return ctrl.Result{}, err
	}
	if err := w.RegisterPod(addr, podMeta); err != nil {
		return ctrl.Result{}, err
	}
	// Keep the gateway pod policy table in sync with the current pod state.
	if policies := w.matchGatewayPodPolicies(&pod); len(policies) > 0 {
		if err := w.RegisterGatewayPod(addr, policies); err != nil {
			return ctrl.Result{}, err
		}
	} else if err := w.UnregisterGatewayPod(addr); err != nil {
		return ctrl.Result{}, err
	}
	w.podAddrs.Store(podHash, addr)
	return ctrl.Result{}, nil
}

func (w *PodWatcher) unregisterPodAddress(podHash, currentAddr string) error {
	oldAddr, loaded := w.podAddrs.Load(podHash)
	if !loaded || oldAddr == currentAddr {
		return nil
	}
	if err := w.UnregisterPod(oldAddr); err != nil {
		return err
	}
	w.podAddrs.Delete(podHash)
	return nil
}

// matchGatewayPodPolicies returns the accounting policies of every configured
// gateway rule matching pod. Host-network pods are excluded because they use
// the node IP and are already handled by the host-network traffic path.
func (w *PodWatcher) matchGatewayPodPolicies(pod *corev1.Pod) []modules.GatewayPodPolicy {
	if pod == nil || pod.Spec.HostNetwork || len(w.GatewayPods) == 0 {
		return nil
	}
	podLabels := pod.GetLabels()
	var policies []modules.GatewayPodPolicy
	for _, rule := range w.GatewayPods {
		if !ruleMatchesPod(rule, pod.Namespace, podLabels) {
			continue
		}
		var srcPorts map[uint32]struct{}
		if len(rule.SrcPorts) > 0 {
			srcPorts = make(map[uint32]struct{}, len(rule.SrcPorts))
			for _, port := range rule.SrcPorts {
				srcPorts[port] = struct{}{}
			}
		}
		policies = append(policies, modules.GatewayPodPolicy{
			RequireExposedPort: rule.ShouldRequireExposedPort(),
			SrcPorts:           srcPorts,
		})
	}
	return policies
}

func ruleMatchesPod(rule conf.GatewayPodRule, namespace string, podLabels map[string]string) bool {
	if len(rule.Labels) == 0 {
		return false
	}
	if rule.Namespace != "" && rule.Namespace != namespace {
		return false
	}
	for k, v := range rule.Labels {
		if val, ok := podLabels[k]; !ok || val != v {
			return false
		}
	}
	return true
}

func gatewayPoliciesEqual(a, b []modules.GatewayPodPolicy) bool {
	return slices.EqualFunc(a, b, func(x, y modules.GatewayPodPolicy) bool {
		return x.Equal(y)
	})
}

// updateEventFilter enqueues a pod when its IP, hostNetwork mode, or matched
// gateway policies change.
func (w *PodWatcher) updateEventFilter(ue event.UpdateEvent) bool {
	oldPod, oldOK := ue.ObjectOld.(*corev1.Pod)
	if !oldOK || oldPod == nil {
		return false
	}
	newPod, newOK := ue.ObjectNew.(*corev1.Pod)
	if !newOK || newPod == nil {
		return false
	}
	if oldPod.Status.PodIP != newPod.Status.PodIP || oldPod.Spec.HostNetwork != newPod.Spec.HostNetwork {
		return true
	}
	return !gatewayPoliciesEqual(w.matchGatewayPodPolicies(oldPod), w.matchGatewayPodPolicies(newPod))
}

func (w *PodWatcher) SetupWithManager(mgr ctrl.Manager) error {
	//TODO: configure max concurrent reconciles
	return ctrl.NewControllerManagedBy(mgr).
		For(&corev1.Pod{}).
		WithEventFilter(predicate.Funcs{
			UpdateFunc: w.updateEventFilter,
		}).
		WithOptions(controller.Options{MaxConcurrentReconciles: w.MaxWorker}).
		Complete(w)
}
