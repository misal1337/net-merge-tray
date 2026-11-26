package winmenu

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func detailRows(open float64, expanded bool) []row {
	rows := previewRows()
	ad := &rows[3] // "Wi-Fi:  ↓79 ↑7.0 Mbps ..."
	ad.head = "Wi-Fi"
	ad.details = []string{"IPv4\t122.171.18.45", "IPv6\t2401:4900:1c2a:5f3e:a1b2:c3d4:e5f6:7890"}
	ad.open, ad.expanded = open, expanded
	jio := &rows[2] // "Ethernet 3:  ↓16 ..." with one line only
	jio.head = "Ethernet 3"
	jio.details = []string{"IPv4\t49.36.112.9"}
	return rows
}

// A row opens by exactly its lines' height, the lines are drawn in the space it opens, and while it is
// part open nothing of them spills onto the rows below. Set WINMENU_PREVIEW_DIR to see the frames.
func TestDetailsOpenBelowTheRow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pSetThreadDpiContext.Call(dpiPMv2)
	dir := os.Getenv("WINMENU_PREVIEW_DIR")
	for _, dpi := range []int{96, 144} {
		for _, dark := range []bool{true, false} {
			_, closedH := layoutRows(detailRows(0, false), dpi, 0, 0, textWidthAt(dpi))
			for _, open := range []float64{0, 0.25, 0.5, 0.75, 1} {
				rows := detailRows(open, open > 0)
				w, h := layoutRows(rows, dpi, 0, 0, textWidthAt(dpi))
				ad := rows[3]
				if want := closedH + int(float64(detailsHeight(ad, dpi))*open+0.5); h != want {
					t.Errorf("dpi %d open %.2f: height %d, want %d", dpi, open, h, want)
				}
				if ad.btn.left <= px(dipPadX+dipTextX, dpi) || ad.btn.bottom > ad.y+ad.h {
					t.Errorf("dpi %d: button %+v should sit after the name, inside the row", dpi, ad.btn)
				}
				frame := newDIB(w, h)
				render(frame, rows, dpi, dark, nil)
				x0 := px(dipPadX, dpi) + px(dipTextX, dpi)
				area := rect{x0, ad.y + ad.h, w, ad.y + ad.h + ad.extra}
				if open == 1 && inkIn(frame.canvas, area) == 0 {
					t.Errorf("dpi %d: the open lines were not drawn", dpi)
				}
				if inkIn(frame.canvas, rect{ad.btn.left, ad.btn.top, ad.btn.right, ad.btn.bottom}) == 0 {
					t.Errorf("dpi %d: the button's chevron was not drawn", dpi)
				}
				// Below the space opened is a separator band: above its line it must stay empty, so no
				// line has spilled out of the space opened.
				next := rows[4]
				if inkIn(frame.canvas, rect{x0, next.y, w, next.y + (next.h-hairline(dpi))/2}) != 0 {
					t.Errorf("dpi %d open %.2f: the lines spill out of the space opened", dpi, open)
				}
				if dir != "" {
					savePreview(t, frame.canvas, filepath.Join(dir, fmt.Sprintf("details-%d-dark-%v-%03.0f.png", dpi, dark, open*100)), dark)
				}
				frame.free()
			}
		}
	}
}

func TestEaseOutStartsFastAndSettles(t *testing.T) {
	if easeOut(0) != 0 || easeOut(1) != 1 {
		t.Fatal("must start at 0 and end at 1")
	}
	if easeOut(0.25) < 0.5 { // most of the way in the first quarter, then a gentle finish
		t.Fatalf("easeOut(0.25) = %.2f", easeOut(0.25))
	}
}
