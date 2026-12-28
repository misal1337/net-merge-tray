// Package tray is the notification-area icon: green/grey for on/off, live speeds on hover, and
// a menu to pause, change the IPv6 mode, start at sign-in or quit.
package tray

import (
	"fmt"
	"image"
	"math"
	"net"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"fyne.io/systray"

	"net-merge/internal/engine"
	"net-merge/internal/i18n"
	"net-merge/internal/icon"
	"net-merge/internal/logx"
	"net-merge/internal/nics"
	"net-merge/internal/platform"
	"net-merge/internal/state"
	"net-merge/internal/tun"
	"net-merge/internal/update"
)

const trayRows = 4 // adapters shown in the menu; extra rows stay hidden

// Run shows the tray icon and blocks until Quit, and closes ready once the icon exists. With
// startOn it merges as soon as it can (at once, or, with autoPause, once two connections work).
func Run(t *tun.Tun, sched *engine.Scheduler, bal *engine.Balancer, stateDir, version string, startOn, autoPause bool, ready chan struct{}) {
	ui := &trayUI{tun: t, sched: sched, bal: bal, stateDir: stateDir, version: version, startOn: startOn,
		iconOn: icon.Tray(true), iconOff: icon.Tray(false), ready: ready}
	ui.ap.enabled = autoPause
	exit := func() { removeTraySpeed(); t.Close(); state.Clear(stateDir) }
	systray.Run(ui.onReady, exit)
	exit() // macOS's Run returns on Quit without calling onExit; both are idempotent
}

type trayUI struct {
	tun      *tun.Tun
	bal      *engine.Balancer
	sched    *engine.Scheduler
	stateDir string
	version  string
	startOn  bool
	iconOn   []byte
	iconOff  []byte
	ready    chan struct{} // closed once the tray icon exists

	ap autoPauser

	limitClicks chan limitClick
	rowMu       sync.Mutex // guards rowNames: the submenu click handlers read it from their own goroutines
	rowNames    [trayRows]string
	limitUnlim  [trayRows]*menuItem
	limitPreset [trayRows][]*menuItem

	names      map[string]string // the user's names for adapters, keyed by the OS's name
	renames    chan rename
	renameItem [trayRows]*menuItem
	rowAutos   [trayRows]string // each row's name before any rename: its provider's, or the OS's
	lastRename [trayRows]string
	logos      *logoBook
	lastLook   [trayRows]adapterLook
	ips        *ipBook
	lastDetail [trayRows]string // what each row's details button last showed

	offClicks chan string // the adapter whose Disable/Enable entry was clicked
	offItem   [trayRows]*menuItem
	lastOff   [trayRows]*bool                  // what each row's toggle and fading last showed; nil = not yet
	off       map[string]state.DisabledAdapter // adapters turned off in Windows from this menu
	offSince  map[string]time.Time             // when each was turned off, to tell a late rescan from Windows turning it on
	enabling  map[string]enablingAdapter       // turned back on, until Windows gives it an address
	order     []string                         // adapter names in the order first seen, so rows keep their places
	routeCost map[int]uint32                   // each adapter's default-route cost (platform.RouteCosts), by index
	routeAt   time.Time                        // when routeCost and primary were read
	primary   int                              // the adapter Windows picks for the internet (platform.PrimaryIndex), 0 if unknown
	switching map[string]bool                  // netsh is still running for it
	switched  chan switchDone

	prefs      state.Prefs
	expands    chan expand
	lastExpand [trayRows]string // the adapter each row's details were last opened or closed for

	updateItem  *menuItem // the version / "Update to vX.Y" row (Windows), else nil
	checked     chan checkResult
	checkNow    chan struct{}
	installDone chan error
	offer       update.Release // the newer release the row offers
	updating    bool           // its download and install are running

	header, toggleItem, v6Item, autoItem, signInItem *menuItem
	checkItem                                        *menuItem   // Internet Check, a submenu of checkChoices
	checkChoice                                      []*menuItem // in checkChoices order
	checkClicks                                      chan string
	speedItem                                        *menuItem // macOS and Windows, else nil
	showSpeed                                        bool
	lastSpeed                                        string
	rows                                             []*menuItem
	lastOn                                           *bool
	lastHeader                                       string
	lastTip                                          string
	lastRows                                         [trayRows]string
	lastErr                                          string
	busyUntil                                        time.Time
	kindsKey                                         string
	kinds                                            map[string]nics.Kind
	lastKinds                                        [trayRows]nics.Kind
}

