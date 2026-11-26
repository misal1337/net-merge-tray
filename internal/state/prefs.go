package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const prefsVersion = 1

// Prefs are the tray menu's own settings, beside names.json.
type Prefs struct {
	Version int `json:"version"`
	// Expanded lists the adapters, by the OS's name, whose public-address details are left open.
	Expanded map[string]bool `json:"expanded,omitempty"`
	// DNS and EncryptedDNS are what the main menu's DNS submenu, now gone, had for every adapter; the
	// tray copies them to each adapter's own and clears them.
	DNS          string `json:"dns,omitempty"`
	EncryptedDNS bool   `json:"encryptedDNS,omitempty"`
	// AdapterDNS is the DNS picked for each adapter, by the OS's name; none means it is left alone.
	AdapterDNS map[string]AdapterDNS `json:"adapterDNS,omitempty"`
}

// AdapterDNS is one adapter's DNS: "auto" (from the network), a provider's key, or "custom" with the
// servers typed into the IP settings window.
type AdapterDNS struct {
	DNS       string   `json:"dns"`
	Custom    []string `json:"custom,omitempty"`
	Encrypted bool     `json:"encrypted,omitempty"`
}

// PrefsPath is where the tray menu's settings live.
func PrefsPath(dir string) string { return filepath.Join(limitsDir(dir), "prefs.json") }

// LoadPrefs reads the settings. A missing file means the defaults.
func LoadPrefs(dir string) (Prefs, error) {
	p := Prefs{Expanded: map[string]bool{}, AdapterDNS: map[string]AdapterDNS{}}
	b, err := os.ReadFile(PrefsPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return Prefs{Expanded: map[string]bool{}, AdapterDNS: map[string]AdapterDNS{}}, fmt.Errorf("%s: %w", PrefsPath(dir), err)
	}
	if p.Expanded == nil {
		p.Expanded = map[string]bool{}
	}
	if p.AdapterDNS == nil {
		p.AdapterDNS = map[string]AdapterDNS{}
	}
	return p, nil
}

// SavePrefs writes the settings atomically.
func SavePrefs(dir string, p Prefs) error {
	if err := os.MkdirAll(limitsDir(dir), 0o755); err != nil {
		return err
	}
	p.Version = prefsVersion
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := PrefsPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return replaceFile(tmp, PrefsPath(dir))
}
