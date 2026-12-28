package tray

import (
	"fmt"
	"image/color"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"

	"net-merge/internal/winmenu"
)

// The speed as text on the taskbar, left of the notification area, upload over download as TrafficMonitor has it.
// Windows 11 has no toolbars in the taskbar any more, so this is a small see-through window over it. The
// taskbar owns the window, which keeps it just above the taskbar and lets it go under a full-screen app
// together with the taskbar. Clicks pass through it.
//
// ponytail: it lies over the taskbar without reserving space, so on a full taskbar it covers the last
// buttons. Reserving space needs code inside Explorer.

var (
	gdi32bar = windows.NewLazySystemDLL("gdi32.dll")

	pSetThreadDpiContext = user32.NewProc("SetThreadDpiAwarenessContext")
	pFindWindowEx        = user32.NewProc("FindWindowExW")
	pGetWindowRect       = user32.NewProc("GetWindowRect")
	pMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	pUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	pShowWindow          = user32.NewProc("ShowWindow")
	pDestroyWindow       = user32.NewProc("DestroyWindow")
	pIsWindow            = user32.NewProc("IsWindow")
	pEnumChildWindows    = user32.NewProc("EnumChildWindows")
	pIsWindowVisible     = user32.NewProc("IsWindowVisible")
	pSetTimer            = user32.NewProc("SetTimer")
	pKillTimer           = user32.NewProc("KillTimer")
	pCreateCompatDC      = gdi32bar.NewProc("CreateCompatibleDC")
	pCreateDIB           = gdi32bar.NewProc("CreateDIBSection")
	pSelectObj           = gdi32bar.NewProc("SelectObject")
	pDeleteObj           = gdi32bar.NewProc("DeleteObject")
	pDelDC               = gdi32bar.NewProc("DeleteDC")
)

const (
	wmTimer       = 0x0113
	timerSpeedBar = 1
	speedBarEvery = 250 // ms: how soon it follows a taskbar that moves or hides

	wsExTransparent = 0x00000020 // clicks pass through
	wsExLayered     = 0x00080000
	wsExNoActivate  = 0x08000000

	speedBarFontDip = 12 // as the taskbar's clock
	speedBarGapDip  = 8  // from the notification area
)

type speedBar struct {
	hwnd    uintptr
	visible bool
	shown   string // what is drawn, and where
}

func windowBox(h uintptr) box {
	var r struct{ left, top, right, bottom int32 }
	pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	return box{int(r.left), int(r.top), int(r.right), int(r.bottom)}
}

func monitorBox(h uintptr) box {
	var mi struct {
		size          uint32
		monitor, work struct{ left, top, right, bottom int32 }
		flags         uint32
	}
	mi.size = uint32(unsafe.Sizeof(mi))
	mon, _, _ := pMonitorFromWindow.Call(h, 1) // MONITOR_DEFAULTTOPRIMARY
	pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	return box{int(mi.monitor.left), int(mi.monitor.top), int(mi.monitor.right), int(mi.monitor.bottom)}
}

// otherPrograms is where programs other than Explorer have put windows of their own into the taskbar.
func otherPrograms(taskbar uintptr) []box {
	var explorer uint32
	windows.GetWindowThreadProcessId(windows.HWND(taskbar), &explorer)
	foreignChildren = nil
	pEnumChildWindows.Call(taskbar, eachChild, uintptr(explorer))
	return foreignChildren
}

// Windows never frees a callback, so there is one. Only the speed's own thread uses these.
var (
	foreignChildren []box
	eachChild       = windows.NewCallback(func(h, explorer uintptr) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
		if visible, _, _ := pIsWindowVisible.Call(h); visible != 0 && pid != uint32(explorer) {
			foreignChildren = append(foreignChildren, windowBox(h))
		}
		return 1 // go on
	})
)

// speedBarUpdate is replaced by the icon's live test, which needs the icon.
var speedBarUpdate = (*speedBar).update

// update shows w on the taskbar and reports whether it could. If not, the caller shows the icon instead.
func (b *speedBar) update(w speedState) bool {
	trayClass, _ := windows.UTF16PtrFromString("Shell_TrayWnd")
	notifyClass, _ := windows.UTF16PtrFromString("TrayNotifyWnd")
	taskbar, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(trayClass)), 0)
	if taskbar == 0 {
		b.remove()
		return false
	}
	notify, _, _ := pFindWindowEx.Call(taskbar, 0, uintptr(unsafe.Pointer(notifyClass)), 0)
	if notify == 0 {
		b.remove()
		return false
	}
	dpi := 96
	if pGetDpiForWindow.Find() == nil {
		if d, _, _ := pGetDpiForWindow.Call(taskbar); d != 0 {
			dpi = int(d)
		}
	}
	text := newBarText(w.down, w.up, dpi)
	defer text.free()
	if text.width == 0 { // no DirectWrite: the icon
		b.remove()
		return false
	}
	at, fits, shown := speedBarBox(windowBox(taskbar), windowBox(notify), monitorBox(taskbar), otherPrograms(taskbar), text.width, speedBarGapDip*dpi/96)
	if !fits {
		b.remove()
		return false
	}
	if alive, _, _ := pIsWindow.Call(b.hwnd); alive == 0 { // the first time, or Explorer restarted
		*b = speedBar{}
		class, _ := windows.UTF16PtrFromString("Static")
		b.hwnd, _, _ = pCreateWindowEx.Call(wsExLayered|wsExTransparent|wsExNoActivate|wsExToolWindow,
			uintptr(unsafe.Pointer(class)), 0, wsPopup, 0, 0, 0, 0, taskbar, 0, 0, 0)
		if b.hwnd == 0 {
			return false
		}
	}
	dark := taskbarIsDark()
	if key := fmt.Sprint(w, dark, dpi, at); key != b.shown {
		if !text.show(b.hwnd, at, speedInk(true, dark)) {
			b.remove()
			return false
		}
		b.shown = key
	}
	if shown != b.visible {
		cmd := uintptr(0) // SW_HIDE
		if shown {
			cmd = 4 // SW_SHOWNOACTIVATE
		}
		pShowWindow.Call(b.hwnd, cmd)
		b.visible = shown
	}
	return true
}