func (u *trayUI) setupMenu() *menuItem {
	if u.ready != nil {
		close(u.ready)
	}
	settings, _ := state.LoadSettings(u.stateDir) // a bad file was already reported at start
	// This fork's own rows are in English only, so the whole menu is, and there is no Language row.
	i18n.Set(i18n.LangEN)
	startMenu(settings.PlainMenu)
	d := i18n.S()
	systray.SetIcon(u.iconOff)
	systray.SetTooltip("net-merge")
	u.header = addMenuItem("net-merge", "")
	u.header.Disable()
	addSeparator()
	u.limitClicks = make(chan limitClick, trayRows)
	u.renames = make(chan rename, trayRows)
	u.logos = newLogoBook()
	u.ips = newIPBook()
	if names, err := state.LoadNames(u.stateDir); err != nil {
		logx.Printf("warning: adapter names: %v\n", err)
		u.names = map[string]string{}
	} else {
		u.names = names
	}
	var err error
	if u.prefs, err = state.LoadPrefs(u.stateDir); err != nil {
		logx.Printf("warning: settings: %v\n", err) // the defaults are used
	}
	u.expands = make(chan expand, trayRows)
	u.offClicks = make(chan string, trayRows)
	u.switched = make(chan switchDone, trayRows)
	u.offSince, u.enabling, u.switching = map[string]time.Time{}, map[string]enablingAdapter{}, map[string]bool{}
	if off, err := state.LoadDisabled(u.stateDir); err != nil {
		logx.Printf("warning: disabled adapters: %v\n", err)
		u.off = map[string]state.DisabledAdapter{}
	} else {
		u.off = off
		for name := range off {
			u.sched.SetDisabled(name, true)
			u.offSince[name] = time.Now()
		}
	}
	for i := 0; i < trayRows; i++ {
		r := addMenuItem("", d.RowCapTip)
		setAdapterIcon(r, nics.Unknown)
		u.rows = append(u.rows, r)
		addLimit := func(mbitPerSec float64, title string) *menuItem {
			it := r.AddSubMenuItemCheckbox(title, limitTip(mbitPerSec), false)
			go func() {
				for range it.ClickedCh {
					u.limitClicks <- u.limitClickFor(i, mbitPerSec)
				}
			}()
			return it
		}
		for _, mbitPerSec := range limitPresets {
			u.limitPreset[i] = append(u.limitPreset[i], addLimit(mbitPerSec, limitText(mbitPerSec)))
		}
		u.limitUnlim[i] = addLimit(0, "Unlimited")
		u.offItem[i] = addToggle(r)
		go func() {
			for range u.offItem[i].ClickedCh {
				u.offClicks <- u.rowName(i) // not the row number: rows move when an adapter goes
			}
		}()
		if ch := expandedCh(r); ch != nil {
			go func() {
				for open := range ch {
					u.expands <- expand{adapter: u.rowName(i), open: open}
				}
			}()
		}
		if it, typed := addRename(r); it != nil {
			u.renameItem[i] = it
			go func() {
				for s := range typed {
					u.renames <- rename{adapter: u.rowName(i), name: s}
				}
			}()
		}
		// Add the children while the row is still in the menu: on Windows a hidden item is
		// removed from the menu, so converting it to a submenu afterwards fails and only the
		// entries added later (when they are first checked) would appear.
		r.Hide()
	}
	addSeparator()
	// Our fork names each adapter after its provider with a logo (logos.go), so upstream's Show ISP
	// Names row and its lookups are left out, as are upstream's version and Check For Updates rows (this fork has one row of its own above Quit for its
	// version and updates, see update.go).
	u.v6Item = addMenuItemCheckbox("Use All Adapters", "Ticked: apps are pushed to IPv4 so every adapter is used. Unticked: IPv6 is allowed and funnels onto the adapters that have it.", u.bal.V6Mode() == engine.V6Auto)
	u.autoItem = addMenuItemCheckbox("Auto-Pause", "Pauses merging by itself when fewer than two connections have internet, and starts it again when a second one works. Pausing or starting by hand always wins.", u.ap.enabled)
	u.checkItem = addMenuItem("Internet Check", "How net-merge tells that a connection reaches the internet. Pick another if a connection shows no internet while websites work on it.")
	u.checkClicks = make(chan string, 1)
	for _, mode := range checkChoices {
		it := u.checkItem.AddSubMenuItemCheckbox(i18n.CheckTitle(mode), i18n.CheckTip(mode), false)
		u.checkChoice = append(u.checkChoice, it)
		go func(mode string) {
			for range it.ClickedCh {
				u.checkClicks <- mode
			}
		}(mode)
	}
	u.showCheck(settings)
	u.signInItem = addMenuItemCheckbox("Start at Sign-In", "Starts net-merge when you sign in, with no password or admin prompt.", platform.AutostartEnabled())
	u.showSpeed = !settings.HideSpeed
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" { // Linux panels: net-merge status -waybar
		u.speedItem = addMenuItemCheckbox(d.ShowSpeed, d.ShowSpeedTip, u.showSpeed)
		setSymbol(u.speedItem, "speed")
	}
	u.toggleItem = addMenuItem("Start Merging", "")
	if selfUpdates {
		u.checked, u.checkNow, u.installDone = make(chan checkResult, 1), make(chan struct{}, 1), make(chan error, 1)
		u.updateItem = addMenuItem(versionTitle(u.version, checkNone), versionTip)
	}
	quit := addMenuItem("Quit", "Turns system-wide mode off and exits")
	for it, name := range map[*menuItem]string{
		u.header: "speed", u.v6Item: "globe",
		u.autoItem: "link", u.checkItem: "check", u.signInItem: "person", u.toggleItem: "play",
		quit: "power",
	} {
		setSymbol(it, name)
	}
	setHeaderSymbol(u.header, "network") // until the first refresh says merging or paused
	return quit
}

