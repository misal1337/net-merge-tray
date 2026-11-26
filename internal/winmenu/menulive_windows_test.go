//go:build menulive

package winmenu

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

var pSetCursorPos = user32.NewProc("SetCursorPos")

func grab(r rect) *dib {
	shot := newDIB(r.right-r.left, r.bottom-r.top)
	screen, _, _ := pGetDC.Call(0)
	pBitBlt.Call(shot.dc, 0, 0, uintptr(shot.w), uintptr(shot.h), screen, uintptr(r.left), uintptr(r.top), 0x00CC0020)
	pReleaseDC.Call(0, screen)
	pGdiFlush.Call()
	return shot
}

// diff is the mean difference between two captures of the same place, inside r (in their pixels).
func diff(a, b *dib, r rect) float64 {
	s, n := 0.0, 0.0
	for y := max(r.top, 0); y < min(r.bottom, a.h); y++ {
		for x := max(r.left, 0); x < min(r.right, a.w); x++ {
			i := (y*a.w + x) * 4
			for c := 0; c < 3; c++ {
				s += math.Abs(float64(a.pix[i+c]) - float64(b.pix[i+c]))
			}
			n += 3
		}
	}
	return s / n
}

func moveTo(x, y int) { pSetCursorPos.Call(uintptr(x), uintptr(y)) }

// series samples a place on screen every ~12 ms for d, as each sample's difference from before.
func series(area, inside rect, before *dib, d time.Duration) []float64 {
	var out []float64
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(12 * time.Millisecond) {
		s := grab(area)
		out = append(out, math.Round(diff(before, s, inside)*10)/10)
		s.free()
	}
	return out
}

// intermediate counts the samples strictly between the first and the settled value (10%..90%).
func intermediate(v []float64) int {
	lo, hi := v[0], v[len(v)-1]
	n := 0
	for _, x := range v {
		if f := (x - lo) / (hi - lo); f > 0.1 && f < 0.9 {
			n++
		}
	}
	return n
}

// physical makes this thread see real pixels, as the menu's thread does.
func physical() {
	runtime.LockOSThread()
	pSetThreadDpiContext.Call(dpiPMv2)
}

