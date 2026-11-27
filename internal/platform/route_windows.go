package platform

import (
	"net"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PrimaryIndex is the interface index of the adapter Windows sends new internet connections through,
// as Windows itself decides it, rather than worked out from metrics: a UDP socket is "connected" to a
// public address (nothing is sent) and the source address Windows gives it names the adapter. IPv6 is
// asked first, as apps try IPv6 first when a site has both. ok is false when Windows has no route, or
// picks an adapter that has no address of its own here.
func PrimaryIndex() (int, bool) {
	for _, target := range []struct{ network, addr string }{
		{"udp6", "[2606:4700:4700::1111]:53"},
		{"udp4", "1.1.1.1:53"},
	} {
		c, err := net.Dial(target.network, target.addr)
		if err != nil {
			continue
		}
		local := c.LocalAddr().(*net.UDPAddr).IP
		c.Close()
		if idx, ok := indexOf(local); ok {
			return idx, true
		}
	}
	return 0, false
}

// indexOf is the interface that has ip as one of its addresses. Listing the adapters with their
// addresses (GetAdaptersAddresses) is the slowest thing the tray did while idle, so the table is kept
// and only listed again for an address it doesn't have, or after AddressesChanged.
func indexOf(ip net.IP) (int, bool) {
	addrIndex.mu.Lock()
	defer addrIndex.mu.Unlock()
	key := ip.String()
	if idx, ok := addrIndex.m[key]; ok {
		return idx, idx > 0
	}
	if addrIndex.m != nil && time.Since(addrIndex.at) < addrRelist {
		return 0, false // listed moments ago: an address still unknown isn't one of ours
	}
	addrIndex.m, addrIndex.at = map[string]int{}, time.Now()
	ifs, err := net.Interfaces()
	if err != nil {
		return 0, false
	}
	for _, ifc := range ifs {
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				addrIndex.m[n.IP.String()] = ifc.Index
			}
		}
	}
	if idx, ok := addrIndex.m[key]; ok {
		return idx, true
	}
	addrIndex.m[key] = 0 // not one of ours: don't list again for it until something changes
	return 0, false
}

// addrRelist is the least time between two listings for unknown addresses.
const addrRelist = 10 * time.Second

var addrIndex struct {
	mu sync.Mutex
	m  map[string]int // address -> interface index; 0 = not on any adapter
	at time.Time
}

// AddressesChanged makes the next PrimaryIndex list the adapters' addresses again: the tray calls it when
// an adapter comes or goes or its addresses change.
func AddressesChanged() {
	addrIndex.mu.Lock()
	addrIndex.m = nil
	addrIndex.mu.Unlock()
}

// RouteCosts ranks the adapters that have a default route, by interface index, in the order Windows
// would pick between them for the internet: adapters with an IPv6 default route first (apps try IPv6
// first), then by the route's metric plus the interface's within each family. Lower is preferred. It is
// the fallback for PrimaryIndex while net-merge's own adapter takes the internet routes: its routes are
// on that adapter, so the other adapters' costs are the same whether it is merging or not.
func RouteCosts() map[int]uint32 {
	const v4Only = 1 << 31 // an adapter with only IPv4 ranks after every IPv6 one
	costs := map[int]uint32{}
	for _, family := range []uint16{windows.AF_INET6, windows.AF_INET} {
		var table *windows.MibIpForwardTable2
		if windows.GetIpForwardTable2(family, &table) != nil || table == nil {
			continue
		}
		found := map[int]uint32{}
		for _, r := range table.Rows() {
			if r.DestinationPrefix.PrefixLength != 0 || r.Loopback != 0 {
				continue
			}
			iface := windows.MibIpInterfaceRow{Family: family, InterfaceLuid: r.InterfaceLuid}
			if windows.GetIpInterfaceEntry(&iface) != nil {
				continue
			}
			idx, cost := int(r.InterfaceIndex), min(r.Metric+iface.Metric, v4Only-1)
			if family == windows.AF_INET {
				cost += v4Only
			}
			if c, ok := found[idx]; !ok || cost < c {
				found[idx] = cost
			}
		}
		windows.FreeMibTable(unsafe.Pointer(table))
		for idx, c := range found {
			if _, ok := costs[idx]; !ok { // its IPv6 cost wins where it has both
				costs[idx] = c
			}
		}
	}
	return costs
}
