package tray

import (
	"testing"

	"net-merge/internal/state"
)

// The main menu's DNS, now gone, becomes each adapter's own, so nothing changes in Windows.
func TestMigrateGlobalDNS(t *testing.T) {
	dir := t.TempDir()
	u := &trayUI{stateDir: dir, dnsApplied: map[string]string{}, dnsTouched: map[string]bool{},
		prefs: state.Prefs{DNS: "cloudflare", EncryptedDNS: true, Expanded: map[string]bool{},
			AdapterDNS: map[string]state.AdapterDNS{"Ethernet 2": {DNS: "google"}}}}
	u.migrateGlobalDNS([]string{"Ethernet", "Ethernet 2"})
	if got := u.prefs.AdapterDNS["Ethernet"]; got.DNS != "cloudflare" || !got.Encrypted || len(got.Custom) != 0 {
		t.Errorf("Ethernet: %+v", got)
	}
	if got := u.prefs.AdapterDNS["Ethernet 2"]; got.DNS != "google" {
		t.Errorf("an adapter's own choice must stay: %+v", got)
	}
	if u.prefs.DNS != "" || u.prefs.EncryptedDNS {
		t.Error("the old setting must be cleared")
	}
	saved, err := state.LoadPrefs(dir)
	if err != nil || saved.AdapterDNS["Ethernet"].DNS != "cloudflare" || saved.DNS != "" {
		t.Errorf("not saved: %+v %v", saved, err)
	}
	// Ethernet now uses Cloudflare over HTTPS, the same as before.
	if s, key := u.dnsFor("Ethernet"); !s.Encrypted || len(s.V4) != 2 || key != "cloudflare:+doh" {
		t.Errorf("dnsFor: %+v %q", s, key)
	}
	// An adapter nothing was picked for is left alone.
	if _, key := u.dnsFor("Wi-Fi"); key != "auto" || !u.dnsLeftAlone("Wi-Fi") {
		t.Error("Wi-Fi should be left alone")
	}
}
