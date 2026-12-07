package conf

import (
	"bytes"
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"
	"sigs.k8s.io/yaml"
)

// GatewayPodRule matches pod-network gateway pods (e.g. Higress gateway or
// DevBox sshgate) and configures how outbound pod traffic sent to them is
// accounted. Rules in a GatewayPodRules list are OR-ed; Namespace and Labels
// within a single rule are AND-ed.
type GatewayPodRule struct {
	// Namespace restricts matching to pods in this namespace. Empty allows any namespace.
	Namespace string `json:"namespace,omitempty"`
	// Labels requires the pod to carry every key=value pair. Must be non-empty.
	Labels map[string]string `json:"labels"`
	// RequireExposedPort gates accounting on the source port being exposed by a
	// Kubernetes Ingress. Defaults to true when omitted.
	RequireExposedPort *bool `json:"requireExposedPort,omitempty"`
	// SrcPorts optionally restricts accounting to responses originating from
	// these source ports (e.g. [22] for DevBox sshgate). Empty allows any port.
	SrcPorts []uint32 `json:"srcPorts,omitempty"`
}

func (r GatewayPodRule) ShouldRequireExposedPort() bool {
	if r.RequireExposedPort == nil {
		return true
	}
	return *r.RequireExposedPort
}

func (r GatewayPodRule) Validate() error {
	if len(r.Labels) == 0 {
		return fmt.Errorf("gateway pod rule must specify at least one label")
	}
	for k := range r.Labels {
		if k == "" {
			return fmt.Errorf("gateway pod rule label key must not be empty")
		}
	}
	for _, port := range r.SrcPorts {
		if port == 0 || port > 65535 {
			return fmt.Errorf("gateway pod rule srcPort %d out of range [1, 65535]", port)
		}
	}
	return nil
}

// GatewayPodRules parses a YAML or JSON array of GatewayPodRule from a single
// environment variable.
type GatewayPodRules []GatewayPodRule

func (r *GatewayPodRules) UnmarshalText(text []byte) error {
	trimmed := bytes.TrimSpace(text)
	if len(trimmed) == 0 {
		// An empty or whitespace-only value means "not configured": keep the
		// field's built-in defaults. An explicit "[]" disables accounting.
		return nil
	}
	var rules []GatewayPodRule
	if err := yaml.UnmarshalStrict(trimmed, &rules); err != nil {
		return fmt.Errorf("parse gateway pod rules: %w", err)
	}
	for i, rule := range rules {
		if err := rule.Validate(); err != nil {
			return fmt.Errorf("gateway pod rule[%d]: %w", i, err)
		}
	}
	if rules == nil {
		rules = []GatewayPodRule{}
	}
	*r = rules
	return nil
}

func boolPtr(v bool) *bool {
	return &v
}

type DBConfig struct { // envPrefix: DB_
	Enabled bool   `env:"ENABLED"`
	Uri     string `env:"URI"`
	Name    string `env:"NAME"`
}

func NewDBConfig() DBConfig {
	return DBConfig{
		Enabled: true,
		Uri:     "",
		Name:    "",
	}
}

type BPFTrafficFactoryConfig struct { // envPrefix: TF_
	ReaderMaxWorker  int `env:"READER_MAX_WORKER"`
	HandlerMaxWorker int `env:"HANDLER_MAX_WORKER"`
	// if `DumpMode` is set to true, the handler will dump packets before they
	// get sent to the store, this is useful when testing and debugging.
	// currently only host traffic dumping is supported
	HostDumpMode bool `env:"HOST_DUMP_MODE"`
	PodDumpMode  bool `env:"POD_DUMP_MODE"`
}

func NewBPFTrafficFactoryConfig() BPFTrafficFactoryConfig {
	return BPFTrafficFactoryConfig{
		ReaderMaxWorker:  5,
		HandlerMaxWorker: 5,
		PodDumpMode:      false,
		HostDumpMode:     false,
	}
}

type ClassifierConfig struct { // envPrefix: CLS_
	Enabled         bool     `env:"ENABLED"`
	HostCIDRList    []string `env:"HOST_CIDR_LIST"`
	NodeCIDRList    []string `env:"NODE_CIDR_LIST"`
	SkippedCIDRList []string `env:"SKIPPED_CIDR_LIST"`
	PodCIDRList     []string `env:"POD_CIDR_LIST"`
	// GatewayPods lists pod-network gateway rules (YAML or JSON array) whose
	// matched pod IPs are accounted as outbound gateway destinations.
	GatewayPods GatewayPodRules `env:"GATEWAY_PODS"`
}

