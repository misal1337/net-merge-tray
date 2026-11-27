package tray

import (
	"net"
	"strings"

	"net-merge/internal/logx"
	"net-merge/internal/platform"
	"net-merge/internal/state"
)

// dnsProvider is a free public DNS service each adapter's DNS submenu offers.
type dnsProvider struct {
	key, title string
	v4, v6     []string
	doh        string // its DNS over HTTPS address, for Windows' encrypted DNS
}

var dnsProviders = []dnsProvider{
	{"cloudflare", "Cloudflare", []string{"1.1.1.1", "1.0.0.1"}, []string{"2606:4700:4700::1111", "2606:4700:4700::1001"}, "https://cloudflare-dns.com/dns-query"},
	{"google", "Google", []string{"8.8.8.8", "8.8.4.4"}, []string{"2001:4860:4860::8888", "2001:4860:4860::8844"}, "https://dns.google/dns-query"},
	{"quad9", "Quad9", []string{"9.9.9.9", "149.112.112.112"}, []string{"2620:fe::fe", "2620:fe::9"}, "https://dns.quad9.net/dns-query"},
	{"opendns", "OpenDNS", []string{"208.67.222.222", "208.67.220.220"}, []string{"2620:119:35::35", "2620:119:53::53"}, "https://doh.opendns.com/dns-query"},
	{"adguard", "AdGuard", []string{"94.140.14.14", "94.140.15.15"}, []string{"2a10:50c0::ad1:ff", "2a10:50c0::ad2:ff"}, "https://dns.adguard-dns.com/dns-query"},
}

const (
	dnsAutoTitle      = "Automatic (from the network)"
	dnsCustomTitle    = "Custom…"
	encryptedDNSTitle = "Encrypted DNS (DNS over HTTPS)"
	ipSettingsTitle   = "IP settings…"
)

func findDNS(key string) (dnsProvider, bool) {
	for _, p := range dnsProviders {
		if p.key == key {
			return p, true
		}
	}
	return dnsProvider{}, false
}

// knownDoH is the DNS over HTTPS address of a server one of the providers runs, or "".
func knownDoH(addr string) string {
	ip := net.ParseIP(addr)
	if ip == nil {
		return ""
	}
	for _, p := range dnsProviders {
		for _, s := range append(append([]string(nil), p.v4...), p.v6...) {
			if ip.Equal(net.ParseIP(s)) {
				return p.doh
			}
		}
	}
	return ""
}

func anyKnownDoH(servers []string) bool {
	for _, s := range servers {
		if knownDoH(s) != "" {
			return true
		}
	}
	return false
}

// rowDNS is the DNS row and IP settings row in one adapter's submenu.
type rowDNS struct {
	root, auto, custom, encrypted, ip *menuItem
	providers                         []*menuItem
}

// rowDNSClick is a click in an adapter's DNS submenu or on its IP settings row.
type rowDNSClick struct {
	row int
	key string // "auto", a provider's key, "custom", "encrypted" or "ip"
}

func listen(it *menuItem, f func()) {
	go func() {
		for range it.ClickedCh {
			f()
		}
	}()
}

// addRowDNS puts the DNS submenu and the IP settings row in an adapter's submenu, under its caps.
func (u *trayUI) addRowDNS(r *menuItem, row int) {
	if !platform.DNSSupported {
		return
	}
	addSubSeparator(r)
	d := &rowDNS{}
	click := func(it *menuItem, key string) {
		listen(it, func() { u.rowDNSClicks <- rowDNSClick{row: row, key: key} })
	}
	d.root = r.AddSubMenuItem("DNS: Automatic", "")
	d.auto = d.root.AddSubMenuItemCheckbox(dnsAutoTitle, "", false)
	click(d.auto, "auto")
	for _, p := range dnsProviders {
		it := d.root.AddSubMenuItemCheckbox(p.title, "", false)
		d.providers = append(d.providers, it)
		click(it, p.key)
	}
	d.custom = d.root.AddSubMenuItemCheckbox(dnsCustomTitle, "Type in DNS servers", false)
	click(d.custom, "custom")
	addSubSeparator(d.root)
	d.encrypted = d.root.AddSubMenuItemCheckbox(encryptedDNSTitle, "", false)
	click(d.encrypted, "encrypted")
	d.ip = r.AddSubMenuItem(ipSettingsTitle, "IP address, subnet mask, gateway and DNS servers")
	click(d.ip, "ip")
	u.rowDNS[row] = d
}

