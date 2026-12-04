package traffic

import (
	"errors"
	"testing"

	zaplog "github.com/dinoallo/sealos-networkmanager-agent/pkg/log/zap"
)

func TestNewTrafficHookerSkipsHostNetnsWhenHostTrafficDisabled(t *testing.T) {
	logger, err := zaplog.NewZap(true)
	if err != nil {
		t.Fatalf("create logger: %v", err)
	}
	hooker, err := NewTrafficHooker(TrafficHookerParams{
		ParentLogger:      logger,
		TrafficObjs:       &trafficObjects{},
		EnableHostTraffic: false,
	})
	if err != nil {
		t.Fatalf("create hooker: %v", err)
	}
	if hooker.hostNetNsEntry != nil {
		t.Fatal("host netns entry must not be created when host traffic is disabled")
	}
	if err := hooker.InitHostIface("eth0"); !errors.Is(err, ErrHostTrafficDisabled) {
		t.Fatalf("expected ErrHostTrafficDisabled, got %v", err)
	}
	if err := hooker.Close(); err != nil {
		t.Fatalf("close hooker: %v", err)
	}
}

func TestNewTrafficHookerRequiresHostNetnsPath(t *testing.T) {
	logger, err := zaplog.NewZap(true)
	if err != nil {
		t.Fatalf("create logger: %v", err)
	}
	_, err = NewTrafficHooker(TrafficHookerParams{
		ParentLogger:      logger,
		TrafficObjs:       &trafficObjects{},
		EnableHostTraffic: true,
	})
	if !errors.Is(err, ErrHostNetnsNotSet) {
		t.Fatalf("expected ErrHostNetnsNotSet, got %v", err)
	}
}
