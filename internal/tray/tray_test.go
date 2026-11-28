package tray

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"net-merge/internal/engine"
	"net-merge/internal/nics"
	"net-merge/internal/state"
)

func TestShortenCountsUTF16AndKeepsRunesWhole(t *testing.T) {
	s := "net-merge ON  ↓12 ↑3.4 Mbit/s"
	if got := shorten(s, 127); got != s {
		t.Fatalf("short string changed: %q", got)
	}
	got := shorten(s, 16)
	if n := len(utf16.Encode([]rune(got))); n > 16 {
		t.Fatalf("%q is %d UTF-16 units, want <= 16", got, n)
	}
	if !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
		t.Fatalf("bad cut: %q", got)
	}
}

func TestTrayTooltipFitsWindowsLimit(t *testing.T) {
	const mbit = 125_000
	mk := func(name string, down, up float64) engine.SlotStats {
		return engine.SlotStats{Name: name, Present: true, State: "up", LinkIn: down * mbit, LinkOut: up * mbit}
	}
	two := []engine.SlotStats{mk("Ethernet 3", 16, 0.2), mk("Ethernet 4", 79, 7)}
	tip := trayTooltip(stateWord(true), 95*mbit, 7.2*mbit, two)
	for _, want := range []string{"Merging", "Eth 3 ↓16 ↑0.2", "Eth 4 ↓79 ↑7.0", "Total ↓95 ↑7.2 Mbps"} {
		if utf16Len(tip) > tooltipMax || !strings.Contains(tip, want) {
			t.Fatalf("two adapters should fit with full detail (%q), got %d chars:\n%s", want, utf16Len(tip), tip)
		}
	}
	four := append(two, mk("Wi-Fi", 55, 3), mk("Ethernet 7", 12, 1))
	tip = trayTooltip(stateWord(false), 162*mbit, 11.2*mbit, four)
	if utf16Len(tip) > tooltipMax {
		t.Fatalf("tooltip is %d chars, Windows shows only %d:\n%s", utf16Len(tip), tooltipMax+1, tip)
	}
	for _, want := range []string{"Paused", "Eth 3 ↓", "Eth 4 ↓", "WiFi ↓", "Eth 7 ↓", "Total ↓162 ↑11"} {
		if !strings.Contains(tip, want) {
			t.Fatalf("every adapter keeps its download speed and the total is always shown; %q missing:\n%s", want, tip)
		}
	}
}

