package traffic

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/cenkalti/backoff/v4"
	"github.com/cilium/ebpf"
	"github.com/dinoallo/sealos-networkmanager-agent/pkg/log"
	"github.com/puzpuzpuz/xsync"
)

const (
	defaultBindMountPath  = "/run/netns"
	defaultPodFilterPrio  = 1
	defaultHostFilterPrio = 100
	defaultPodMainIf      = "eth0"

	ingressFilterNameForHostDev = "sealos_nm_host_ingress_hook"
	egressFilterNameForHostDev  = "sealos_nm_host_egress_hook"
	ingressFilterNameForPodDev  = "sealos_nm_pod_ingress_hook"
	egressFilterNameForPodDev   = "sealos_nm_pod_egress_hook"
)

var (
	ErrCheckingNetNsExists = errors.New("failed to check if the netns exists")
	ErrHostTrafficDisabled = errors.New("host traffic is disabled")
	ErrHostNetnsNotSet     = errors.New("host netns path is not set")
)

type TrafficHookerParams struct {
	ParentLogger      log.Logger
	TrafficObjs       *trafficObjects
	MaxWorkerCount    int
	MaxUpdateRetries  uint64
	EnableHostTraffic bool
	HostNetnsPath     string
}

type TrafficHooker struct {
	log.Logger
	hostNetNsEntry *NetNsEntry
	netNsEntries   *xsync.MapOf[string, *NetNsEntry]
	netNsMu        sync.Mutex
	TrafficHookerParams
}

// podTrafficObjects limits collection loading to the objects used when host
// traffic is disabled. CollectionSpec.LoadAndAssign only loads requested
// objects and their dependencies, so the unused host ring buffer is never
// created in the kernel.
type podTrafficObjects struct {
	SealosFromContainer        *ebpf.Program `ebpf:"sealos_from_container"`
	FromContainerTrafficEvents *ebpf.Map     `ebpf:"from_container_traffic_events"`
	FromContainerTrafficNotis  *ebpf.Map     `ebpf:"from_container_traffic_notis"`
}

func loadTrafficObjectsForHostMode(obj *trafficObjects, hostTrafficEnabled bool) error {
	if hostTrafficEnabled {
		return loadTrafficObjects(obj, nil)
	}

	spec, err := loadTraffic()
	if err != nil {
		return err
	}
	podObjs := podTrafficObjects{}
	if err := spec.LoadAndAssign(&podObjs, nil); err != nil {
		return err
	}

	obj.SealosFromContainer = podObjs.SealosFromContainer
	obj.FromContainerTrafficEvents = podObjs.FromContainerTrafficEvents
	obj.FromContainerTrafficNotis = podObjs.FromContainerTrafficNotis
	return nil
}

