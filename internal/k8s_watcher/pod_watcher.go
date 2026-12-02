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
	k8slabels "k8s.io/apimachinery/pkg/labels"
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
	// IngressProviderLabelSelectors selects pods that provide ingress (e.g. the
	// higress gateway). A pod must match every selector. When empty, no pod is
	// treated as an ingress provider.
	IngressProviderLabelSelectors []string
	// IngressProviderNamespaces optionally restricts ingress provider pods to
	// these namespaces. When empty, any namespace is allowed.
	IngressProviderNamespaces []string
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
	// keep the ingress provider address set in sync with the current pod state
	if w.isIngressProviderPod(&pod) {
		if err := w.RegisterIngressProviderAddr(addr); err != nil {
			return ctrl.Result{}, err
		}
	} else if err := w.UnregisterIngressProviderAddr(addr); err != nil {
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

// isIngressProviderPod reports whether the pod matches the configured ingress
// provider namespace and label selectors. Malformed selectors never match so
// that a typo cannot accidentally mark arbitrary pods as ingress providers.
func (w *PodWatcher) isIngressProviderPod(pod *corev1.Pod) bool {
	if pod == nil || len(w.IngressProviderLabelSelectors) == 0 {
		return false
	}
	if len(w.IngressProviderNamespaces) > 0 && !slices.Contains(w.IngressProviderNamespaces, pod.Namespace) {
		return false
	}
	podLabels := k8slabels.Set(pod.GetLabels())
	matched := false
	for _, selectorStr := range w.IngressProviderLabelSelectors {
		if selectorStr == "" {
			continue
		}
		selector, err := k8slabels.Parse(selectorStr)
		if err != nil {
			w.Errorf("invalid ingress provider label selector %q: %v", selectorStr, err)
			return false
		}
		if !selector.Matches(podLabels) {
			return false
		}
		matched = true
	}
	return matched
}

// updateEventFilter enqueues a pod when its IP changes, or when it starts or
// stops being an ingress provider without changing its IP.
func (w *PodWatcher) updateEventFilter(ue event.UpdateEvent) bool {
	oldPod, oldOK := ue.ObjectOld.(*corev1.Pod)
	if !oldOK || oldPod == nil {
		return false
	}
	newPod, newOK := ue.ObjectNew.(*corev1.Pod)
	if !newOK || newPod == nil {
		return false
	}
	if oldPod.Status.PodIP != newPod.Status.PodIP {
		return true
	}
	return w.isIngressProviderPod(oldPod) != w.isIngressProviderPod(newPod)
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
