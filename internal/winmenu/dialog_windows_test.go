package winmenu

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func previewDialog(dpi int, dark, ipAuto bool) *dialog {
	g := newDialog(IPDialog{Title: "IP settings", Subtitle: "Airtel Broadband  ·  Ethernet", IPAuto: ipAuto, DNSAuto: true,
		IP: "192.168.1.206", Mask: "255.255.255.0", Gateway: "192.168.1.1",
		DNSAutoNote: "Uses this adapter's DNS menu: Cloudflare  ·  Encrypted."}, dark)
	g.accent = paletteFor(dark).accent // the preview doesn't depend on this PC's accent colour
	g.dpi = dpi
	g.layout()
	return g
}

// The window draws every part inside itself at each scale, and part-way through its animations.
// Set WINMENU_PREVIEW_DIR to see it.
func TestDialogRender(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pSetThreadDpiContext.Call(dpiPMv2)
	dir := os.Getenv("WINMENU_PREVIEW_DIR")
	for _, dpi := range []int{96, 144} {
		for _, dark := range []bool{true, false} {
			for _, state := range []string{"auto", "manual", "sliding"} {
				g := previewDialog(dpi, dark, state == "auto")
				switch state {
				case "manual": // typing in the IP box, the pointer pressing Cancel
					g.focus, g.caretOn, g.focused[0] = 0, true, 1
					g.hot, g.pressed, g.hover["cancel"], g.press["cancel"] = "cancel", "cancel", 1, 1
				case "sliding": // the IP switch's highlight half-way across, Save hovered
					g.pill[0], g.hover["save"], g.hover["f1"] = 0.5, 1, 1
				}
				g.frame = newDIB(g.w, g.h)
				g.render()
				for id, r := range g.ctl {
					if r.right > g.w || r.bottom > g.h || inkIn(g.frame.canvas, r) == 0 {
						t.Errorf("dpi %d: %s at %+v not drawn inside %dx%d", dpi, id, r, g.w, g.h)
					}
				}
				for _, f := range g.fields {
					if inkIn(g.frame.canvas, f.box) == 0 {
						t.Errorf("dpi %d: the %s box was not drawn", dpi, f.label)
					}
				}
				if dir != "" {
					savePreview(t, g.frame.canvas, filepath.Join(dir, fmt.Sprintf("dialog-%d-dark%v-%s.png", dpi, dark, state)), dark)
				}
				g.frame.free()
			}
		}
	}
}

func TestMixAndSmooth(t *testing.T) {
	a, b := color{0, 0, 0, 0}, color{200, 100, 50, 1}
	if m := mix(a, b, 0.5); m != (color{100, 50, 25, 0.5}) {
		t.Errorf("mix: %+v", m)
	}
	if mix(a, b, 0) != a || mix(a, b, 1) != b || mix(a, b, 2) != b {
		t.Error("mix must stop at its ends")
	}
	if smooth(0) != 0 || smooth(1) != 1 || smooth(0.5) != 0.5 {
		t.Error("smooth must run from 0 to 1 through the middle")
	}
}
