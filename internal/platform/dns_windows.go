package platform

import (
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DNSSupported is whether SetAdapterDNS works here.
const DNSSupported = true

// DNSServers is what one adapter is told to use: its servers per family, and the DNS over HTTPS
// address of each server that has one. No servers at all means "from the network" (DHCP / router
// advertisements). With Encrypted, Windows talks only over HTTPS to each server that has an address
// in DoH, as Settings' "Encrypted only"; the others stay plain.
type DNSServers struct {
	V4, V6    []string
	DoH       map[string]string // server -> its https://.../dns-query
	Encrypted bool
}

// The DNS settings API Settings itself uses (netioapi.h, Windows 10 2004 and later; DNS over HTTPS
// per server needs Windows 11). It writes the same per-adapter values Settings > Network > DNS server
// assignment shows, and tells the DNS Client at once, so no restart or flush is needed.
var (
	modIphlp                    = windows.NewLazySystemDLL("iphlpapi.dll")
	procSetInterfaceDnsSettings = modIphlp.NewProc("SetInterfaceDnsSettings")
)

const (
	dnsSettingsVersion3 = 3

	dnsSettingIPv6       = 0x0001
	dnsSettingNameServer = 0x0002
	dnsSettingDoH        = 0x1000

	dnsServerDohProperty = 1

	dohEnable = 0x2 // DNS_DOH_SERVER_SETTINGS_ENABLE: encrypted only, with the template given
)

type dnsDohServerSettings struct {
	template *uint16
	flags    uint64
}

type dnsServerProperty struct {
	version     uint32
	serverIndex uint32
	typ         uint32
	doh         *dnsDohServerSettings // the union's only member
}

type dnsInterfaceSettings3 struct {
	version                     uint32
	flags                       uint64
	domain                      *uint16
	nameServer                  *uint16
	searchList                  *uint16
	registrationEnabled         uint32
	registerAdapterName         uint32
	enableLLMNR                 uint32
	queryAdapterName            uint32
	profileNameServer           *uint16
	disableUnconstrainedQueries uint32
	supplementalSearchList      *uint16
	cServerProperties           uint32
	serverProperties            *dnsServerProperty
	cProfileServerProperties    uint32
	profileServerProperties     *dnsServerProperty
}

// SetAdapterDNS points the adapter with this interface index at these servers, for IPv4 and IPv6,
// with encryption on or off. It needs admin rights, which the tray has.
func SetAdapterDNS(ifIndex int, s DNSServers) error {
	row := windows.MibIfRow2{InterfaceIndex: uint32(ifIndex)}
	if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row); err != nil {
		return fmt.Errorf("adapter %d: %w", ifIndex, err)
	}
	if err := setFamilyDNS(row.InterfaceGuid, false, s.V4, s); err != nil {
		return fmt.Errorf("IPv4 DNS: %w", err)
	}
	if err := setFamilyDNS(row.InterfaceGuid, true, s.V6, s); err != nil {
		return fmt.Errorf("IPv6 DNS: %w", err)
	}
	return nil
}

func setFamilyDNS(guid windows.GUID, v6 bool, servers []string, s DNSServers) error {
	list, err := windows.UTF16PtrFromString(strings.Join(servers, ","))
	if err != nil {
		return err
	}
	set := dnsInterfaceSettings3{version: dnsSettingsVersion3, flags: dnsSettingNameServer | dnsSettingDoH, nameServer: list}
	if v6 {
		set.flags |= dnsSettingIPv6
	}
	// Every server gets its encryption setting, off ones too, so nothing is left from an earlier pick.
	var props []dnsServerProperty
	var dohs []dnsDohServerSettings
	if s.Encrypted {
		dohs = make([]dnsDohServerSettings, 0, len(servers)) // never grown: props point into it
		for i, srv := range servers {
			url := s.DoH[srv]
			if url == "" {
				continue
			}
			tmpl, err := windows.UTF16PtrFromString(url)
			if err != nil {
				return err
			}
			dohs = append(dohs, dnsDohServerSettings{template: tmpl, flags: dohEnable})
			props = append(props, dnsServerProperty{version: 1, serverIndex: uint32(i), typ: dnsServerDohProperty, doh: &dohs[len(dohs)-1]})
		}
		if len(props) > 0 {
			set.cServerProperties, set.serverProperties = uint32(len(props)), &props[0]
		}
	}
	// The GUID is passed by value: on x64 a 16-byte struct goes as a pointer to a copy, on arm64 in two
	// registers, on x86 as four stack words.
	g := guid
	words := (*[4]uint32)(unsafe.Pointer(&g))
	var r uintptr
	switch runtime.GOARCH {
	case "amd64":
		r, _, _ = procSetInterfaceDnsSettings.Call(uintptr(unsafe.Pointer(&g)), uintptr(unsafe.Pointer(&set)))
	case "arm64":
		lo := uintptr(words[0]) | uintptr(words[1])<<32
		hi := uintptr(words[2]) | uintptr(words[3])<<32
		r, _, _ = procSetInterfaceDnsSettings.Call(lo, hi, uintptr(unsafe.Pointer(&set)))
	default:
		r, _, _ = procSetInterfaceDnsSettings.Call(uintptr(words[0]), uintptr(words[1]), uintptr(words[2]), uintptr(words[3]), uintptr(unsafe.Pointer(&set)))
	}
	runtime.KeepAlive(props)
	runtime.KeepAlive(dohs)
	if r != 0 {
		return windows.Errno(r)
	}
	return nil
}
