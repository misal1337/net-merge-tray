package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

const disabledVersion = 2

// DisabledAdapter is an adapter the user turned off from the tray menu. Windows then drops its
// address, so its provider can't be looked up; what was known of it is kept here so its faded row
// still shows the provider's name and logo.
type DisabledAdapter struct {
	Name   string `json:"name"`             // the adapter's name in Windows
	ISP    string `json:"isp,omitempty"`    // its provider's name, if known
	ASN    int    `json:"asn,omitempty"`    // its provider's network, whose logo is cached by number
	NoLogo bool   `json:"noLogo,omitempty"` // the provider has no logo: a globe instead
}

type disabledFile struct {
	Version  int               `json:"version"`
	Adapters []json.RawMessage `json:"adapters"`
}

// DisabledPath is where the adapters the user turned off in the tray menu are listed, beside
// limits.json. They are keyed by the OS's name, like limits, so a rename doesn't affect them.
func DisabledPath(dir string) string { return filepath.Join(limitsDir(dir), "disabled.json") }

// LoadDisabled reads the turned-off adapters, keyed by name. A missing file means none.
func LoadDisabled(dir string) (map[string]DisabledAdapter, error) {
	b, err := os.ReadFile(DisabledPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]DisabledAdapter{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f disabledFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", DisabledPath(dir), err)
	}
	off := make(map[string]DisabledAdapter, len(f.Adapters))
	for _, raw := range f.Adapters {
		var d DisabledAdapter
		if json.Unmarshal(raw, &d) != nil {
			json.Unmarshal(raw, &d.Name) // version 1 listed names only
		}
		if d.Name != "" {
			off[d.Name] = d
		}
	}
	return off, nil
}

// SaveDisabled writes the turned-off adapters atomically.
func SaveDisabled(dir string, off map[string]DisabledAdapter) error {
	if err := os.MkdirAll(limitsDir(dir), 0o755); err != nil {
		return err
	}
	names := make([]string, 0, len(off))
	for name := range off {
		if name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	f := disabledFile{Version: disabledVersion}
	for _, name := range names {
		d := off[name]
		d.Name = name
		raw, err := json.Marshal(d)
		if err != nil {
			return err
		}
		f.Adapters = append(f.Adapters, raw)
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := DisabledPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return replaceFile(tmp, DisabledPath(dir))
}
