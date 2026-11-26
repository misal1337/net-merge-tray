//go:build !windows

package platform

import "errors"

// DNSSupported is whether SetAdapterDNS works here: the DNS menu is Windows only.
const DNSSupported = false

// DNSServers is what one adapter is told to use.
type DNSServers struct {
	V4, V6    []string
	DoH       map[string]string
	Encrypted bool
}

// IPConfig is an adapter's IPv4 settings.
type IPConfig struct {
	DHCP              bool
	IP, Mask, Gateway string
	DNS               []string
	StaticDNS         bool
}

var errNotSupported = errors.New("not supported on this OS")

// SetAdapterDNS is Windows only.
func SetAdapterDNS(int, DNSServers) error { return errNotSupported }

// AdapterIPConfig is Windows only.
func AdapterIPConfig(int) (IPConfig, error) { return IPConfig{}, errNotSupported }

// SetAdapterIPv4 is Windows only.
func SetAdapterIPv4(string, bool, string, string, string) error { return errNotSupported }