func (u *trayUI) onReady() {
	quit := u.setupMenu()
	if u.updateItem != nil {
		go u.watchUpdates()
	}

	go func() {
		u.ap.start(u.startOn)
		switch {
		case !u.startOn:
		case u.ap.enabled:
			// Merging starts when two connections work. The adapter is made now, before a phone is
			// plugged in, because on macOS making it later would drop that phone's link.
			if err := u.tun.Warm(); err != nil {
				logx.Printf("warning: %v\n", err)
			}
		default:
			u.turn(true)
		}
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			u.refresh()
			select {
			case <-u.toggleItem.ClickedCh:
				u.manual(!u.tun.IsOn())
			case <-u.autoItem.ClickedCh:
				u.toggleAutoPause()
			case <-u.signInItem.ClickedCh:
				on := !u.signInItem.Checked()
				u.lastErr = ""
				if err := platform.SetAutostart(on); err != nil {
					u.lastErr = "start at sign-in: " + err.Error()
					logx.Printf("error: %s\n", u.lastErr)
				} else if on {
					u.signInItem.Check()
				} else {
					u.signInItem.Uncheck()
				}
			case <-u.v6Item.ClickedCh:
				if u.v6Item.Checked() {
					u.v6Item.Uncheck()
					u.bal.SetV6Mode(engine.V6On)
				} else {
					u.v6Item.Check()
					u.bal.SetV6Mode(engine.V6Auto)
				}
			case e := <-u.expands:
				u.rememberExpand(e)
			case name := <-u.offClicks:
				u.toggleAdapter(name)
				u.refresh()
			case d := <-u.switched:
				u.finishSwitch(d)
				u.refresh()
			case rn := <-u.renames:
				u.rename(rn.adapter, u.autoName(rn.adapter), rn.name)
				u.refresh()
			case <-u.speedClicks():
				on := !u.speedItem.Checked()
				u.lastErr = ""
				if err := u.saveSetting(func(s *state.Settings) { s.HideSpeed = !on }); err != nil {
					u.lastErr = "show speed: " + err.Error()
					logx.Printf("error: %s\n", u.lastErr)
					continue
				}
				if on {
					u.speedItem.Check()
				} else {
					u.speedItem.Uncheck()
				}
				u.showSpeed = on
			case r := <-u.checked:
				u.showUpdateCheck(r)
			case <-u.updateClicks():
				u.rowClicked()
			case err := <-u.installDone:
				if u.finishUpdate(err) {
					systray.Quit() // the new exe waits for this one to exit, then takes over
					return
				}
			case mode := <-u.checkClicks:
				u.setCheck(state.CheckRequest{Mode: mode})
			case c := <-u.limitClicks:
				u.applyLimit(c.name, c.mbitPerSec)
			case <-quit.ClickedCh:
				systray.Quit()
				return
			case <-tick.C:
				if req, ok := state.TakeAlias(u.stateDir); ok {
					// `net-merge alias` from a terminal: kept for `net-merge status`, and shown in the
					// menu as if it was typed into the adapter's Rename box.
					if err := state.SetAlias(u.stateDir, req.Adapter, req.Alias); err != nil {
						u.lastErr = "alias: " + err.Error()
					} else {
						u.rename(req.Adapter, u.autoName(req.Adapter), req.Alias)
					}
				}
				if req, ok := state.TakeCheck(u.stateDir); ok { // `net-merge internet-check ...`
					u.setCheck(req)
				}
				if req, ok := state.TakeLimit(u.stateDir); ok { // `net-merge limit ...` from a terminal
					u.applyLimit(req.Adapter, req.Mbps)
				}
				switch { // `net-merge on|off|quit` from a terminal
				case state.TakeMarker(u.stateDir, "quit"):
					systray.Quit()
					return
				case state.TakeMarker(u.stateDir, "off"):
					u.manual(false)
				case state.TakeMarker(u.stateDir, "on"):
					u.manual(true)
				}
				switch u.ap.tick(time.Now(), u.tun.IsOn(), u.usable(), u.movingFlows()) {
				case autoPause:
					u.turn(false)
				case autoResume:
					if u.turn(true); !u.tun.IsOn() {
						u.ap.resumeFailed()
					}
				}
			}
		}
	}()
}

// manual is a switch by the user (menu or `net-merge on|off`), which pausing by itself must respect.
func (u *trayUI) manual(on bool) {
	u.ap.userSet(on, u.usable())
	u.turn(on)
}

// usable is how many connections reach the internet right now.
func (u *trayUI) usable() (n int) {
	for _, s := range u.sched.Snapshot() {
		if s.Present && hasInternet(s) {
			n++
		}
	}
	return n
}

// hasInternet is whether the connection can be merged: it reaches the internet and isn't turned off.
func hasInternet(s engine.SlotStats) bool {
	return !s.Disabled && (s.State == "up" || s.State6 == "up")
}

// movingFlows is how many connections net-merge is relaying while data is really moving. Idle
// keep-alive connections are always open, so they don't count and don't hold back a pause.
func (u *trayUI) movingFlows() (n int64) {
	var rate float64
	for _, s := range u.sched.Snapshot() {
		if s.Present {
			n += s.Active
			rate += s.RateIn + s.RateOut
		}
	}
	if rate < quietRate {
		return 0
	}
	return n
}

func (u *trayUI) turn(on bool) {
	u.lastErr = ""
	if !on {
		u.tun.Off()
		state.Clear(u.stateDir)
		return
	}
	u.setHeader(i18n.S().TurningOn, "sync")
	if err := u.tun.On(); err != nil {
		u.lastErr = err.Error()
		logx.Printf("error: %v\n", err)
	}
}

// setHeader shows the first row; symbol is its icon in the Windows menu ("speed", "pause", ...), which
// can no longer be told from the text once the menu is not in English.
func (u *trayUI) setHeader(s, symbol string) {
	if s != u.lastHeader {
		u.header.SetTitle(s)
		setHeaderSymbol(u.header, symbol)
		u.lastHeader = s
	}
}

func (u *trayUI) refresh() {
	live, offLooks := u.adapters(time.Now())
	u.refreshMenu(u.tun.IsOn(), live, offLooks)
}