// rowDNSClick is a click in an adapter's DNS submenu.
func (u *trayUI) rowDNSClick(c rowDNSClick) {
	name := u.rowNames[c.row]
	if name == "" {
		return
	}
	ov, has := u.prefs.AdapterDNS[name]
	switch c.key {
	case "ip", "custom":
		u.openIPSettings(c.row, c.key == "custom")
		return
	case "auto": // written out, so DNS servers typed into Windows by hand go too
		u.prefs.AdapterDNS[name] = state.AdapterDNS{DNS: "auto"}
	case "encrypted":
		if !has || !rowCanEncrypt(ov) {
			return
		}
		ov.Encrypted = !ov.Encrypted
		u.prefs.AdapterDNS[name] = ov
	default:
		u.prefs.AdapterDNS[name] = state.AdapterDNS{DNS: c.key, Encrypted: has && ov.Encrypted}
	}
	u.dnsTouched[name] = true
	u.savePrefs()
	u.applyDNS()
}

// rowCanEncrypt is whether an adapter's DNS can go over HTTPS: a provider, or typed-in servers of
// which at least one is a provider's.
func rowCanEncrypt(ov state.AdapterDNS) bool {
	if _, ok := findDNS(ov.DNS); ok {
		return true
	}
	return ov.DNS == "custom" && anyKnownDoH(ov.Custom)
}

func tick(it *menuItem, want bool) {
	if it.Checked() != want {
		if want {
			it.Check()
		} else {
			it.Uncheck()
		}
	}
}

func enable(it *menuItem, on bool) {
	if on {
		it.Enable()
	} else {
		it.Disable()
	}
}

// rowDNSLabel names an adapter's DNS, as "Cloudflare · Encrypted".
func rowDNSLabel(ov state.AdapterDNS) string {
	title := "Automatic"
	switch ov.DNS {
	case "", "auto":
		return title
	case "custom":
		title = "Custom"
	default:
		p, _ := findDNS(ov.DNS)
		title = p.title
	}
	if ov.Encrypted && rowCanEncrypt(ov) {
		title += "  ·  Encrypted"
	}
	return title
}

// showRowDNS ticks an adapter's DNS choice in its submenu; present is whether it can be configured now.
func (u *trayUI) showRowDNS(row int, name string, present bool) {
	d := u.rowDNS[row]
	if d == nil {
		return
	}
	ov := u.prefs.AdapterDNS[name] // none: Automatic
	key := name + "\x00" + ov.DNS + "\x00" + strings.Join(ov.Custom, ",")
	if ov.Encrypted {
		key += "\x01"
	}
	if present {
		key += "\x02"
	}
	if key == u.lastRowDNS[row] {
		return
	}
	u.lastRowDNS[row] = key
	tick(d.auto, ov.DNS == "" || ov.DNS == "auto")
	for i, it := range d.providers {
		tick(it, ov.DNS == dnsProviders[i].key)
	}
	tick(d.custom, ov.DNS == "custom")
	can := rowCanEncrypt(ov)
	tick(d.encrypted, ov.Encrypted && can)
	enable(d.encrypted, can)
	d.root.SetTitle("DNS: " + rowDNSLabel(ov))
	enable(d.ip, present)
	enable(d.custom, present)
}

