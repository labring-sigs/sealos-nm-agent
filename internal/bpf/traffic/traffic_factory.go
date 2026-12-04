package traffic

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/cilium/ebpf/ringbuf"
	"github.com/dinoallo/sealos-networkmanager-agent/internal/conf"
	"github.com/dinoallo/sealos-networkmanager-agent/modules"
	"github.com/dinoallo/sealos-networkmanager-agent/pkg/log"
)

type TrafficFactoryParams struct {
	Host              string
	EnableHostTraffic bool
	HostNetnsPath     string
	ParentLogger      log.Logger
	conf.BPFTrafficFactoryConfig
	modules.TrafficStore
	modules.Classifier
}

type TrafficFactory struct {
	log.Logger
	trafficObjs         trafficObjects
	trafficEventReader  *TrafficEventReader
	trafficEventHandler *TrafficEventHandler
	hostNetnsAlias      string
	*TrafficHooker
	TrafficFactoryParams
}

func NewTrafficFactory(params TrafficFactoryParams) (*TrafficFactory, error) {
	logger, err := params.ParentLogger.WithCompName("traffic_factory")
	if err != nil {
		return nil, errors.Join(err, modules.ErrCreatingLogger)
	}
	trafficObjs := trafficObjects{}
	if err := loadTrafficObjectsForHostMode(&trafficObjs, params.EnableHostTraffic); err != nil {
		return nil, errors.Join(err, modules.ErrLoadingTrafficObjs)
	}
	egressPodTrafficRecords := make(chan *ringbuf.Record)
	egressPodNotiRecords := make(chan *ringbuf.Record)
	egressHostTrafficRecords := make(chan *ringbuf.Record)
	egressHostNotiRecords := make(chan *ringbuf.Record)
	handlerConfig := TrafficEventHandlerConfig{
		MaxWorker:           params.HandlerMaxWorker,
		HostTrafficEnabled:  params.EnableHostTraffic,
		HostTrafficDumpMode: params.HostDumpMode,
		PodTrafficDumpMode:  params.PodDumpMode,
	}
	handlerParams := TrafficEventHandlerParams{
		Host:                      params.Host,
		ParentLogger:              logger,
		EgressPodTrafficRecords:   egressPodTrafficRecords,
		EgressPodNotiRecords:      egressPodNotiRecords,
		EgressHostTrafficRecords:  egressHostTrafficRecords,
		EgressHostNotiRecords:     egressHostNotiRecords,
		TrafficEventHandlerConfig: handlerConfig,
		TrafficStore:              params.TrafficStore,
		Classifier:                params.Classifier,
	}
	handler, err := NewTrafficEventHandler(handlerParams)
	if err != nil {
		return nil, errors.Join(err, modules.ErrCreatingTrafficEventHandler)
	}
	readerConfig := TrafficEventReaderConfig{
		MaxWorker:          params.ReaderMaxWorker,
		HostTrafficEnabled: params.EnableHostTraffic,
		ReadingTimeout:     1 * time.Second, // TODO: make this configurable
	}
	readerParams := TrafficEventReaderParams{
		ParentLogger:             logger,
		TrafficObjs:              &trafficObjs,
		EgressPodTrafficRecords:  egressPodTrafficRecords,
		EgressPodNotiRecords:     egressPodNotiRecords,
		EgressHostTrafficRecords: egressHostTrafficRecords,
		EgressHostNotiRecords:    egressHostNotiRecords,
		TrafficEventReaderConfig: readerConfig,
	}
	reader, err := NewTrafficEventReader(readerParams)
	if err != nil {
		return nil, errors.Join(err, modules.ErrCreatingTrafficEventReader)
	}
	hookerParams := TrafficHookerParams{
		ParentLogger:      logger,
		TrafficObjs:       &trafficObjs,
		MaxWorkerCount:    2,  // TODO: make this configurable,
		MaxUpdateRetries:  10, // TODO: make this configurable
		EnableHostTraffic: params.EnableHostTraffic,
		HostNetnsPath:     params.HostNetnsPath,
	}
	hooker, err := NewTrafficHooker(hookerParams)
	if err != nil {
		return nil, errors.Join(err, modules.ErrCreatingTrafficHooker)
	}
	hostNetnsAlias := generateRandomHashForHostNet()
	return &TrafficFactory{
		Logger:               logger,
		trafficObjs:          trafficObjs,
		hostNetnsAlias:       hostNetnsAlias,
		trafficEventHandler:  handler,
		trafficEventReader:   reader,
		TrafficHooker:        hooker,
		TrafficFactoryParams: params,
	}, nil
}

func (f *TrafficFactory) Start(ctx context.Context) error {
	f.trafficEventReader.Start(ctx)
	f.trafficEventHandler.Start(ctx)
	return nil
}

func (f *TrafficFactory) Close() {
	if err := f.TrafficHooker.Close(); err != nil {
		f.Errorf("failed to close traffic hooker: %v", err)
	}
	if err := closeTrafficObjects(&f.trafficObjs); err != nil {
		f.Errorf("failed to close traffic objects: %v", err)
	}
}

func getNetnsHash(netnsName string) string {
	return netnsName
}

func generateRandomHashForHostNet() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("failed to generate random host net hash: %v", err))
	}
	return base64.URLEncoding.EncodeToString(b) + time.Now().Format("20060102150405")
}