func TestHeaderStateCountsWorkingConnections(t *testing.T) {
	up := engine.SlotStats{State: "up", State6: "-"}
	up6 := engine.SlotStats{State: "no internet", State6: "up"} // IPv6 alone is still internet
	down := engine.SlotStats{State: "no internet", State6: "-"}
	checking := engine.SlotStats{State: "checking", State6: "checking"}
	for _, c := range []struct {
		name string
		on   bool
		live []engine.SlotStats
		want string
	}{
		{"two", true, []engine.SlotStats{up, up}, "2 Connections Merged"},
		{"three, one over IPv6", true, []engine.SlotStats{up, up6, up}, "3 Connections Merged"},
		{"more than the menu has rows for", true, []engine.SlotStats{up, up, up, up, up}, "5 Connections Merged"},
		{"dead adapters don't count", true, []engine.SlotStats{up, up, down, checking}, "2 Connections Merged"},
		{"one is not a merge", true, []engine.SlotStats{up, down}, "Merging"},
		{"none yet", true, []engine.SlotStats{checking, checking}, "Merging"},
		{"paused", false, []engine.SlotStats{up, up}, "Paused"},
	} {
		if got := headerState(stateWord(c.on), c.on, c.live); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestHoverStateSaysMerged(t *testing.T) {
	up := engine.SlotStats{State: "up", State6: "-"}
	down := engine.SlotStats{State: "no internet", State6: "-"}
	for _, c := range []struct {
		name string
		on   bool
		live []engine.SlotStats
		want string
	}{
		{"two", true, []engine.SlotStats{up, up}, "Merged"},
		{"three", true, []engine.SlotStats{up, up, up}, "Merged"},
		{"one is not a merge", true, []engine.SlotStats{up, down}, "Merging"},
		{"paused", false, []engine.SlotStats{up, up}, "Paused"},
	} {
		if got := hoverState(stateWord(c.on), c.on, c.live); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLimitPresets(t *testing.T) {
	want := []float64{50, 100, 200, 300, 500, 1000}
	if !slices.Equal(limitPresets, want) {
		t.Fatalf("limitPresets = %v, want %v", limitPresets, want)
	}
	for _, p := range limitPresets {
		if p > engine.LimitMaxMbps {
			t.Errorf("preset %v is above the engine's maximum %v", p, float64(engine.LimitMaxMbps))
		}
	}
}

// An adapter nobody has capped is unlimited, whether or not it has been seen yet.
func TestAdaptersDefaultToUnlimited(t *testing.T) {
	var s engine.Scheduler
	if limits := s.Limits(); len(limits) != 0 {
		t.Fatalf("a new scheduler has caps: %v", limits)
	}
	if u := (engine.SlotStats{}); u.LimitMbps != 0 {
		t.Fatalf("a new adapter is capped at %v", u.LimitMbps)
	}
}

func TestLimitLabel(t *testing.T) {
	for in, want := range map[float64]string{1: "1", 2.5: "2.5", 100: "100"} {
		if got := limitLabel(in); got != want {
			t.Errorf("limitLabel(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestLimitTextUsesMbit(t *testing.T) {
	for in, want := range map[float64]string{1: "1 Mbit/s", 12.5: "12.5 Mbit/s", 1000: "1000 Mbit/s"} {
		if got := limitText(in); got != want {
			t.Errorf("limitText(%v) = %q, want %q", in, got, want)
		}
	}
	if tip := limitTip(20); !strings.Contains(tip, "20 Mbit/s") {
		t.Errorf("limitTip(20) = %q, want it to say 20 Mbit/s", tip)
	}
	if tip := limitTip(0); !strings.Contains(tip, "full speed") {
		t.Errorf("limitTip(0) = %q, want it to describe no cap", tip)
	}
}

// The adapter Windows really picks for a new connection comes first, even when the metrics say another;
// then the others by how Windows would fall back on them (IPv6 ones first, see platform.RouteCosts).
// Adapters without a default route keep their order after them.
func TestByRoutePutsWindowsPrimaryAdapterFirst(t *testing.T) {
	live := func() []engine.SlotStats {
		return []engine.SlotStats{
			{Name: "Ethernet 2", Index: 20},         // Airtel
			{Name: "Wi-Fi", Index: 17},              // no default route
			{Name: "Ethernet", Index: 9},            // Microscan
			{Name: "Off", Index: 0, Disabled: true}, // turned off from the menu
			{Name: "Ethernet 3", Index: 12},         // costs the same as Airtel: keeps its place after it
		}
	}
	names := func(l []engine.SlotStats) (n []string) {
		for _, s := range l {
			n = append(n, s.Name)
		}
		return n
	}
	cost := map[int]uint32{20: 25, 9: 15, 12: 25}
	for _, c := range []struct {
		name    string
		primary int
		want    []string
	}{
		{"Windows picks Microscan", 9, []string{"Ethernet", "Ethernet 2", "Ethernet 3", "Wi-Fi", "Off"}},
		{"Windows picks Airtel despite its metric", 20, []string{"Ethernet 2", "Ethernet", "Ethernet 3", "Wi-Fi", "Off"}},
		{"merging: Windows picks net-merge's own adapter", 44, []string{"Ethernet", "Ethernet 2", "Ethernet 3", "Wi-Fi", "Off"}},
	} {
		if got := names(byRoute(live(), c.primary, cost)); !slices.Equal(got, c.want) {
			t.Errorf("%s: order %v, want %v", c.name, got, c.want)
		}
	}
	if got := byRoute([]engine.SlotStats{{Name: "b", Index: 2}, {Name: "a", Index: 1}}, 0, nil); got[0].Name != "b" {
		t.Errorf("when Windows can't be asked the order must stay as it was, got %v", names(got))
	}
}

// Ticking one saved box must not forget the other.
func TestSaveSettingKeepsTheOthers(t *testing.T) {
	u := &trayUI{stateDir: t.TempDir()}
	if err := u.saveSetting(func(s *state.Settings) { s.HideSpeed = true }); err != nil {
		t.Fatal(err)
	}
	if err := u.saveSetting(func(s *state.Settings) { s.NoUpdateCheck = true }); err != nil {
		t.Fatal(err)
	}
	got, err := state.LoadSettings(u.stateDir)
	if err != nil || !got.HideSpeed || !got.NoUpdateCheck {
		t.Fatalf("saved %+v, %v", got, err)
	}
}
func TestSpeedNow(t *testing.T) {
	live := []engine.SlotStats{
		{Name: "en0", IP: "192.168.0.5", LinkIn: 1e6, LinkOut: 2e5},
		{Name: "en5", IP: "10.0.0.2", IP6: "2001:db8::2", LinkIn: 3e6, LinkOut: 4e5},
	}
	def := func() string { return "2001:db8::2" }
	if down, up, ok := speedNow(true, live, def); !ok || down != 4e6 || up != 6e5 {
		t.Errorf("merging: %v %v %v, want the total", down, up, ok)
	}
	if down, up, ok := speedNow(false, live, def); !ok || down != 3e6 || up != 4e5 {
		t.Errorf("paused: %v %v %v, want the default adapter's", down, up, ok)
	}
	if _, _, ok := speedNow(false, live, func() string { return "" }); ok {
		t.Error("paused with no internet: there is no default adapter to show")
	}
}

// An iPhone hotspot joined over Wi-Fi, or an adapter named with -phone, is a phone to the
// scheduler, so its row shows the phone icon although its driver says Wi-Fi.
func TestRowKindFollowsThePhoneMark(t *testing.T) {
	kinds := map[string]nics.Kind{"Wi-Fi": nics.WiFi, "Ethernet": nics.Ethernet}
	for _, c := range []struct {
		s    engine.SlotStats
		want nics.Kind
	}{
		{engine.SlotStats{Name: "Wi-Fi"}, nics.WiFi},
		{engine.SlotStats{Name: "Wi-Fi", Phone: true}, nics.Phone},
		{engine.SlotStats{Name: "Ethernet", Phone: true}, nics.Phone},
		{engine.SlotStats{Name: "Ethernet"}, nics.Ethernet},
		{engine.SlotStats{Name: "unknown"}, nics.Unknown},
	} {
		if got := rowKind(kinds, c.s); got != c.want {
			t.Errorf("%+v: %s, want %s", c.s, got, c.want)
		}
	}
}
