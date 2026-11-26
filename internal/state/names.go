package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const namesVersion = 1

type namesFile struct {
	Version int               `json:"version"`
	Names   map[string]string `json:"names"`
}

// NamesPath is where the names the user gave adapters in the tray menu live, beside limits.json.
// They are labels only: the adapter keeps its name in the OS, and limits stay keyed by that name. A
// name equal to the OS's name is kept: it overrides the provider's name the menu would show.
func NamesPath(dir string) string { return filepath.Join(limitsDir(dir), "names.json") }

// LoadNames reads the adapter names, keyed by the OS's name. A missing file means none.
func LoadNames(dir string) (map[string]string, error) {
	b, err := os.ReadFile(NamesPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f namesFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", NamesPath(dir), err)
	}
	names := make(map[string]string, len(f.Names))
	for adapter, name := range f.Names {
		if name = strings.TrimSpace(name); adapter != "" && name != "" {
			names[adapter] = name
		}
	}
	return names, nil
}

// SaveNames writes the adapter names atomically.
func SaveNames(dir string, names map[string]string) error {
	if err := os.MkdirAll(limitsDir(dir), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(namesFile{Version: namesVersion, Names: names}, "", "  ")
	if err != nil {
		return err
	}
	tmp := NamesPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return replaceFile(tmp, NamesPath(dir))
}
