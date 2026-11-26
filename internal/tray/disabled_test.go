package tray

import (
	"net"
	"strings"
	"testing"
	"time"

	"net-merge/internal/engine"
	"net-merge/internal/nics"
	"net-merge/internal/state"
)

func TestDisabledRowShowsOnlyItsName(t *testing.T) {
	s := engine.SlotStats{Name: "Ethernet 3", Present: true, State: "up", State6: "up", LinkIn: 1e6, LimitMbps: 50, Active: 4, Disabled: true}
	if got := adapterRowText("Airtel", s, true); got != "Airtel - Disabled" {
		t.Fatalf("got %q", got)
	}
	s.Disabled = false
	if got := adapterRowText("Airtel", s, true); !strings.Contains(got, "↓") || !strings.Contains(got, "flows") {
		t.Fatalf("an enabled row should keep its speeds, got %q", got)
	}
	s.Present = false
	if got := adapterRowText("Airtel", s, true); got != "Airtel - Enabling..." {
		t.Fatalf("an adapter coming back on: got %q", got)
	}
}

func TestDisabledAdapterIsNotCountedAsMerged(t *testing.T) {
	live := []engine.SlotStats{
		{Name: "A", State: "up"}, {Name: "B", State: "up"}, {Name: "C", State: "up", Disabled: true},
	}
	if n := mergedCount(true, live); n != 2 {
		t.Fatalf("mergedCount = %d, want 2", n)
	}
	live[1].Disabled = true
	if n := mergedCount(true, live); n != 0 {
		t.Fatalf("one usable connection merges nothing, got %d", n)
	}
}

func testUI(t *testing.T, names ...string) *trayUI {
	var ns []nics.Nic
	for i, n := range names {
		ns = append(ns, nics.Nic{Name: n, IP: net.IPv4(10, 0, 0, byte(i+1)), Weight: 1})
	}
	return &trayUI{
		sched: engine.NewScheduler(ns), stateDir: t.TempDir(), logos: newLogoBook(),
		off: map[string]state.DisabledAdapter{}, offSince: map[string]time.Time{},
		enabling: map[string]enablingAdapter{}, switching: map[string]bool{},
	}
}

func TestAdaptersKeepsTurnedOffOnesInPlace(t *testing.T) {
	u := testUI(t, "A", "B", "C")
	now := time.Now()
	u.adapters(now) // the order is learnt while all three are up
	// B is turned off: Windows drops it from the scan, but its row stays where it was, faded.
	u.sched.Update([]nics.Nic{{Name: "A", IP: net.IPv4(10, 0, 0, 1), Weight: 1}, {Name: "C", IP: net.IPv4(10, 0, 0, 3), Weight: 1}})
	u.off["B"], u.offSince["B"] = state.DisabledAdapter{Name: "B", ISP: "Airtel"}, now
	live, looks := u.adapters(now)
	if len(live) != 3 || live[1].Name != "B" || !live[1].Disabled || live[1].Present {
		t.Fatalf("got %+v", live)
	}
	if looks["B"].isp != "Airtel" {
		t.Fatalf("B should keep its saved provider, got %+v", looks["B"])
	}
}

func TestAdapterTurnedOnElsewhereIsNoLongerDisabled(t *testing.T) {
	u := testUI(t, "A", "B")
	u.off["B"], u.offSince["B"] = state.DisabledAdapter{Name: "B"}, time.Now().Add(-time.Minute)
	u.sched.SetDisabled("B", true)
	live, _ := u.adapters(time.Now())
	if len(u.off) != 0 || len(live) != 2 || live[1].Disabled {
		t.Fatalf("B is up in Windows again, so it should be enabled: off %v, rows %+v", u.off, live)
	}
	// Right after turning it off, a scan that still has it doesn't count.
	u.off["B"], u.offSince["B"] = state.DisabledAdapter{Name: "B"}, time.Now()
	if u.adapters(time.Now()); len(u.off) != 1 {
		t.Fatal("a late scan right after Disable must not turn it back on")
	}
}
