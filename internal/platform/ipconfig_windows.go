package platform

import (
	"fmt"
	"net"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// IPConfig is an adapter's IPv4 settings as Windows has them now.
type IPConfig struct {
	DHCP              bool     // the address comes from the network
	IP, Mask, Gateway string   // what it has now, from the network or typed in
	DNS               []string // the DNS servers it uses now, either family
	StaticDNS         bool     // its IPv4 DNS servers were typed in rather than handed out
}

const (
	gaaIncludeGateways = 0x0080
	adapterDHCPEnabled = 0x0004 // IP_ADAPTER_DHCP_ENABLED
)

// AdapterIPConfig reads the IPv4 settings of the adapter with this interface index.
func AdapterIPConfig(ifIndex int) (IPConfig, error) {
	var c IPConfig
	size := uint32(16 << 10)
	var buf []byte
	for try := 0; ; try++ {
		buf = make([]byte, size)
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, gaaIncludeGateways, 0, (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size)
		if err == nil {
			break
		}
		if err != windows.ERROR_BUFFER_OVERFLOW || try == 3 {
			return c, fmt.Errorf("adapter list: %w", err)
		}
	}
	for a := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); a != nil; a = a.Next {
		if int(a.IfIndex) != ifIndex && int(a.Ipv6IfIndex) != ifIndex {
			continue
		}
		c.DHCP = a.Flags&adapterDHCPEnabled != 0
		for u := a.FirstUnicastAddress; u != nil; u = u.Next {
			if ip := u.Address.IP(); ip.To4() != nil {
				c.IP = ip.String()
				c.Mask = net.IP(net.CIDRMask(int(u.OnLinkPrefixLength), 32)).String()
				break
			}
		}
		for g := a.FirstGatewayAddress; g != nil; g = g.Next {
			if ip := g.Address.IP(); ip.To4() != nil && !ip.IsUnspecified() {
				c.Gateway = ip.String()
				break
			}
		}
		var v6 []string // listed after the IPv4 servers, which the window's boxes show first
		for d := a.FirstDnsServerAddress; d != nil; d = d.Next {
			if ip := d.Address.IP(); ip == nil || isSiteLocalDNS(ip) {
			} else if ip.To4() != nil {
				c.DNS = append(c.DNS, ip.String())
			} else {
				v6 = append(v6, ip.String())
			}
		}
		c.DNS = append(c.DNS, v6...)
		guid := windows.BytePtrToString(a.AdapterName)
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\`+guid, registry.QUERY_VALUE); err == nil {
			ns, _, _ := k.GetStringValue("NameServer")
			k.Close()
			c.StaticDNS = strings.TrimSpace(ns) != ""
		}
		return c, nil
	}
	return c, fmt.Errorf("adapter %d not found", ifIndex)
}

// isSiteLocalDNS is Windows' placeholder IPv6 DNS (fec0:0:0:ffff::1-3), listed when there is none.
func isSiteLocalDNS(ip net.IP) bool {
	return strings.HasPrefix(ip.String(), "fec0:0:0:ffff::")
}

// SetAdapterIPv4 sets the adapter's IPv4 address, as Settings' "Edit IP settings": from the network
// (DHCP), or typed in, with an optional gateway. name is the adapter's name in Windows.
func SetAdapterIPv4(name string, dhcp bool, ip, mask, gateway string) error {
	if name == "" || strings.ContainsAny(name, "\"\r\n") {
		return fmt.Errorf("adapter name %q can't be passed to Windows", name)
	}
	line := `netsh interface ipv4 set address name="` + name + `" source=dhcp`
	if !dhcp {
		for _, v := range []string{ip, mask, gateway} {
			if strings.ContainsAny(v, " \"\r\n") {
				return fmt.Errorf("%q is not an address", v)
			}
		}
		gw := gateway
		if gw == "" {
			gw = "none"
		}
		line = `netsh interface ipv4 set address name="` + name + `" source=static address=` + ip + ` mask=` + mask + ` gateway=` + gw
	}
	return runLine("netsh", line)
}
