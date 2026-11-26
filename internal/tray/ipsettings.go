package tray

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"net-merge/internal/platform"
	"net-merge/internal/state"
)

// ipForm is what the IP settings window shows and sends back.
type ipForm struct {
	IPAuto            bool
	IP, Mask, Gateway string
	DNSAuto           bool
	DNS1, DNS2        string
}

// ipDialog opens the IP settings window (see showIPDialog).
type ipDialog struct {
	title, subtitle string
	form            ipForm
	dnsAutoNote     string
	focusDNS        bool
	validate        func(ipForm) string
	submit          func(ipForm)
}

// ipSubmit is a Save in the IP settings window, taken on the menu goroutine.
type ipSubmit struct {
	name  string
	index int
	was   platform.IPConfig
	form  ipForm
}

// openIPSettings opens the IP settings window for the adapter in this row, with what it has now.
func (u *trayUI) openIPSettings(row int, focusDNS bool) {
	name := u.rowNames[row]
	idx := 0
	for _, x := range u.sched.Snapshot() {
		if x.Name == name && x.Present && !x.Disabled && x.Index > 0 {
			idx = x.Index
		}
	}
	if idx == 0 {
		u.lastErr = name + " is not connected"
		return
	}
	cfg, err := platform.AdapterIPConfig(idx)
	if err != nil {
		u.lastErr = "IP settings: " + err.Error()
		return
	}
	ov, has := u.prefs.AdapterDNS[name]
	custom := has && ov.DNS == "custom"
	f := ipForm{IPAuto: cfg.DHCP, IP: cfg.IP, Mask: cfg.Mask, Gateway: cfg.Gateway, DNSAuto: !custom && !focusDNS}
	dns := cfg.DNS
	if custom {
		dns = ov.Custom
	}
	if len(dns) > 0 {
		f.DNS1 = dns[0]
	}
	if len(dns) > 1 {
		f.DNS2 = dns[1]
	}

	// What Automatic DNS means here: the choice in the adapter's DNS menu.
	var note string
	noneWithStatic := false // a typed-in IP would leave the adapter with no DNS at all
	switch {
	case has && !custom && ov.DNS != "auto":
		note = "Uses this adapter's DNS menu: " + rowDNSLabel(ov) + "."
	case u.dnsLeftAlone(name) && cfg.StaticDNS:
		note = "Keeps the DNS servers set in Windows: " + strings.Join(cfg.DNS, ", ") + "."
	default:
		note = "Uses the DNS servers the network hands out."
		noneWithStatic = true
	}
	shown := u.shownName(name, u.rowAutos[row])
	sub := shown
	if shown != name {
		sub += "  ·  " + name
	}
	showIPDialog(ipDialog{
		title: "IP settings", subtitle: sub, form: f, dnsAutoNote: note, focusDNS: focusDNS,
		validate: func(v ipForm) string {
			if _, _, _, msg := checkIPForm(v); msg != "" {
				return msg
			}
			if !v.IPAuto && v.DNSAuto && noneWithStatic {
				return "With a manual IP address the network hands out no DNS servers. Choose Manual DNS, or a provider in the DNS menu."
			}
			return ""
		},
		submit: func(v ipForm) {
			select {
			case u.ipSubmits <- ipSubmit{name: name, index: idx, was: cfg, form: v}:
			default:
				dialogDone("Still applying the last change.")
			}
		},
	})
}