// migrateGlobalDNS gives every adapter its own copy of the DNS once picked for all of them in the
// main menu, which is gone: nothing changes in Windows.
func (u *trayUI) migrateGlobalDNS(names []string) {
	if u.prefs.DNS == "" || len(names) == 0 {
		return
	}
	for _, name := range names {
		if _, has := u.prefs.AdapterDNS[name]; !has {
			u.prefs.AdapterDNS[name] = state.AdapterDNS{DNS: u.prefs.DNS, Encrypted: u.prefs.EncryptedDNS}
		}
	}
	u.prefs.DNS, u.prefs.EncryptedDNS = "", false
	u.savePrefs()
}

// dnsFor is what one adapter should be using now, and a key that changes with any of it.
func (u *trayUI) dnsFor(name string) (platform.DNSServers, string) {
	ov := u.prefs.AdapterDNS[name]
	var s platform.DNSServers
	switch ov.DNS {
	case "", "auto":
		return s, "auto"
	case "custom":
		s.DoH = map[string]string{}
		for _, a := range ov.Custom {
			ip := net.ParseIP(a)
			if ip == nil {
				continue
			}
			if ip.To4() != nil {
				s.V4 = append(s.V4, ip.String())
			} else {
				s.V6 = append(s.V6, ip.String())
			}
			if t := knownDoH(a); t != "" {
				s.DoH[ip.String()] = t
			}
		}
	default:
		p, ok := findDNS(ov.DNS)
		if !ok {
			return s, "auto"
		}
		s.V4, s.V6 = p.v4, p.v6
		s.DoH = map[string]string{}
		for _, a := range append(append([]string(nil), p.v4...), p.v6...) {
			s.DoH[a] = p.doh
		}
	}
	s.Encrypted = ov.Encrypted && len(s.DoH) > 0
	key := ov.DNS + ":" + strings.Join(ov.Custom, ",")
	if s.Encrypted {
		key += "+doh"
	}
	return s, key
}

// dnsLeftAlone is whether net-merge has never set this adapter's DNS and won't: nothing was picked
// for it, so servers set by hand in Windows stay.
func (u *trayUI) dnsLeftAlone(name string) bool {
	_, has := u.prefs.AdapterDNS[name]
	return !has && !u.dnsTouched[name] && u.dnsApplied[name] == ""
}

// applyDNS gives every adapter that is up the DNS servers picked for it, once per adapter and choice,
// so one that comes back later gets them too.
func (u *trayUI) applyDNS() {
	if !platform.DNSSupported {
		return
	}
	for _, s := range u.sched.Snapshot() {
		if !s.Present || s.Disabled || s.Index <= 0 {
			continue
		}
		if err := u.applyDNSTo(s.Name, s.Index); err != nil {
			u.lastErr = "DNS for " + s.Name + ": " + err.Error()
			logx.Printf("error: %s\n", u.lastErr)
		}
	}
}

func (u *trayUI) applyDNSTo(name string, index int) error {
	servers, key := u.dnsFor(name)
	if u.dnsApplied[name] == key || u.dnsLeftAlone(name) {
		return nil
	}
	u.dnsApplied[name] = key // also on a failure, so it isn't retried every second
	return platform.SetAdapterDNS(index, servers)
}

func (u *trayUI) savePrefs() {
	if err := state.SavePrefs(u.stateDir, u.prefs); err != nil {
		u.lastErr = "settings: " + err.Error()
		logx.Printf("error: %v\n", err)
	}
}

// expand is a click on an adapter row's details button.
type expand struct {
	row  int
	open bool
}

// rememberExpand keeps the adapter's details open or closed across restarts.
func (u *trayUI) rememberExpand(e expand) {
	name := u.rowNames[e.row]
	if name == "" || u.prefs.Expanded[name] == e.open {
		return
	}
	if e.open {
		u.prefs.Expanded[name] = true
	} else {
		delete(u.prefs.Expanded, name)
	}
	u.savePrefs()
}
