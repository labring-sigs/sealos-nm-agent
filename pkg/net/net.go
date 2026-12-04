package net

import (
	"errors"
	"net"
	"net/netip"

	"github.com/vishvananda/netlink"
	netns "github.com/vishvananda/netns"
	"golang.org/x/sys/unix"
)

var (
	ErrFailedToFindInterface = errors.New("failed to find the interface")
	ErrInterfaceNotExists    = errors.New("the interface doesn't exist")
)

type NetLib interface {
	Interfaces() ([]net.Interface, error)
	AddrsByLinkName(linkName string) ([]netip.Addr, error)
}

type NMNetLib struct {
	handle *netlink.Handle
}

func NewNMNetLib() *NMNetLib {
	return &NMNetLib{}
}

// NewNMNetLibAt returns a NetLib that operates on the network namespace
// identified by nsPath, such as /proc/1/ns/net or /host/proc/1/ns/net.
func NewNMNetLibAt(nsPath string) (*NMNetLib, error) {
	nsHandle, err := netns.GetFromPath(nsPath)
	if err != nil {
		return nil, err
	}
	handle, err := netlink.NewHandleAt(nsHandle)
	closeErr := nsHandle.Close()
	if err != nil || closeErr != nil {
		if handle != nil {
			handle.Close()
		}
		return nil, errors.Join(err, closeErr)
	}
	return &NMNetLib{handle: handle}, nil
}

func (l *NMNetLib) Close() {
	if l != nil && l.handle != nil {
		l.handle.Close()
	}
}

func (l *NMNetLib) linkList() ([]netlink.Link, error) {
	if l.handle != nil {
		return l.handle.LinkList()
	}
	return netlink.LinkList()
}

func (l *NMNetLib) linkByName(linkName string) (netlink.Link, error) {
	if l.handle != nil {
		return l.handle.LinkByName(linkName)
	}
	return netlink.LinkByName(linkName)
}

func (l *NMNetLib) addrList(link netlink.Link, family int) ([]netlink.Addr, error) {
	if l.handle != nil {
		return l.handle.AddrList(link, family)
	}
	return netlink.AddrList(link, family)
}

func (l *NMNetLib) Interfaces() ([]net.Interface, error) {
	links, err := l.linkList()
	if err != nil {
		return nil, err
	}
	var ifaces []net.Interface
	for _, link := range links {
		iface := net.Interface{
			Index:        link.Attrs().Index,
			MTU:          link.Attrs().MTU,
			Name:         link.Attrs().Name,
			Flags:        link.Attrs().Flags,
			HardwareAddr: link.Attrs().HardwareAddr,
		}
		ifaces = append(ifaces, iface)
	}
	return ifaces, nil
}

func (l *NMNetLib) AddrsByLinkName(linkName string) ([]netip.Addr, error) {
	link, err := l.linkByName(linkName)
	if err != nil {
		switch err.(type) {
		case netlink.LinkNotFoundError:
			return nil, errors.Join(err, ErrInterfaceNotExists)
		default:
			return nil, errors.Join(err, ErrFailedToFindInterface)
		}
	}
	addrs, err := l.addrList(link, unix.AF_UNSPEC)
	if err != nil {
		return nil, err
	}
	var netipAddrs []netip.Addr
	for _, addr := range addrs {
		if addr.IPNet == nil {
			continue
		}
		netipAddr, err := netip.ParseAddr(addr.IP.String())
		if err != nil {
			return nil, err
		}
		netipAddrs = append(netipAddrs, netipAddr)
	}
	return netipAddrs, nil
}
