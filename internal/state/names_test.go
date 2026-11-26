package state

import (
	"os"
	"testing"
)

func TestNamesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if got, err := LoadNames(dir); err != nil || len(got) != 0 {
		t.Fatalf("missing file: %v, %v", got, err)
	}
	want := map[string]string{"Ethernet 3": "Jio Fiber", "Wi-Fi": "Airtel"}
	if err := SaveNames(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadNames(dir)
	if err != nil || len(got) != 2 || got["Ethernet 3"] != "Jio Fiber" || got["Wi-Fi"] != "Airtel" {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestNamesDropsEmptyNames(t *testing.T) {
	dir := t.TempDir()
	body := `{"version":1,"names":{"Ethernet 3":"  ","Wi-Fi":"Wi-Fi","":"x","Ethernet 4":" Home "}}`
	if err := os.WriteFile(NamesPath(dir), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadNames(dir)
	if err != nil || len(got) != 2 || got["Ethernet 4"] != "Home" || got["Wi-Fi"] != "Wi-Fi" {
		t.Fatalf("got %v, %v", got, err)
	}
}