// refreshMenu shows live, the menu's adapters (see adapters); offLooks is the saved look of the ones
// Windows no longer reports.
func (u *trayUI) refreshMenu(on bool, live []engine.SlotStats, offLooks map[string]providerLook) {
	u.refreshKinds(live)
	if u.lastOn == nil || *u.lastOn != on {
		if on {
			systray.SetIcon(u.iconOn)
			u.toggleItem.SetTitle(i18n.S().PauseMerging)
			setSymbol(u.toggleItem, "pause")
		} else {
			systray.SetIcon(u.iconOff)
			u.toggleItem.SetTitle(i18n.S().StartMerging)
			setSymbol(u.toggleItem, "play")
		}
		u.lastOn = &on
	}

	// Speeds are each adapter's real traffic from the OS's counters, i.e. every app (qBittorrent binds
	// to adapters directly and never passes through net-merge), and they are shown even when paused.
	var down, up float64
	for _, s := range live {
		down += s.LinkIn
		up += s.LinkOut
	}
	u.refreshSpeed(on, live)
	state := stateWord(on)
	if !on && u.ap.enabled && u.ap.waiting && !u.ap.manualOff {
		state = i18n.S().PausedOneConn
	}

	if u.lastErr != "" {
		u.setHeader(i18n.S().ErrorPrefix+shorten(u.lastErr, 70), "warning")
	} else {
		symbol := "pause"
		if on {
			symbol = "speed"
		}
		u.setHeader(fmt.Sprintf("%s  ·  Total ↓%s ↑%s Mbps", headerState(state, on, live), mbps(down), mbps(up)), symbol)
	}

	looks := make([]providerLook, len(live))
	if showsLogos {
		for i, s := range live {
			if look, ok := offLooks[s.Name]; ok && !s.Present {
				looks[i] = look
			} else {
				looks[i] = u.logos.get(s)
			}
		}
	}
	autos := autoNames(live, looks)
	shownNames := make([]string, len(live))
	for i, s := range live {
		shownNames[i] = u.shownName(s.Name, autos[i])
	}

	for i, r := range u.rows {
		name := ""
		if i < len(live) {
			name = live[i].Name
		}
		if name != u.lastExpand[i] { // the row now shows another adapter: open it as that one was left
			setExpanded(r, name != "" && u.prefs.Expanded[name])
			u.lastExpand[i] = name
		}
		if i >= len(live) {
			if u.lastRows[i] != "" {
				r.Hide()
				u.lastRows[i] = ""
				u.setRowName(i, "")
				u.rowAutos[i] = ""
				u.lastRename[i] = ""
				u.lastLook[i] = adapterLook{}
				u.lastOff[i] = nil
				u.lastDetail[i] = ""
				u.lastKinds[i] = ""
				setDetails(r, "", nil)
			}
			continue
		}
		s := live[i]
		u.setRowName(i, s.Name)
		u.rowAutos[i] = autos[i]
		shown := shownNames[i]
		if key := shown + "\x00" + autos[i]; key != u.lastRename[i] {
			setRenameText(u.renameItem[i], shown, autos[i])
			u.lastRename[i] = key
		}
		look := adapterLook{name: s.Name, logo: looks[i].logo, none: looks[i].none}
		if look != u.lastLook[i] {
			setAdapterLook(r, look.name, look.logo, look.none)
			u.lastLook[i] = look
		}
		if off := s.Disabled; u.lastOff[i] == nil || *u.lastOff[i] != off {
			setFaded(r, off)
			if off {
				u.offItem[i].SetTitle(enableTitle)
			} else {
				u.offItem[i].SetTitle(disableTitle)
			}
			u.lastOff[i] = &off
		}
		// The button after the name opens the adapter's public addresses; a turned-off adapter has none.
		var head string
		var lines []string
		if showsLogos && s.Present && !s.Disabled {
			head, lines = shown, u.ips.lines(s)
		}
		if key := head + "\x00" + strings.Join(lines, "\x00"); key != u.lastDetail[i] {
			setDetails(r, head, lines)
			u.lastDetail[i] = key
		}
		txt := menuText(adapterRowText(shown, s, on))
		if txt != u.lastRows[i] {
			r.SetTitle(txt)
			r.Show()
			u.lastRows[i] = txt
		}
		kind := rowKind(u.kinds, s)
		if kind != u.lastKinds[i] {
			setAdapterIcon(r, kind)
			u.lastKinds[i] = kind
		}
		u.showLimit(i, s.LimitMbps)
	}

	// Hover tooltip: one line per adapter, so speeds are visible without opening the menu.
	named := make([]engine.SlotStats, len(live))
	for i, s := range live {
		named[i] = s
		named[i].Name = shownNames[i]
	}
	tip := trayTooltip(hoverState(state, on, live), down, up, named)
	if tip != u.lastTip {
		systray.SetTooltip(tip)
		u.lastTip = tip
	}
}

// refreshKinds asks the hardware what each adapter is (Wi-Fi, Ethernet, phone) only when the set of
// adapters or their addresses change.
func (u *trayUI) refreshKinds(live []engine.SlotStats) {
	var key strings.Builder
	for _, s := range live {
		fmt.Fprintf(&key, "%s/%s/%s\x00", s.Name, s.IP, s.IP6)
	}
	if key.String() != u.kindsKey {
		u.kindsKey = key.String()
		u.kinds = nics.AdapterKinds()
		platform.AddressesChanged() // PrimaryIndex's address table is out of date
	}
}