func TestMenuLive(t *testing.T) {
	physical()
	dir := os.Getenv("WINMENU_PREVIEW_DIR")
	var saved point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&saved)))
	defer moveTo(int(saved.x), int(saved.y))

	Start()
	AddMenuItem("3 Connections Merged  ·  Total ↓95 ↑7.2 Mbps", "")
	AddSeparator()
	a1 := AddMenuItem("Airtel:  ↓16 ↑0.2 Mbps  (12 flows)", "")
	a2 := AddMenuItem("Jio:  ↓79 ↑7.0 Mbps  (31 flows)", "")
	for _, a := range []*Item{a1, a2} {
		for _, s := range []string{"50 Mbit/s", "100 Mbit/s", "Unlimited"} {
			a.AddSubMenuItemCheckbox(s, "", false)
		}
		a.AddSubSeparator()
		a.AddSubMenuItem("Disable adapter", "")
	}
	a1.SetDetails("Airtel", []string{"IPv4\t122.171.18.45"})
	a2.SetDetails("Jio", []string{"IPv4\t49.36.112.9"})
	AddSeparator()
	AddMenuItem("Quit", "")

	// The work area of the primary monitor, and the pointer near its bottom-right corner.
	mon, _, _ := pMonitorFromPoint.Call(0, 1)
	mi := monitorInfo{}
	mi.size = uint32(unsafe.Sizeof(mi))
	pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	work := rect{int(mi.work.left), int(mi.work.top), int(mi.work.right), int(mi.work.bottom)}
	moveTo(work.right-60, work.bottom-30)
	time.Sleep(100 * time.Millisecond)
	area := rect{work.right - 900, work.bottom - 600, work.right, work.bottom}
	before := grab(area)

	Popup()
	fadeIn := series(area, rect{0, 0, area.right - area.left, area.bottom - area.top}, before, 700*time.Millisecond)
	t.Logf("fade-in samples: %v", fadeIn)
	if intermediate(fadeIn) < 2 {
		t.Errorf("the menu didn't fade in: %v", fadeIn)
	}
	if len(levels) != 1 {
		t.Fatalf("menu not open")
	}
	l := levels[0]
	var key uint32
	var alpha byte
	var flags uint32
	r, _, e := user32.NewProc("GetLayeredWindowAttributes").Call(l.hwnd, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&alpha)), uintptr(unsafe.Pointer(&flags)))
	var cloaked int32
	pDwmGetAttr := dwmapi.NewProc("DwmGetWindowAttribute")
	pDwmGetAttr.Call(l.hwnd, 14, uintptr(unsafe.Pointer(&cloaked)), 4) // DWMWA_CLOAKED
	vis, _, _ := user32.NewProc("IsWindowVisible").Call(l.hwnd)
	t.Logf("layered alpha %d flags %d (ok %d %v), openAt %v, cloaked %d, visible %d", alpha, flags, r, e, l.openAt, cloaked, vis)
	t.Logf("menu at %d,%d %dx%d; work area right %d bottom %d", l.x, l.y, l.w, l.h, work.right, work.bottom)
	if l.x+l.w != work.right || l.y+l.h != work.bottom {
		t.Errorf("menu not flush with the taskbar and the screen's edge")
	}
	if dir != "" {
		s := grab(area)
		savePreview(t, s.canvas, filepath.Join(dir, "live-menu.png"), menuDark)
		s.free()
	}

	rowY := func(it *Item) (row, int) {
		r := l.rows[rowOf(l, it)]
		return r, l.y + r.y + r.h/2
	}
	onText := func(it *Item) {
		r, y := rowY(it)
		moveTo(l.x+r.btn.right+60, y)
	}
	onButton := func(it *Item) {
		r, _ := rowY(it)
		moveTo(l.x+(r.btn.left+r.btn.right)/2, l.y+(r.btn.top+r.btn.bottom)/2)
	}
	wait := func() { time.Sleep(380 * time.Millisecond) }
	open := func() *Item {
		if len(levels) < 2 {
			return nil
		}
		return levels[0].subFor
	}
	name := func(it *Item) string {
		switch it {
		case a1:
			return "Airtel"
		case a2:
			return "Jio"
		}
		return "none"
	}
	step := func(what string, want *Item) {
		t.Helper()
		if got := open(); got != want {
			var pt point
			pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
			under, _, _ := pWindowFromPoint.Call(uintptr(uint32(pt.x)) | uintptr(uint32(pt.y))<<32)
			t.Errorf("%s: submenu open for %s, want %s (levels %d, hot %d, armed %v, cursor %v, menu cursor %v, under %x menu %x)",
				what, name(got), name(want), len(levels), levels[0].hot, levels[0].subArmed, pt, levels[0].cursor, under, levels[0].hwnd)
		} else {
			t.Logf("%s: submenu for %s, as it should", what, name(got))
		}
	}

	onText(a1)
	wait()
	step("pointer on Airtel's name", a1)
	onButton(a1)
	wait()
	step("pointer on Airtel's details button", nil)
	onText(a1)
	wait()
	step("pointer back on Airtel's name (the bug)", a1)

	// Diagonally from Airtel's row into its submenu, across Jio's row.
	if len(levels) < 2 {
		t.Fatal("no submenu to move into")
	}
	sub := levels[1]
	_, jy := rowY(a2)
	moveTo(sub.x-30, jy)
	time.Sleep(40 * time.Millisecond)
	moveTo(sub.x+sub.w/2, sub.y+sub.h/2)
	wait()
	step("across Jio's row into Airtel's submenu", a1)
	if hot := levels[0].hot; hot != rowOf(levels[0], a1) {
		t.Errorf("Airtel's row should stay lit, hot is %d", hot)
	}

	onText(a2)
	wait()
	step("pointer resting on Jio's name", a2)

	// The switch from Airtel's submenu to Jio's crossfades; then the whole menu fades out.
	before.free()
	before = grab(area)
	Popup() // a second click on the icon closes it
	fadeOut := series(area, rect{0, 0, area.right - area.left, area.bottom - area.top}, before, 250*time.Millisecond)
	t.Logf("fade-out samples: %v", fadeOut)
	if intermediate(fadeOut) < 1 {
		t.Errorf("the menu didn't fade out: %v", fadeOut)
	}
	before.free()
	if len(closing) != 0 {
		t.Errorf("%d windows still fading after 250 ms", len(closing))
	}
}