func NewClassifierConfig() ClassifierConfig {
	return ClassifierConfig{
		Enabled:         true,
		HostCIDRList:    make([]string, 0),
		NodeCIDRList:    make([]string, 0),
		SkippedCIDRList: make([]string, 0),
		PodCIDRList:     make([]string, 0),
		GatewayPods: GatewayPodRules{
			{
				Namespace: "higress-system",
				Labels: map[string]string{
					"app": "higress-gateway",
				},
			},
			{
				Namespace: "devbox-system",
				Labels: map[string]string{
					"app.kubernetes.io/name": "sshgate",
				},
				RequireExposedPort: boolPtr(false),
				SrcPorts:           []uint32{22},
			},
		},
	}
}

type TrafficStoreConfig struct { // envPrefix: TS_
	Enabled         bool   `env:"ENABLED"`
	PodTrafficColl  string `env:"POD_TRAFFIC_COLL"`
	HostTrafficColl string `env:"HOST_TRAFFIC_COLL"`

	MaxWorkerCount  int           `env:"MAX_WORKER_COUNT"`
	FlushTimeout    time.Duration `env:"FLUSH_TIMEOUT"`
	GetBatchTimeout time.Duration `env:"GET_BATCH_TIMEOUT"`
	BatchSize       int           `env:"BATCH_SIZE"`

	CacheEntryTTL         time.Duration `env:"CACHE_ENTRY_TTL"`
	CacheExpiredEntrySize int           `env:"CACHE_EXPIRED_ENTRY_SIZE"`
	CacheEntrySize        int           `env:"CACHE_ENTRY_SIZE"`

	// ForceGeneralColl forces the traffic store to create and use general
	// collections even when the target MongoDB deployment supports time series
	// collections. By default this is false, which means the agent will try to
	// detect time series support automatically and prefer time series
	// collections when available.
	ForceGeneralColl bool `env:"FORCE_GENERAL_COLL"`
	// DBExpireAfter controls how long traffic data should be retained in the
	// database. When time series collections are used, this value is applied as
	// the collection-level expiration window. When general collections are used,
	// this value is used by the cleanup job to delete expired traffic records.
	DBExpireAfter time.Duration `env:"DB_EXPIRE_AFTER"`
}

func NewTrafficStoreConfig() TrafficStoreConfig {
	return TrafficStoreConfig{
		Enabled:               true,
		PodTrafficColl:        "traffic",
		HostTrafficColl:       "host_traffic",
		MaxWorkerCount:        5,
		FlushTimeout:          time.Second * 5,
		GetBatchTimeout:       time.Second * 5,
		BatchSize:             100,
		CacheEntryTTL:         time.Second * 60,
		CacheExpiredEntrySize: 1e4,
		CacheEntrySize:        1e6,
		ForceGeneralColl:      false,
		DBExpireAfter:         time.Hour * 36,
	}
}

type EpWatcherConfig struct {
	MaxWorker int `env:"MAX_WORKER"`
}

func NewEpWatcherConfig() EpWatcherConfig {
	return EpWatcherConfig{
		MaxWorker: 5,
	}
}

type CiliumNodeWatcherConfig struct {
	Enabled   bool `env:"ENABLED"`
	MaxWorker int  `env:"MAX_WORKER"`
}

func NewCiliumNodeWatcherConfig() CiliumNodeWatcherConfig {
	return CiliumNodeWatcherConfig{
		Enabled:   true,
		MaxWorker: 5,
	}
}

type IngressWatcherConfig struct {
	MaxWorker int `env:"MAX_WORKER"`
}

func NewIngressWatcherConfig() IngressWatcherConfig {
	return IngressWatcherConfig{
		MaxWorker: 5,
	}
}

type PodWatcherConfig struct {
	MaxWorker int `env:"MAX_WORKER"`
}

func NewPodWatcherConfig() PodWatcherConfig {
	return PodWatcherConfig{
		MaxWorker: 5,
	}
}

type HostDevWatcherConfig struct {
	HostDevs []string `env:"HOST_DEVS"`
}

func NewHostDevWatcherConfig() HostDevWatcherConfig {
	return HostDevWatcherConfig{
		HostDevs: make([]string, 0),
	}
}