// rowKind is the icon of an adapter's row. The driver and description decide it, except for a link
// the scheduler treats as a phone: an iPhone hotspot joined over Wi-Fi (found by its address) or an
// adapter named with -phone, which its driver doesn't reveal.
func rowKind(kinds map[string]nics.Kind, s engine.SlotStats) nics.Kind {
	if s.Phone {
		return nics.Phone
	}
	if k := kinds[s.Name]; k != "" {
		return k
	}
	return nics.Unknown
}

func (u *trayUI) toggleAutoPause() {
	want := !u.autoItem.Checked()
	if want {
		u.autoItem.Check()
	} else {
		u.autoItem.Uncheck()
	}
	u.ap.setEnabled(want, u.tun.IsOn())
	_, err := state.UpdateTrayPreferences(u.stateDir, func(p *state.TrayPreferences) {
		v := want
		p.AutoPause = &v
	})
	if err != nil {
		u.lastErr = "auto-pause preference: " + err.Error()
		logx.Printf("error: %s\n", u.lastErr)
	}
}

// effectiveState returns the adapter state shown in tray labels, falling back
// to IPv6 when IPv4 is unset ("-").
func effectiveState(s engine.SlotStats) string {
	if s.State == "-" && s.State6 != "" {
		return s.State6
	}
	return s.State
}

// Windows 11 shows only the first 64 characters of a tray tooltip (measured: the text stopped mid-
// line at exactly 64), although the API accepts 128. So the hover text drops detail until it fits.
const tooltipMax = 63

// stateWord is how the tray names the two states.
func stateWord(on bool) string {
	if on {
		return i18n.S().StateMerging
	}
	return i18n.S().StatePaused
}

// headerState is the start of the menu's status line. While merging it counts the connections that
// have internet, as "3 Connections Merged". Below two nothing is really being merged, so it keeps the
// plain state word. The Windows menu recognises this wording to draw the row's tick and colours.
func headerState(state string, on bool, live []engine.SlotStats) string {
	if n := mergedCount(on, live); n > 0 {
		return fmt.Sprintf("%d Connections Merged", n)
	}
	return state
}

// hoverState is the first line of the hover tooltip, which has no room for the count.
func hoverState(state string, on bool, live []engine.SlotStats) string {
	if mergedCount(on, live) > 0 {
		return "Merged"
	}
	return state
}

// mergedCount is how many connections are really being merged: 0 when paused or with fewer than two.
func mergedCount(on bool, live []engine.SlotStats) int {
	n := 0
	for _, s := range live {
		if hasInternet(s) {
			n++
		}
	}
	if on && n >= 2 {
		return n
	}
	return 0
}

// trayTooltip lists each adapter's speed and a Total line, e.g.
//
//	Merged
//	Eth 3 ↓16 ↑0.2
//	Eth 4 ↓79 ↑7.0
//	Total ↓95 ↑7.2 Mbps
//
// It drops detail (the app name, then per-adapter upload, then the unit) until it fits; every
// adapter keeps its download speed and the total is always shown.
func trayTooltip(state string, down, up float64, live []engine.SlotStats) string {
	d := i18n.S()
	build := func(head string, withUp bool, unit string) string {
		lines := []string{head}
		for _, s := range live {
			if s.Disabled {
				lines = append(lines, shortName(s.Name)+" off")
				continue
			}
			l := shortName(s.Name) + " ↓" + mbps(s.LinkIn)
			if withUp {
				l += " ↑" + mbps(s.LinkOut)
			}
			if effectiveState(s) == "no internet" && s.State6 != "up" {
				l += " " + d.TooltipNoNet
			}
			lines = append(lines, l)
		}
		lines = append(lines, d.TooltipTotal+"↓"+mbps(down)+" ↑"+mbps(up)+unit)
		return strings.Join(lines, "\n")
	}
	leanest := build(state, false, "")
	for _, t := range []string{
		build(fmt.Sprintf(d.TooltipHeadFormat, state), true, d.TooltipMbps),
		build(state, true, d.TooltipMbps),
		build(state, false, d.TooltipMbps),
		leanest,
	} {
		if utf16Len(t) <= tooltipMax {
			return t
		}
	}
	return shorten(leanest, tooltipMax)
}

// shortName keeps adapter names short enough for the tooltip ("Ethernet 3" -> "Eth 3").
var shortNamer = strings.NewReplacer("Ethernet", "Eth", "Wi-Fi", "WiFi", "Local Area Connection", "LAN", "Cellular", "Cell")

func shortName(n string) string { return shortNamer.Replace(n) }

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// mbps formats bytes/s as Mbit/s compactly: one decimal below 10, whole numbers above.
func mbps(bytesPerSec float64) string { return Mbps(bytesPerSec) }

// Mbps writes a rate the way the tray does, for other places that show one.
func Mbps(bytesPerSec float64) string {
	m := bytesPerSec * 8 / 1e6
	if m < 9.95 {
		return fmt.Sprintf("%.1f", m)
	}
	return fmt.Sprintf("%.0f", m)
}

// shorten cuts s to at most n UTF-16 units (what Windows counts), ending in an ellipsis.
func shorten(s string, n int) string {
	if utf16Len(s) <= n {
		return s
	}
	units := 0
	for i, r := range s {
		w := utf16.RuneLen(r)
		if units+w > n-1 {
			return s[:i] + "…"
		}
		units += w
	}
	return s
}

// The entry in each adapter's submenu that turns it off or back on. The Windows menu picks its icons
// from these exact words.
const (
	disableTitle = "Disable adapter"
	enableTitle  = "Enable adapter"
)

