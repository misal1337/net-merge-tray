package state

import (
	"os"
	"testing"
)

func TestDisabledRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if off, err := LoadDisabled(dir); err != nil || len(off) != 0 {
		t.Fatalf("missing file: %v, %v", off, err)
	}
	want := DisabledAdapter{Name: "Ethernet 3", ISP: "Airtel Broadband", ASN: 24560}
	if err := SaveDisabled(dir, map[string]DisabledAdapter{"Ethernet 3": want}); err != nil {
		t.Fatal(err)
	}
	off, err := LoadDisabled(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(off) != 1 || off["Ethernet 3"] != want {
		t.Fatalf("got %v, want only %v", off, want)
	}
}

func TestDisabledReadsVersion1(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(limitsDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(DisabledPath(dir), []byte(`{"version":1,"adapters":["Wi-Fi"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	off, err := LoadDisabled(dir)
	if err != nil || off["Wi-Fi"].Name != "Wi-Fi" {
		t.Fatalf("got %v, %v", off, err)
	}
}
