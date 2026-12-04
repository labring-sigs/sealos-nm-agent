package node_watcher

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestIsRelevantNetnsSkipsSelfNetns(t *testing.T) {
	dir := t.TempDir()
	selfPath := filepath.Join(dir, "cni-self")
	otherPath := filepath.Join(dir, "cni-other")
	for _, path := range []string{selfPath, otherPath} {
		f, err := os.Create(path)
		if err != nil {
			t.Fatalf("create %s: %v", path, err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("close %s: %v", path, err)
		}
	}
	selfInfo, err := os.Stat(selfPath)
	if err != nil {
		t.Fatalf("stat self netns: %v", err)
	}
	w := &NetnsWatcher{
		relevantNetnsPattern: regexp.MustCompile("^cni"),
		selfNetns:            selfInfo,
		netnsBindMountPath:   dir,
	}
	if w.isRelevantNetns("cni-self") {
		t.Fatal("the agent's own netns must not be relevant")
	}
	if !w.isRelevantNetns("cni-other") {
		t.Fatal("other CNI netns must be relevant")
	}
	if w.isRelevantNetns("not-cni") {
		t.Fatal("non-CNI netns must not be relevant")
	}
	if !w.isRelevantNetns("cni-missing") {
		t.Fatal("missing CNI netns must stay relevant so remove events can clean up state")
	}
}