// adapterRowText is an adapter's row in the menu, as "Airtel:  ↓16 ↑0.2 Mbps  (12 flows)  +IPv6". A
// turned-off adapter shows only its name, as "Airtel - Disabled", beside its logo, and one just
// turned back on shows "Airtel - Enabling..." until Windows gives it an address.
func adapterRowText(shown string, s engine.SlotStats, on bool) string {
	switch {
	case s.Disabled:
		return shown + " - Disabled"
	case !s.Present:
		return shown + " - Enabling..."
	}
	txt := fmt.Sprintf("%s:  ↓%s ↑%s Mbps", shown, mbps(s.LinkIn), mbps(s.LinkOut))
	if s.LimitMbps > 0 {
		txt += "  limit " + limitText(s.LimitMbps)
	}
	if on {
		txt += fmt.Sprintf("  (%d flows)", s.Active)
	}
	if s.State != "up" && s.State6 != "up" { // neither family verified yet, or no internet
		txt += "  - " + effectiveState(s)
	}
	if s.State6 == "up" {
		txt += "  +IPv6"
	}
	return txt
}

const (
	// offGrace is how long a turned-off adapter may still show up in a scan before that is taken to
	// mean it was turned back on outside net-merge (Network Connections, Device Manager).
	offGrace = 20 * time.Second
	// enableWait is how long a turned-on adapter shows "Enabling..." while it waits for an address.
	enableWait = 45 * time.Second
)

// enablingAdapter is one just turned back on; its saved look is kept until it is back in the scan.
type enablingAdapter struct {
	since time.Time
	saved state.DisabledAdapter
}

// switchDone is netsh's answer for an adapter turned off or on.
type switchDone struct {
	name string
	on   bool
	err  error
}

// adapters lists the menu's adapters: those Windows has up, then ones turned off from here (which
// Windows no longer reports) and ones still coming back on, all in the order first seen. offLooks
// is the saved provider of each of the latter, as they can't be looked up.
func (u *trayUI) adapters(now time.Time) (live []engine.SlotStats, offLooks map[string]providerLook) {
	present := map[string]engine.SlotStats{}
	for _, s := range u.sched.Snapshot() {
		if s.Present {
			present[s.Name] = s
		}
	}
	changed := false
	for name := range u.off {
		if _, up := present[name]; up && !u.switching[name] && now.Sub(u.offSince[name]) > offGrace {
			delete(u.off, name) // turned back on outside net-merge
			delete(u.offSince, name)
			u.sched.SetDisabled(name, false)
			changed = true
		}
	}
	if changed {
		u.saveOff()
	}
	for name, e := range u.enabling {
		if _, up := present[name]; up || now.Sub(e.since) > enableWait {
			delete(u.enabling, name)
		}
	}
	add := func(name string) {
		for _, n := range u.order {
			if n == name {
				return
			}
		}
		u.order = append(u.order, name)
	}
	byName := map[string]engine.SlotStats{}
	offLooks = map[string]providerLook{}
	limits := u.sched.Limits()
	for name, s := range present {
		if _, off := u.off[name]; !off {
			s.Disabled = false // it may have been turned on again just above
			byName[name] = s
		}
	}
	for name, d := range u.off {
		byName[name] = engine.SlotStats{Name: name, State: "-", State6: "-", Disabled: true, LimitMbps: limits[name]}
		offLooks[name] = u.logos.offline(d.ISP, d.ASN, d.NoLogo)
	}
	for name, e := range u.enabling {
		if _, ok := byName[name]; !ok {
			byName[name] = engine.SlotStats{Name: name, State: "-", State6: "-", LimitMbps: limits[name]}
			offLooks[name] = u.logos.offline(e.saved.ISP, e.saved.ASN, e.saved.NoLogo)
		}
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names) // new names join the order alphabetically, the rest keep their places
	for _, name := range names {
		add(name)
	}
	for _, name := range u.order {
		if s, ok := byName[name]; ok {
			live = append(live, s)
		}
	}
	if u.routeAt.IsZero() || now.Sub(u.routeAt) >= routeEvery {
		u.routeCost, u.routeAt = platform.RouteCosts(), now
		u.primary, _ = platform.PrimaryIndex()
	}
	return byRoute(live, u.primary, u.routeCost), offLooks
}

// routeEvery is how often Windows is asked again which adapter it uses. It changes only when an
// adapter comes or goes, or its settings change.
const routeEvery = 5 * time.Second

// byRoute puts the adapter Windows is using for the internet first: primary, the one Windows itself
// picks for a new connection. While merging, Windows picks net-merge's own adapter, which has no row,
// and then the route costs decide. The others follow in the order Windows would fall back on them, by
// cost; adapters with no default route (turned off, or still coming back on) come last. Ties, and
// everything when Windows can't be asked, keep the order they were in.
func byRoute(live []engine.SlotStats, primary int, cost map[int]uint32) []engine.SlotStats {
	rank := func(s engine.SlotStats) (top bool, c uint32, routed bool) {
		if s.Disabled || s.Index == 0 {
			return false, 0, false
		}
		c, routed = cost[s.Index]
		return primary != 0 && s.Index == primary, c, routed
	}
	sort.SliceStable(live, func(i, j int) bool {
		ti, ci, ri := rank(live[i])
		tj, cj, rj := rank(live[j])
		switch {
		case ti != tj:
			return ti
		case ri != rj:
			return ri
		}
		return ri && ci < cj
	})
	return live
}