func (b *speedBar) remove() {
	if b.hwnd != 0 {
		pDestroyWindow.Call(b.hwnd)
	}
	*b = speedBar{}
}

// barText is the two speeds measured in the taskbar's font, one line each. A line keeps the room of three
// digits, so the text does not jump about as the numbers change. Upstream writes it with GDI; here it is
// DirectWrite, as smooth as the rest of the menu and the clock beside it.
type barText struct {
	dc            uintptr
	px            float64
	lines         [2]string
	width, height int // height is one line's
}

// barWidths remembers how wide a line is by its shape (all digits are as wide as each other), as the text is
// measured four times a second. Only the speed's own thread uses it.
var barWidths = map[string]int{}

func newBarText(down, up string, dpi int) *barText {
	t := &barText{px: speedBarFontDip * float64(dpi) / 96}
	t.dc, _, _ = pCreateCompatDC.Call(0)
	t.height = int(math.Ceil(t.px * 4 / 3)) // the font's own line
	t.lines = [2]string{"↑: " + up + " Mb/s", "↓: " + down + " Mb/s"}
	for _, l := range []string{"↑: 888 Mb/s", t.lines[0], t.lines[1]} {
		t.width = max(t.width, t.measure(l))
	}
	return t
}

// measure is the width of s to its last inked pixel, or 0 without DirectWrite.
func (t *barText) measure(s string) int {
	shape := []byte(s)
	for i, c := range shape {
		if c >= '0' && c <= '9' {
			shape[i] = '8'
		}
	}
	key := fmt.Sprintf("%s@%g", shape, t.px)
	if w, ok := barWidths[key]; ok {
		return w
	}
	w, h := int(t.px)*len(s), t.height*2
	right := 0
	for i, c := range winmenu.BarText(string(shape), t.px, w, h, 0, 0) {
		if c > 0 {
			right = max(right, i%w+1)
		}
	}
	barWidths[key] = right
	return right
}

// draw returns a bitmap of the text in ink on nothing, w x h, selected into t.dc, and what to put back.
func (t *barText) draw(w, h int, ink color.NRGBA) (pix []byte, bmp, old uintptr) {
	bi := struct {
		size          uint32
		width, height int32
		planes, bits  uint16
		comp, sizeImg uint32
		xp, yp        int32
		used, imp     uint32
	}{size: 40, width: int32(w), height: -int32(h), planes: 1, bits: 32}
	var cover [2][]byte
	pitch := min(t.height, h/2) // closer together on a low taskbar
	for i, l := range t.lines {
		if cover[i] = winmenu.BarText(l, t.px, w, h, 0, float64(h/2+(i-1)*pitch)); cover[i] == nil {
			return nil, 0, 0
		}
	}
	var bits unsafe.Pointer
	bmp, _, _ = pCreateDIB.Call(t.dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		return nil, 0, 0
	}
	old, _, _ = pSelectObj.Call(t.dc, bmp)
	pix = unsafe.Slice((*byte)(bits), w*h*4)
	for i := range cover[0] {
		a := float64(max(cover[0][i], cover[1][i])) / 255
		for c, v := range [4]uint8{ink.B, ink.G, ink.R, 255} { // premultiplied
			pix[i*4+c] = uint8(math.Round(float64(v) * a))
		}
	}
	return pix, bmp, old
}

// show draws the text into the window and puts the window at that place.
func (t *barText) show(hwnd uintptr, at box, ink color.NRGBA) bool {
	pix, bmp, old := t.draw(at.w(), at.h(), ink)
	if pix == nil {
		return false
	}
	defer func() {
		pSelectObj.Call(t.dc, old)
		pDeleteObj.Call(bmp)
	}()
	pos, size, src := [2]int32{int32(at.left), int32(at.top)}, [2]int32{int32(at.w()), int32(at.h())}, [2]int32{}
	blend := [4]byte{0, 0, 255, 1} // AC_SRC_OVER, whole opacity, AC_SRC_ALPHA
	const ulwAlpha = 2
	r, _, _ := pUpdateLayeredWindow.Call(hwnd, 0, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&size)),
		t.dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
	return r != 0
}

func (t *barText) free() { pDelDC.Call(t.dc) }