func TestDialogLive(t *testing.T) {
	physical()
	dir := os.Getenv("WINMENU_PREVIEW_DIR")
	var saved point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&saved)))
	defer moveTo(int(saved.x), int(saved.y))
	Start()
	moveTo(int(saved.x), int(saved.y))

	mon, _, _ := pMonitorFromPoint.Call(uintptr(uint32(saved.x))|uintptr(uint32(saved.y))<<32, 2)
	mi := monitorInfo{}
	mi.size = uint32(unsafe.Sizeof(mi))
	pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	work := rect{int(mi.work.left), int(mi.work.top), int(mi.work.right), int(mi.work.bottom)}
	cx, cy := (work.left+work.right)/2, (work.top+work.bottom)/2
	area := rect{cx - 400, cy - 450, cx + 400, cy + 450}
	moveTo(work.left+5, work.top+5) // away from the window, so nothing is hovered
	time.Sleep(80 * time.Millisecond)
	before := grab(area)

	ShowIPDialog(IPDialog{Title: "IP settings", Subtitle: "Test  ·  Ethernet", IPAuto: true, DNSAuto: true,
		IP: "192.168.1.206", Mask: "255.255.255.0", Gateway: "192.168.1.1", DNSAutoNote: "Uses this adapter's DNS menu: Cloudflare."})
	fadeIn := series(area, rect{0, 0, area.right - area.left, area.bottom - area.top}, before, 350*time.Millisecond)
	t.Logf("window fade-in samples: %v", fadeIn)
	if intermediate(fadeIn) < 2 {
		t.Errorf("the window didn't fade in: %v", fadeIn)
	}
	g := dlg
	if g == nil {
		t.Fatal("no window")
	}
	var wr rect32
	pGetWindowRect.Call(g.hwnd, uintptr(unsafe.Pointer(&wr)))
	win := rect{int(wr.left), int(wr.top), int(wr.right), int(wr.bottom)}
	if dir != "" {
		s := grab(win)
		savePreview(t, s.canvas, filepath.Join(dir, "live-dialog.png"), g.dark)
		s.free()
	}

	// Hovering Cancel fades its highlight in.
	cancel := g.ctl["cancel"]
	still := grab(win)
	moveTo(win.left+(cancel.left+cancel.right)/2, win.top+(cancel.top+cancel.bottom)/2)
	hover := series(win, cancel, still, 200*time.Millisecond)
	t.Logf("Cancel hover samples: %v", hover)
	if intermediate(hover) < 1 {
		t.Errorf("Cancel's hover didn't fade: %v", hover)
	}
	still.free()

	// Clicking Manual slides the switch's highlight across.
	man := g.ctl["ipManual"]
	still = grab(win)
	lp := uintptr((man.left+man.right)/2) | uintptr((man.top+man.bottom)/2)<<16
	pPostMessage.Call(g.hwnd, wmLButtonDown, 1, lp)
	pPostMessage.Call(g.hwnd, wmLButtonUp, 0, lp)
	track := rect{g.ctl["ipAuto"].left, man.top, man.right, man.bottom}
	slide := series(win, track, still, 300*time.Millisecond)
	t.Logf("switch slide samples: %v", slide)
	if intermediate(slide) < 2 {
		t.Errorf("the switch didn't slide: %v", slide)
	}
	still.free()
	if dir != "" {
		s := grab(win)
		savePreview(t, s.canvas, filepath.Join(dir, "live-dialog-manual.png"), g.dark)
		s.free()
	}

	// Closing fades the window out.
	moveTo(work.left+5, work.top+5)
	time.Sleep(150 * time.Millisecond)
	before.free()
	before = grab(win)
	pPostMessage.Call(g.hwnd, wmClose, 0, 0)
	fadeOut := series(win, rect{0, 0, win.right - win.left, win.bottom - win.top}, before, 250*time.Millisecond)
	t.Logf("window fade-out samples: %v", fadeOut)
	if intermediate(fadeOut) < 1 {
		t.Errorf("the window didn't fade out: %v", fadeOut)
	}
	before.free()
	fmt.Print()
}