// toggleAdapter turns an adapter off in Windows, as Network Connections' Disable does, or back on.
// Windows runs it in the background; the row fades at once, and goes back if Windows refuses. The
// last adapter that is up can't be turned off, as the PC would then have no internet at all.
func (u *trayUI) toggleAdapter(name string) {
	if name == "" || u.switching[name] {
		return
	}
	u.lastErr = ""
	_, isOff := u.off[name]
	if !isOff {
		left := 0
		for _, s := range u.sched.Snapshot() {
			if _, off := u.off[s.Name]; s.Present && !off && s.Name != name {
				left++
			}
		}
		if left == 0 {
			u.lastErr = "keep at least one adapter enabled"
			return
		}
		d := state.DisabledAdapter{Name: name}
		if look, asn := u.logos.remembered(name); asn != 0 {
			d.ISP, d.ASN, d.NoLogo = look.isp, asn, look.none
		}
		u.off[name], u.offSince[name] = d, time.Now()
		u.sched.SetDisabled(name, true) // no new flows while Windows takes it down
	} else {
		u.enabling[name] = enablingAdapter{since: time.Now(), saved: u.off[name]}
		delete(u.off, name)
		delete(u.offSince, name)
		u.sched.SetDisabled(name, false)
	}
	u.saveOff()
	u.switching[name] = true
	on := isOff
	go func() { u.switched <- switchDone{name: name, on: on, err: platform.SetAdapterEnabled(name, on)} }()
}

// finishSwitch takes netsh's answer; on a failure the row goes back to how it was.
func (u *trayUI) finishSwitch(d switchDone) {
	delete(u.switching, d.name)
	if d.err == nil {
		return
	}
	logx.Printf("error: %v\n", d.err)
	if d.on {
		u.lastErr = "enable adapter: " + d.err.Error()
		saved := u.enabling[d.name].saved
		saved.Name = d.name
		u.off[d.name], u.offSince[d.name] = saved, time.Now()
		delete(u.enabling, d.name)
		u.sched.SetDisabled(d.name, true)
	} else {
		u.lastErr = "disable adapter: " + d.err.Error()
		delete(u.off, d.name)
		delete(u.offSince, d.name)
		u.sched.SetDisabled(d.name, false)
	}
	u.saveOff()
}

func (u *trayUI) saveOff() {
	if err := state.SaveDisabled(u.stateDir, u.off); err != nil {
		u.lastErr = "disabled adapters: " + err.Error()
		logx.Printf("error: %v\n", err)
	}
}

// rename is a name typed into an adapter's Rename box.
type rename struct {
	adapter string // the one the row showed when the name was typed in
	name    string
}

// autoName is an adapter's name before any rename, or "" when it has no row.
func (u *trayUI) autoName(adapter string) string {
	for i := range u.rowNames {
		if adapter != "" && u.rowName(i) == adapter {
			return u.rowAutos[i]
		}
	}
	return ""
}

// adapterLook is what an adapter row's icon shows, kept so it is only sent to the menu on a change.
type adapterLook struct {
	name string
	logo image.Image
	none bool
}

// shownName is the adapter's name as the menu and tooltip show it: the user's name for it, if any,
// or else auto, its provider's name or the OS's.
func (u *trayUI) shownName(adapter, auto string) string {
	if n := u.names[adapter]; n != "" {
		return n
	}
	return auto
}

// autoNames names each adapter after its internet provider, once known, and after itself until then.
// Two connections from one provider are told apart by number: "Airtel Broadband", "Airtel Broadband 2".
func autoNames(live []engine.SlotStats, looks []providerLook) []string {
	out := make([]string, len(live))
	seen := map[string]int{}
	for i, s := range live {
		out[i] = s.Name
		if i < len(looks) && looks[i].isp != "" {
			out[i] = looks[i].isp
			if seen[out[i]]++; seen[out[i]] > 1 {
				out[i] += " " + strconv.Itoa(seen[out[i]])
			}
		}
	}
	return out
}

// rename names an adapter in the menu. An empty name, or the name it has anyway, clears the rename;
// the OS's own name is a rename like any other while the provider's name is what it would show.
func (u *trayUI) rename(adapter, auto, name string) {
	if adapter == "" {
		return
	}
	if name = strings.TrimSpace(name); name == "" || name == auto {
		delete(u.names, adapter)
	} else {
		u.names[adapter] = name
	}
	u.lastErr = ""
	if err := state.SaveNames(u.stateDir, u.names); err != nil {
		u.lastErr = "adapter name: " + err.Error()
		logx.Printf("error: %v\n", err)
	}
}

// checkChoices are the Internet Check submenu (#128, #130), in menu order. Their text lives in i18n.
var checkChoices = []string{
	engine.CheckDefault,
	engine.CheckMicrosoftApple,
	engine.CheckAliDNS,
	engine.CheckNetworkDNS,
	engine.CheckCustomDNS,
}

// setCheck switches the internet check, from the menu (no servers: the saved ones) or a terminal.
func (u *trayUI) setCheck(req state.CheckRequest) {
	s, _ := state.LoadSettings(u.stateDir) // a broken file is replaced
	s.ApplyCheck(req)
	c, err := s.Check()
	if err != nil { // Custom DNS ticked before any server was given
		u.lastErr = i18n.S().CheckCustomNoServers
	} else if err = state.SaveSettings(u.stateDir, s); err != nil {
		u.lastErr = i18n.S().CheckSaveErrorPrefix + err.Error()
		logx.Printf("error: %s\n", u.lastErr)
	} else {
		u.lastErr = ""
		u.sched.SetInternetCheck(c)
	}
	s, _ = state.LoadSettings(u.stateDir)
	u.showCheck(s)
}

