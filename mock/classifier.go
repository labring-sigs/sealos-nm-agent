package mock

import (
	"log"

	"github.com/dinoallo/sealos-networkmanager-agent/api/structs"
	"github.com/dinoallo/sealos-networkmanager-agent/modules"
)

type DummyClassifierConfig struct {
	PodAddr           string
	HostAddr          string
	WorldAddr         string
	NodeAddr          string
	SkippedAddr       string
	CiliumHostAddrs   []string
	GatewayPodAddr    string
	TrackedPodPort    uint32 // exposed port only useful if PodAddr is set
	GatewayPodSrcPort uint32 // gateway policy src port only useful if GatewayPodAddr is set
}

type DummyClassifier struct {
	DummyClassifierConfig
}

func NewDummyClassifier(cfg DummyClassifierConfig) *DummyClassifier {
	return &DummyClassifier{
		DummyClassifierConfig: cfg,
	}
}

func (c *DummyClassifier) RegisterPod(addr string, podMeta structs.PodMeta) error {
	if addr != c.PodAddr {
		return nil
	}
	log.Printf("register pod %v/%v; addr: %v", podMeta.Namespace, podMeta.Name, addr)
	return nil
}

func (c *DummyClassifier) UnregisterPod(addr string) error {
	if addr != c.PodAddr {
		return nil
	}
	log.Printf("unregister pod addr: %v", addr)
	return nil
}

func (c *DummyClassifier) RegisterExposedPort(podAddr string, podPort uint32) error {
	if podAddr != c.PodAddr {
		return nil
	}
	if c.TrackedPodPort != 0 && podPort != c.TrackedPodPort {
		return nil
	}
	log.Printf("register exposed port %v for addr %v", podPort, podAddr)
	return nil
}

func (c *DummyClassifier) UnregisterExposedPort(podAddr string, podPort uint32) error {
	if podAddr != c.PodAddr {
		return nil
	}
	if c.TrackedPodPort != 0 && podPort != c.TrackedPodPort {
		return nil
	}
	log.Printf("unregister exposed port %v for addr %v", podPort, podAddr)
	return nil
}

func (c *DummyClassifier) RegisterNodePort(podAddr string, podPort uint32) error {
	if podAddr != c.PodAddr {
		return nil
	}
	if c.TrackedPodPort != 0 && podPort != c.TrackedPodPort {
		return nil
	}
	log.Printf("register node port %v for addr %v", podPort, podAddr)
	return nil
}

func (c *DummyClassifier) UnregisterNodePort(podAddr string, podPort uint32) error {
	if podAddr != c.PodAddr {
		return nil
	}
	if c.TrackedPodPort != 0 && podPort != c.TrackedPodPort {
		return nil
	}
	log.Printf("unregister exposed port %v for addr %v", podPort, podAddr)
	return nil
}

func (c *DummyClassifier) RegisterHostAddr(hostAddr string) error {
	if hostAddr != c.HostAddr {
		return nil
	}
	log.Printf("register host addr %v", hostAddr)
	return nil
}

func (c *DummyClassifier) UnregisterHostAddr(hostAddr string) error {
	if hostAddr != c.HostAddr {
		return nil
	}
	log.Printf("unregister host addr %v", hostAddr)
	return nil
}

func (c *DummyClassifier) RegisterCiliumHostAddr(hostAddr string) error {
	for _, ciliumHostAddr := range c.CiliumHostAddrs {
		if hostAddr == ciliumHostAddr {
			log.Printf("register cilium host addr %v", ciliumHostAddr)
			return nil
		}
	}
	return nil
}

func (c *DummyClassifier) UnregisterCiliumHostAddr(hostAddr string) error {
	for _, ciliumHostAddr := range c.CiliumHostAddrs {
		if hostAddr == ciliumHostAddr {
			log.Printf("unregister cilium host addr %v", ciliumHostAddr)
			return nil
		}
	}
	return nil
}

func (c *DummyClassifier) RegisterGatewayPod(addr string, policies []modules.GatewayPodPolicy) error {
	if addr != c.GatewayPodAddr {
		return nil
	}
	log.Printf("register gateway pod addr %v with %v policies", addr, len(policies))
	return nil
}

func (c *DummyClassifier) UnregisterGatewayPod(addr string) error {
	if addr != c.GatewayPodAddr {
		return nil
	}
	log.Printf("unregister gateway pod addr %v", addr)
	return nil
}

func (c *DummyClassifier) GetPodMeta(addr string) (structs.PodMeta, bool) {
	return structs.PodMeta{}, false
}

func (c *DummyClassifier) IsPodAddr(addr string) (bool, error) {
	if addr == c.PodAddr {
		return true, nil
	}
	return false, nil
}

func (c *DummyClassifier) GetGatewayPodPolicies(addr string) ([]modules.GatewayPodPolicy, bool, error) {
	if addr != "" && addr == c.GatewayPodAddr {
		var srcPorts map[uint32]struct{}
		if c.GatewayPodSrcPort != 0 {
			srcPorts = map[uint32]struct{}{c.GatewayPodSrcPort: {}}
		}
		return []modules.GatewayPodPolicy{{SrcPorts: srcPorts}}, true, nil
	}
	return nil, false, nil
}

func (c *DummyClassifier) IsHostAddr(addr string) (bool, error) {
	if addr == c.HostAddr {
		return true, nil
	}
	return false, nil
}

func (c *DummyClassifier) IsSkippedAddr(addr string) (bool, error) {
	if addr == c.SkippedAddr {
		return true, nil
	}
	return false, nil
}

func (c *DummyClassifier) IsNodeAddr(addr string) (bool, error) {
	if addr == c.NodeAddr {
		return true, nil
	}
	return false, nil
}

func (c *DummyClassifier) IsWorldAddr(addr string) (bool, error) {
	if addr == c.WorldAddr {
		return true, nil
	}
	return false, nil
}

func (c *DummyClassifier) IsPortExposed(podAddr string, podPort uint32) (bool, error) {
	if podAddr == c.PodAddr && podPort == c.TrackedPodPort {
		return true, nil
	}
	return false, nil
}

func (c *DummyClassifier) IsPortNodePort(podAddr string, podPort uint32) (bool, error) {
	if podAddr == c.PodAddr && podPort == c.TrackedPodPort {
		return true, nil
	}
	return false, nil
}

func (c *DummyClassifier) GetAddrType(addr string) (modules.AddrType, error) {
	if addr == c.PodAddr {
		return modules.AddrTypePod, nil
	} else if addr == c.HostAddr {
		return modules.AddrTypeHost, nil
	} else if addr == c.WorldAddr {
		return modules.AddrTypeWorld, nil
	} else {
		return modules.AddrTypeUnknown, nil
	}
}