func closeTrafficObjects(obj *trafficObjects) error {
	var errs []error
	closeOne := func(closer io.Closer) {
		if err := closer.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if obj.SealosFromContainer != nil {
		closeOne(obj.SealosFromContainer)
	}
	if obj.SealosToNetdev != nil {
		closeOne(obj.SealosToNetdev)
	}
	if obj.FromContainerTrafficEvents != nil {
		closeOne(obj.FromContainerTrafficEvents)
	}
	if obj.FromContainerTrafficNotis != nil {
		closeOne(obj.FromContainerTrafficNotis)
	}
	if obj.ToNetdevTrafficEvents != nil {
		closeOne(obj.ToNetdevTrafficEvents)
	}
	if obj.ToNetdevTrafficNotis != nil {
		closeOne(obj.ToNetdevTrafficNotis)
	}
	return errors.Join(errs...)
}

func NewTrafficHooker(params TrafficHookerParams) (*TrafficHooker, error) {
	logger, err := params.ParentLogger.WithCompName("traffic_hooker")
	if err != nil {
		return nil, err
	}
	var hostNetnsEntry *NetNsEntry
	if params.EnableHostTraffic {
		if params.HostNetnsPath == "" {
			return nil, ErrHostNetnsNotSet
		}
		hostNetnsEntry, err = NewNetNsEntryFromPath(params.HostNetnsPath)
		if err != nil {
			return nil, err
		}
	}
	return &TrafficHooker{
		Logger:              logger,
		hostNetNsEntry:      hostNetnsEntry,
		netNsEntries:        xsync.NewMapOf[*NetNsEntry](),
		TrafficHookerParams: params,
	}, nil
}

func (h *TrafficHooker) InitPod(netNs string) error {
	return h.tryUpdatingTCHooksForPod(netNs)
}

func (h *TrafficHooker) InitHostIface(ifName string) error {
	return h.tryUpdatingTCHooksForHost(ifName)
}

func (h *TrafficHooker) Close() error {
	var err error
	// clean up for pods
	h.netNsMu.Lock()
	defer h.netNsMu.Unlock()
	cleanUp := func(netNsHash string, netNsEntry *NetNsEntry) bool {
		if err = netNsEntry.cleanUpFiltersOnAllIfs(); err != nil {
			h.Errorf("failed to remove the filters for all interfaces inside pod netns %v: %v", netNsEntry.Name, err)
		} else {
			h.Debugf("successfully remove the filters for all interfaces inside pod netns %v", netNsEntry.Name)
		}
		netNsEntry.Close()
		return true
	}
	h.netNsEntries.Range(cleanUp)
	// clean up for host
	if h.hostNetNsEntry != nil {
		if err = h.hostNetNsEntry.cleanUpFiltersOnAllIfs(); err != nil {
			h.Errorf("failed to remove the filters for all interfaces in the host netns: %v", err)
		} else {
			h.Debugf("successfully remove the filters for all interfaces in the host netns")
		}
		h.hostNetNsEntry.Close()
	}
	return err
}

func (h *TrafficHooker) tryUpdatingTCHooksForPod(netNs string) error {
	updateOp := func() error {
		h.Debugf("try updating pod of netns %v...", netNs)
		return h.updateTCHooksForPod(netNs)
	}
	b := backoff.WithMaxRetries(backoff.NewExponentialBackOff(), h.MaxUpdateRetries)
	return backoff.Retry(updateOp, b)
}

func (h *TrafficHooker) tryUpdatingTCHooksForHost(ifName string) error {
	updateOp := func() error {
		h.Infof("try updating interface %v on host", ifName)
		return h.updateTCHooksForHost(ifName)
	}
	b := backoff.WithMaxRetries(backoff.NewExponentialBackOff(), h.MaxUpdateRetries)
	return backoff.Retry(updateOp, b)
}

func (h *TrafficHooker) updateTCHooksForHost(ifName string) error {
	e := h.hostNetNsEntry
	if e == nil {
		return ErrHostTrafficDisabled
	}
	// verify that the interface still exists
	exists, err := e.checkLinkExists(ifName)
	if err != nil {
		return err
	}
	if !exists {
		h.Debugf("interface %v doesn't exist. ignore it", ifName)
		ifHash := getIfHash(ifName)
		e.IfEntries.Delete(ifHash)
		return nil
	}
	return h.installFilterOnHostIf(ifName)
}

func (h *TrafficHooker) updateTCHooksForPod(netNs string) error {
	h.netNsMu.Lock()
	defer h.netNsMu.Unlock()

	netNsFullPath := filepath.Join(defaultBindMountPath, netNs)
	netNsHash := getNetnsHash(netNs)
	// verify that this net namespace still exists
	_, err := os.Stat(netNsFullPath)
	if os.IsNotExist(err) {
		// if this netns doesn't exist, we ignore it and remove its entry (if any)
		h.Debugf("pod netns %v doesn't exist. ignore it", netNs)
		if netNsEntry, loaded := h.netNsEntries.LoadAndDelete(netNsHash); loaded {
			netNsEntry.Close()
		}
		return nil
	} else if err != nil {
		return errors.Join(err, ErrCheckingNetNsExists)
	}
	// this netns exists, so we try to install filters
	netnsHash := getNetnsHash(netNs)
	netnsEntry, loaded := h.netNsEntries.Load(netnsHash)
	if !loaded || netnsEntry == nil {
		netnsEntry, err = NewNetNsEntry(netnsHash)
		if err != nil {
			return err
		}
		h.netNsEntries.Store(netnsHash, netnsEntry)
	}
	return h.installFiltersOnPodMainIf(netnsEntry)
}

func getIfHash(ifName string) string {
	return ifName
}

func (h *TrafficHooker) installOrReplaceFilterOnIf(netnsEntry *NetNsEntry, ifName, filterName string, prio uint16, prog *ebpf.Program) error {
	// remove stale filters (if any)
	if err := netnsEntry.ensureEgressFilterNotExists(ifName, prio); err != nil {
		return err
	}
	// install filters
	if prog != nil && prog.FD() > -1 {
		if err := netnsEntry.installEgressFilterOnIf(ifName, filterName, prog.FD(), prio); err != nil {
			return err
		}
	}
	return nil
}

func (h *TrafficHooker) installFilterOnHostIf(ifName string) error {
	// install egress filters
	return h.installOrReplaceFilterOnIf(h.hostNetNsEntry, ifName, egressFilterNameForHostDev, defaultHostFilterPrio, h.TrafficObjs.SealosToNetdev)
}

func (h *TrafficHooker) installFiltersOnPodMainIf(netnsEntry *NetNsEntry) error {
	ifName := defaultPodMainIf
	// install egress filters
	return h.installOrReplaceFilterOnIf(netnsEntry, ifName, egressFilterNameForPodDev, defaultPodFilterPrio, h.TrafficObjs.SealosFromContainer)
}