// showCheck ticks the check in use and names the custom servers.
func (u *trayUI) showCheck(s state.Settings) {
	mode := u.sched.InternetCheck().Mode
	for i, m := range checkChoices {
		if m == mode {
			u.checkChoice[i].Check()
		} else {
			u.checkChoice[i].Uncheck()
		}
		if m == engine.CheckCustomDNS && len(s.CustomDNS) > 0 {
			u.checkChoice[i].SetTitle(fmt.Sprintf(i18n.S().CustomDNSFormat, strings.Join(s.CustomDNS, ", ")))
		}
	}
}

// saveSetting changes one saved tray choice and leaves the others as they are.
func (u *trayUI) saveSetting(set func(*state.Settings)) error {
	s, _ := state.LoadSettings(u.stateDir) // a broken file is replaced
	set(&s)
	return state.SaveSettings(u.stateDir, s)
}

// limitPresets are the caps offered in each adapter's submenu, in Mbit/s.
var limitPresets = []float64{50, 100, 200, 300, 500, 1000}

type limitClick struct {
	name       string // the adapter the row showed when the item was clicked
	mbitPerSec float64
}

// setRowName records the adapter row i shows.
func (u *trayUI) setRowName(i int, name string) {
	u.rowMu.Lock()
	u.rowNames[i] = name
	u.rowMu.Unlock()
}

// rowName is the adapter row i shows right now.
func (u *trayUI) rowName(i int) string {
	u.rowMu.Lock()
	defer u.rowMu.Unlock()
	return u.rowNames[i]
}

// limitClickFor is what a click on row i's submenu carries: the adapter the row shows at that moment,
// not a row number. Rows are filled from the adapters that are present, in order, and rewritten on
// every refresh, so an adapter unplugged while the menu is open puts another one in the same row and
// a row number would cap that one instead.
func (u *trayUI) limitClickFor(i int, mbitPerSec float64) limitClick {
	return limitClick{name: u.rowName(i), mbitPerSec: mbitPerSec}
}

func limitLabel(mbitPerSec float64) string {
	if mbitPerSec == math.Trunc(mbitPerSec) {
		return fmt.Sprintf("%.0f", mbitPerSec)
	}
	return fmt.Sprintf("%.1f", mbitPerSec)
}

// limitText is a cap as the menu and status line show it, e.g. "12.5 Mbit/s".
func limitText(mbitPerSec float64) string {
	return limitLabel(mbitPerSec) + " " + i18n.S().MbitPerSec
}

func limitTip(mbitPerSec float64) string {
	if mbitPerSec <= 0 {
		return i18n.S().NoCapTip
	}
	return fmt.Sprintf(i18n.S().CapTip, limitText(mbitPerSec))
}

// showLimit ticks the cap the adapter shown in row is using.
func (u *trayUI) showLimit(row int, mbitPerSec float64) {
	tick := func(it *menuItem, want bool) {
		if it != nil && it.Checked() != want {
			if want {
				it.Check()
			} else {
				it.Uncheck()
			}
		}
	}
	tick(u.limitUnlim[row], mbitPerSec <= 0)
	for i, it := range u.limitPreset[row] {
		tick(it, math.Abs(limitPresets[i]-mbitPerSec) < 0.01)
	}
}

// applyLimit caps the adapter with this name; 0 removes the cap. It runs on the menu goroutine,
// so the checkmarks can be updated right away instead of on the next refresh.
func (u *trayUI) applyLimit(name string, mbitPerSec float64) {
	if name == "" {
		return
	}
	u.sched.SetLimit(name, mbitPerSec)
	if err := state.SaveLimits(u.stateDir, u.sched.Limits()); err != nil {
		u.lastErr = "speed limit: " + err.Error()
		logx.Printf("error: %v\n", err)
	}
	for i := range u.rowNames {
		if u.rowName(i) == name {
			u.showLimit(i, mbitPerSec)
		}
	}
}

// refreshSpeed keeps the speed beside the icon current, if Show Speed is ticked.
func (u *trayUI) refreshSpeed(on bool, live []engine.SlotStats) {
	down, up := "", ""
	if u.speedItem != nil && u.showSpeed {
		if d, p, ok := speedNow(on, live, defaultAddr); ok {
			down, up = mbps(d), mbps(p)
		}
	}
	if key := fmt.Sprint(on, down, " ", up); key != u.lastSpeed {
		setTraySpeed(down, up, on)
		u.lastSpeed = key
	}
}

// speedNow is the traffic to show: every adapter together while merging, else the default adapter's.
func speedNow(on bool, live []engine.SlotStats, defaultAddr func() string) (down, up float64, ok bool) {
	if on {
		for _, s := range live {
			down, up = down+s.LinkIn, up+s.LinkOut
		}
		return down, up, true
	}
	if addr := defaultAddr(); addr != "" {
		for _, s := range live {
			if s.IP == addr || s.IP6 == addr {
				return s.LinkIn, s.LinkOut, true
			}
		}
	}
	return 0, 0, false
}

// defaultAddr is the local address the system would use for the internet, so the default adapter's.
// Connecting a UDP socket only picks the route: nothing is sent.
func defaultAddr() string {
	for _, target := range []string{"1.1.1.1:53", "[2606:4700:4700::1111]:53"} {
		if c, err := net.Dial("udp", target); err == nil {
			addr := c.LocalAddr().(*net.UDPAddr).IP.String()
			c.Close()
			return addr
		}
	}
	return ""
}

// speedClicks is nil, which never fires in a select, where there is no Show Speed box.
func (u *trayUI) speedClicks() <-chan struct{} {
	if u.speedItem == nil {
		return nil
	}
	return u.speedItem.ClickedCh
}
