package tray

import (
	"slices"
	"testing"

	"net-merge/internal/engine"
)

func TestTidyISP(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Microscan Internet Limited", "Microscan Internet"},
		{"Bharti Airtel Ltd., Telemedia Services", "Bharti Airtel"},
		{"Reliance Jio Infocomm Pvt Ltd", "Reliance Jio Infocomm"},
		{"Comcast Cable Communications, LLC", "Comcast Cable Communications"},
		{"Airtel Broadband", "Airtel Broadband"},
		{"Limited", "Limited"}, // never empty
	} {
		if got := tidyISP(c.in); got != c.want {
			t.Errorf("tidyISP(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestAutoNamesUseTheProviderAndNumberRepeats(t *testing.T) {
	live := []engine.SlotStats{{Name: "Ethernet"}, {Name: "Ethernet 2"}, {Name: "Ethernet 3"}, {Name: "Wi-Fi"}}
	looks := []providerLook{{isp: "Airtel Broadband"}, {isp: "Microscan Internet"}, {isp: "Airtel Broadband"}, {}}
	want := []string{"Airtel Broadband", "Microscan Internet", "Airtel Broadband 2", "Wi-Fi"}
	if got := autoNames(live, looks); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRenameAndShownName(t *testing.T) {
	u := &trayUI{stateDir: t.TempDir(), names: map[string]string{}}
	if got := u.shownName("Ethernet 2", "Airtel Broadband"); got != "Airtel Broadband" {
		t.Fatalf("no rename: %q", got)
	}
	u.rename("Ethernet 2", "Airtel Broadband", "  Airtel  ")
	if got := u.shownName("Ethernet 2", "Airtel Broadband"); got != "Airtel" {
		t.Fatalf("renamed: %q", got)
	}
	u.rename("Ethernet 2", "Airtel Broadband", "Ethernet 2") // the OS's name, over the provider's
	if got := u.shownName("Ethernet 2", "Airtel Broadband"); got != "Ethernet 2" {
		t.Fatalf("back to the OS name: %q", got)
	}
	u.rename("Ethernet 2", "Airtel Broadband", "")
	if got := u.shownName("Ethernet 2", "Airtel Broadband"); got != "Airtel Broadband" || len(u.names) != 0 {
		t.Fatalf("cleared: %q, %v", got, u.names)
	}
}
