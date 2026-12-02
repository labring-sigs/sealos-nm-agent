package modules

import (
	"github.com/dinoallo/sealos-networkmanager-agent/api/structs"
	taglib "github.com/dinoallo/sealos-networkmanager-agent/pkg/tag"
)

// GatewayPodPolicy controls how outbound pod traffic destined for a
// pod-network gateway pod (e.g. Higress gateway or DevBox sshgate) is
// accounted.
type GatewayPodPolicy struct {
	RequireExposedPort bool
	SrcPorts           map[uint32]struct{}
}

// Matches reports whether outbound traffic originating from srcPort should be
// accounted under this policy.
func (p GatewayPodPolicy) Matches(srcPort uint32, isFromExposedPort bool) bool {
	if p.RequireExposedPort && !isFromExposedPort {
		return false
	}
	if len(p.SrcPorts) > 0 {
		if _, ok := p.SrcPorts[srcPort]; !ok {
			return false
		}
	}
	return true
}

// Equal reports whether two policies have identical matching rules.
func (p GatewayPodPolicy) Equal(other GatewayPodPolicy) bool {
	if p.RequireExposedPort != other.RequireExposedPort || len(p.SrcPorts) != len(other.SrcPorts) {
		return false
	}
	for port := range p.SrcPorts {
		if _, ok := other.SrcPorts[port]; !ok {
			return false
		}
	}
	return true
}

type Classifier interface {
	RegisterPod(addr string, podMeta structs.PodMeta) error
	UnregisterPod(addr string) error
	RegisterExposedPort(podAddr string, podPort uint32) error
	UnregisterExposedPort(podAddr string, podPort uint32) error
	RegisterNodePort(podAddr string, podPort uint32) error
	UnregisterNodePort(podAddr string, podPort uint32) error
	RegisterHostAddr(hostAddr string) error
	UnregisterHostAddr(hostAddr string) error
	RegisterCiliumHostAddr(ciliumHostAddr string) error
	UnregisterCiliumHostAddr(ciliumHostAddr string) error
	// RegisterGatewayPod marks a pod address as belonging to a pod-network
	// gateway (e.g. Higress gateway or DevBox sshgate) with the matching
	// accounting policies.
	RegisterGatewayPod(addr string, policies []GatewayPodPolicy) error
	UnregisterGatewayPod(addr string) error
	GetGatewayPodPolicies(addr string) ([]GatewayPodPolicy, bool, error)
	GetPodMeta(addr string) (structs.PodMeta, bool)
	IsPodAddr(addr string) (bool, error)
	IsHostAddr(addr string) (bool, error)
	IsSkippedAddr(addr string) (bool, error)
	IsNodeAddr(addr string) (bool, error)
	IsWorldAddr(addr string) (bool, error)
	IsPortExposed(podAddr string, podPort uint32) (bool, error)
	IsPortNodePort(podAddr string, podPort uint32) (bool, error)
	GetAddrType(addr string) (AddrType, error)
}

type Tagger struct {
	Tag         taglib.Tag
	TaggingFunc func(structs.RawTrafficMetaData) bool
}

type AddrType uint32

const (
	AddrTypeUnknown AddrType = iota
	AddrTypePod
	AddrTypeSkipped
	AddrTypeHost
	AddrTypeCiliumHost
	AddrTypeNode
	AddrTypePrivate
	AddrTypeWorld
)

func (t AddrType) String() string {
	switch t {
	case AddrTypePod:
		return "pod"
	case AddrTypeSkipped:
		return "skipped"
	case AddrTypeHost:
		return "host"
	case AddrTypeNode:
		return "node"
	case AddrTypePrivate:
		return "private"
	case AddrTypeWorld:
		return "world"
	default:
		return "unknown"
	}
}
