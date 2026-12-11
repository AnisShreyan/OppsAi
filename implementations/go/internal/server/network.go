package server

import (
	"cmp"
	"context"
	"net"
	"slices"
)

type NetworkInterface struct {
	Index     int      `json:"index"`
	Name      string   `json:"name"`
	Up        bool     `json:"up"`
	Loopback  bool     `json:"loopback"`
	MTU       int      `json:"mtu"`
	Addresses []string `json:"addresses"`
}

func inspectNetworkInterfaces(ctx context.Context) []NetworkInterface {
	if ctx.Err() != nil {
		return nil
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	snapshot := make([]NetworkInterface, 0, len(interfaces))
	for _, iface := range interfaces {
		if ctx.Err() != nil {
			return nil
		}
		item := NetworkInterface{
			Index: iface.Index, Name: iface.Name, MTU: iface.MTU,
			Up: iface.Flags&net.FlagUp != 0, Loopback: iface.Flags&net.FlagLoopback != 0,
		}
		if addresses, err := iface.Addrs(); err == nil {
			item.Addresses = make([]string, 0, len(addresses))
			for _, address := range addresses {
				item.Addresses = append(item.Addresses, address.String())
			}
			slices.Sort(item.Addresses)
		}
		snapshot = append(snapshot, item)
	}
	slices.SortFunc(snapshot, func(a, b NetworkInterface) int {
		return cmp.Compare(a.Index, b.Index)
	})
	return snapshot
}