// saveIPSettings applies a Save from the IP settings window: DNS at once, then the address, which
// netsh takes a moment over, in the background. The window closes when both are done.
func (u *trayUI) saveIPSettings(s ipSubmit) {
	v := s.form
	ov, has := u.prefs.AdapterDNS[s.name]
	if v.DNSAuto {
		if has && ov.DNS == "custom" { // typed-in servers give way to the network's
			u.prefs.AdapterDNS[s.name] = state.AdapterDNS{DNS: "auto"}
		}
	} else {
		var servers []string
		for _, a := range []string{v.DNS1, v.DNS2} {
			if ip := net.ParseIP(strings.TrimSpace(a)); ip != nil {
				servers = append(servers, ip.String())
			}
		}
		u.prefs.AdapterDNS[s.name] = state.AdapterDNS{DNS: "custom", Custom: servers, Encrypted: has && ov.Encrypted}
	}
	u.dnsTouched[s.name] = true
	u.savePrefs()
	var dnsErr string
	if err := u.applyDNSTo(s.name, s.index); err != nil {
		dnsErr = "DNS: " + err.Error()
	}
	ip, mask, gw, _ := checkIPForm(v)
	changed := v.IPAuto != s.was.DHCP || (!v.IPAuto && (ip != s.was.IP || mask != s.was.Mask || gw != s.was.Gateway))
	if !changed {
		dialogDone(dnsErr)
		return
	}
	go func() {
		if err := platform.SetAdapterIPv4(s.name, v.IPAuto, ip, mask, gw); err != nil {
			msg := "IP address: " + err.Error()
			if dnsErr != "" {
				msg = dnsErr + "\n" + msg
			}
			dialogDone(shorten(msg, 160))
			return
		}
		dialogDone(dnsErr)
	}()
}

// checkIPForm checks what was typed and tidies it: the address and mask (a "/24" after the address,
// or 24 as the mask, are read as a prefix length) and the gateway. msg explains the first problem.
func checkIPForm(v ipForm) (ip, mask, gw, msg string) {
	if !v.DNSAuto {
		if strings.TrimSpace(v.DNS1) == "" {
			return "", "", "", "Enter a preferred DNS server."
		}
		for _, d := range []string{v.DNS1, v.DNS2} {
			if d = strings.TrimSpace(d); d != "" && net.ParseIP(d) == nil {
				return "", "", "", fmt.Sprintf("%q is not a DNS server address.", d)
			}
		}
	}
	if v.IPAuto {
		return "", "", "", ""
	}
	addr, maskText := strings.TrimSpace(v.IP), strings.TrimSpace(v.Mask)
	if a, prefix, ok := strings.Cut(addr, "/"); ok {
		addr, maskText = a, prefix
	}
	host := net.ParseIP(addr).To4()
	if host == nil {
		return "", "", "", "Enter an IPv4 address, like 192.168.1.50."
	}
	if host.IsUnspecified() || host.IsLoopback() || host.IsMulticast() || host.Equal(net.IPv4bcast) {
		return "", "", "", addr + " can't be an adapter's address."
	}
	var m net.IPMask
	if n, err := strconv.Atoi(strings.TrimPrefix(maskText, "/")); err == nil {
		if n < 1 || n > 32 {
			return "", "", "", "A prefix length is from 1 to 32."
		}
		m = net.CIDRMask(n, 32)
	} else if mi := net.ParseIP(maskText).To4(); mi != nil {
		m = net.IPMask(mi)
		if ones, bits := m.Size(); bits == 0 || ones == 0 {
			return "", "", "", maskText + " is not a subnet mask."
		}
	} else {
		return "", "", "", "Enter a subnet mask, like 255.255.255.0."
	}
	ones, _ := m.Size()
	network := host.Mask(m)
	if ones <= 30 {
		bcast := make(net.IP, 4)
		for i := range bcast {
			bcast[i] = network[i] | ^m[i]
		}
		if host.Equal(network) || host.Equal(bcast) {
			return "", "", "", addr + " is the subnet's own address, not a host's."
		}
	}
	if g := strings.TrimSpace(v.Gateway); g != "" {
		gip := net.ParseIP(g).To4()
		switch {
		case gip == nil:
			return "", "", "", "Enter the gateway as an IPv4 address, or leave it empty."
		case gip.Equal(host):
			return "", "", "", "The gateway can't be the adapter's own address."
		case !gip.Mask(m).Equal(network):
			return "", "", "", "The gateway " + g + " is not in the subnet of " + addr + "."
		}
		gw = gip.String()
	}
	return host.String(), net.IP(m).String(), gw, ""
}
