package node_watcher

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"github.com/dinoallo/sealos-networkmanager-agent/internal/conf"
	"github.com/dinoallo/sealos-networkmanager-agent/modules"
	"github.com/dinoallo/sealos-networkmanager-agent/pkg/log"
	"github.com/fsnotify/fsnotify"
	"golang.org/x/sync/errgroup"
)

const (
	defaultBindMountPath = "/run/netns"
	defaultFilterPrio    = 1
)

var (
	ErrCheckingNetNsExists = errors.New("failed to check if the netns exists")
)

type NetnsWatcherParams struct {
	ParentLogger log.Logger
	conf.NetnsWatcherConfig
	modules.BPFTrafficFactory
}

type NetnsWatcher struct {
	log.Logger
	watcher              *fsnotify.Watcher
	relevantNetnsPattern *regexp.Regexp
	selfNetns            os.FileInfo
	netnsBindMountPath   string
	NetnsWatcherParams
}

func NewNetnsWatcher(params NetnsWatcherParams) (*NetnsWatcher, error) {
	logger, err := params.ParentLogger.WithCompName("netns_watcher")
	if err != nil {
		return nil, err
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	re := regexp.MustCompile(params.NsPattern)
	selfNetns, err := os.Stat("/proc/self/ns/net")
	if err != nil {
		if closeErr := watcher.Close(); closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		return nil, err
	}
	return &NetnsWatcher{
		Logger:               logger,
		watcher:              watcher,
		relevantNetnsPattern: re,
		selfNetns:            selfNetns,
		netnsBindMountPath:   defaultBindMountPath,
		NetnsWatcherParams:   params,
	}, nil

}

func (w *NetnsWatcher) Start(ctx context.Context) error {
	if err := w.initExistingNetNs(); err != nil {
		return err
	}
	if err := w.watchInotifyEvent(ctx); err != nil {
		return err
	}
	return nil
}

func (w *NetnsWatcher) initExistingNetNs() error {
	files, err := os.ReadDir(w.netnsBindMountPath)
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	fileChan := make(chan os.DirEntry, len(files))
	for i := 0; i < w.MaxWorkerCount; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for file := range fileChan {
				if file.IsDir() {
					continue
				}
				fileName := file.Name()
				if fileName == "." || fileName == ".." {
					continue
				}
				netNs := filepath.Base(fileName)
				if !w.isRelevantNetns(netNs) {
					continue
				}
				if err := w.InitPod(netNs); err != nil {
					w.Errorf("failed to update pod netns %v: %v", fileName, err)
					continue
				}
				w.Infof("pod netns %v updated", netNs)
			}
		}(i + 1)
	}
	for _, file := range files {
		fileChan <- file
	}
	close(fileChan)
	wg.Wait()
	return nil

}

func (w *NetnsWatcher) watchInotifyEvent(ctx context.Context) error {
	if err := w.watcher.Add(w.netnsBindMountPath); err != nil {
		return err
	}
	wg := errgroup.Group{}
	wg.SetLimit(w.MaxWorkerCount)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			default:
				wg.Go(func() error {
					w.handleInotifyEvent(ctx)
					return nil
				})
			}
		}
	}()
	return nil
}

func (w *NetnsWatcher) handleInotifyEvent(ctx context.Context) {
	select {
	case event, ok := <-w.watcher.Events:
		if !ok {
			w.Infof("the channel for events has been closed")
			return
		}
		if event.Has(fsnotify.Create) || event.Has(fsnotify.Remove) {
			w.Debugf("receive event %v", event)
			netNsName := filepath.Base(event.Name)
			if !w.isRelevantNetns(netNsName) {
				return
			}
			if err := w.InitPod(netNsName); err != nil {
				w.Errorf("failed to update pod netns %v due to %v", event.Name, err)
				return
			} else {
				w.Debugf("pod netns %v updated", event.Name)
				return
			}
		}
	case err, ok := <-w.watcher.Errors:
		if !ok {
			w.Infof("the channel for errors has been closed")
			return
		}
		w.Errorf("err: %v", err)
		return
	case <-ctx.Done():
		return
	}
}

func (w *NetnsWatcher) Close() {
	if err := w.watcher.Close(); err != nil {
		w.Errorf("failed to close watcher: %v", err)
	}
}

func (w *NetnsWatcher) isRelevantNetns(netNsName string) bool {
	if !w.relevantNetnsPattern.MatchString(netNsName) {
		return false
	}
	target, err := os.Stat(filepath.Join(w.netnsBindMountPath, netNsName))
	if err != nil {
		// Let InitPod handle a missing netns (e.g. remove events) and clean up state.
		return true
	}
	// Never hook the agent's own pod netns. Otherwise the agent's traffic to
	// the API server or an external database would be accounted as pod traffic.
	return !os.SameFile(w.selfNetns, target)
}