type NetnsWatcherConfig struct {
	NsPattern string `env:"NS_PATTERN"`
	// Max worker counts to do concurrent job like watching inotify events about netns
	MaxWorkerCount int `env:"MAX_WORKER_COUNT"`
}

func NewNetnsWatcherConfig() NetnsWatcherConfig {
	return NetnsWatcherConfig{
		NsPattern:      "^cni",
		MaxWorkerCount: 5,
	}
}

type MockConfig struct { // envPrefix: MOCK_
	TrackedPodIP       string `env:"TRACKED_POD_IP"`
	TrackedHostIP      string `env:"TRACKED_HOST_IP"`
	TrackedWorldIP     string `env:"TRACKED_WORLD_IP"`
	TrackedSkippedIP   string `env:"TRACKED_SKIPPED_IP"`
	TrackedGatewayPod  string `env:"TRACKED_GATEWAY_POD_IP"`
	TrackedExposedPort uint32 `env:"TRACKED_EXPOSED_PORT"`
}

func NewMockConfig() MockConfig {
	return MockConfig{
		TrackedPodIP:       "",
		TrackedHostIP:      "",
		TrackedWorldIP:     "",
		TrackedSkippedIP:   "",
		TrackedGatewayPod:  "",
		TrackedExposedPort: 0,
	}
}

type DebugServiceConfig struct {
	Enabled bool   `env:"ENABLED"`
	Addr    string `env:"ADDR"`
	Pprof   bool   `env:"PPROF"`
}

func NewDebugServiceConfig() DebugServiceConfig {
	return DebugServiceConfig{
		Enabled: false,
		Addr:    "0.0.0.0:6060",
		Pprof:   true,
	}
}

type GlobalConfig struct {
	// the ip of the host that the agent is currently running on
	Host string `env:"AGENT_HOST"`
	// set `EnableHostTraffic` to true to enable watching on host devices
	EnableHostTraffic bool `env:"ENABLE_HOST_TRAFFIC"`
	// set `EnablePodTraffic` to true to enable watching on pods
	EnablePodTraffic bool `env:"ENABLE_POD_TRAFFIC"`
	// HostNetnsPath is the path to the host network namespace. It is used when
	// EnableHostTraffic is true. The default points at the bind mount of the
	// host netns that the init container of the provided manifests creates at
	// /run/netns/host-netns.
	HostNetnsPath           string `env:"HOST_NETNS_PATH"`
	ClassifierConfig        `envPrefix:"CLS_"`
	TrafficStoreConfig      `envPrefix:"TS_"`
	DBConfig                `envPrefix:"DB_"`
	BPFTrafficFactoryConfig `envPrefix:"TF_"`
	HostDevWatcherConfig    `envPrefix:"HDW_"`
	NetnsWatcherConfig      `envPrefix:"NW_"`
	EpWatcherConfig         `envPrefix:"EPW_"`
	CiliumNodeWatcherConfig `envPrefix:"CNW_"`
	PodWatcherConfig        `envPrefix:"PODW_"`
	IngressWatcherConfig    `envPrefix:"INGW_"`
	DebugServiceConfig      `envPrefix:"DEBUG_"`
	MockConfig              `envPrefix:"MOCK_"`
}

func NewGlobalConfig() *GlobalConfig {
	return &GlobalConfig{
		Host:                    "127.0.0.1",
		EnableHostTraffic:       false,
		EnablePodTraffic:        true,
		HostNetnsPath:           "/run/netns/host-netns",
		ClassifierConfig:        NewClassifierConfig(),
		TrafficStoreConfig:      NewTrafficStoreConfig(),
		DBConfig:                NewDBConfig(),
		BPFTrafficFactoryConfig: NewBPFTrafficFactoryConfig(),
		HostDevWatcherConfig:    NewHostDevWatcherConfig(),
		NetnsWatcherConfig:      NewNetnsWatcherConfig(),
		EpWatcherConfig:         NewEpWatcherConfig(),
		CiliumNodeWatcherConfig: NewCiliumNodeWatcherConfig(),
		PodWatcherConfig:        NewPodWatcherConfig(),
		IngressWatcherConfig:    NewIngressWatcherConfig(),
		DebugServiceConfig:      NewDebugServiceConfig(),
		MockConfig:              NewMockConfig(),
	}
}

func InitGlobalConfig() (*GlobalConfig, error) {
	cfg := NewGlobalConfig()
	if err := env.Parse(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}
