package tray

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// The download number is drawn by DirectWrite at every size Windows asks for, fits the square, and is
// in the ink asked for.
func TestNativeSpeedIconFits(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32} {
		for _, s := range []string{"7.0", "79", "126", "999", "0.3", "-", "1234", "9949", "12000"} {
			img := speedIconWindows(s, "1.0", true, true, size)
			if img.Bounds().Dx() != size || img.Bounds().Dy() != size {
				t.Fatalf("%q at %d: picture is %v", s, size, img.Bounds())
			}
			ink := 0
			for i := 3; i < len(img.Pix); i += 4 {
				if img.Pix[i] > 128 {
					ink++
				}
			}
			if ink == 0 {
				t.Errorf("%q at %d: nothing drawn", s, size)
			}
		}
	}
}

// From 1000 Mbit/s the icon switches to Gbit/s instead of stopping at 999.
func TestSpeedTextGoesToGigabits(t *testing.T) {
	for in, want := range map[string]string{
		"0.3": "0.3", "7.0": "7.0", "79": "79", "999": "999", "1000": "1.0G", "1234": "1.2G",
		"1950": "2.0G", "9949": "9.9G", "9950": "10G", "12000": "12G", "": "-",
	} {
		if got := speedText(in); got != want {
			t.Errorf("speedText(%q) = %q, want %q", in, got, want)
		}
	}
}

// Each picture makes and frees its own drawing surfaces: a day of updates must not cost GDI handles.
func TestNativeSpeedIconDoesNotLeakGDI(t *testing.T) {
	for i := 0; i < 50; i++ {
		speedIconWindows(Mbps(float64(i)*125000), "1", true, true, 16)
	}
	gdi0, _ := guiHandles()
	for i := 0; i < 1000; i++ {
		speedIconWindows(Mbps(float64(i%1500)*125000), "1", i%2 == 0, i%3 == 0, 16+4*(i%5))
	}
	gdi1, _ := guiHandles()
	if gdi1-gdi0 > 2 {
		t.Errorf("GDI objects grew from %d to %d", gdi0, gdi1)
	}
}

// SPEED_PREVIEW_DIR=dir saves the icons enlarged 8x over both taskbar colours, to look at.
func TestNativeSpeedIconPreview(t *testing.T) {
	dir := os.Getenv("SPEED_PREVIEW_DIR")
	if dir == "" {
		t.Skip("set SPEED_PREVIEW_DIR to save the preview")
	}
	numbers := []string{"0.3", "7.0", "79", "126", "999", "1234", "12000"}
	sizes := []int{16, 20, 24, 32}
	const zoom, gap = 8, 8
	cellW := 32*zoom + gap
	out := image.NewNRGBA(image.Rect(0, 0, len(numbers)*cellW, 2*len(sizes)*(32*zoom+gap)))
	for band, dark := range []bool{true, false} {
		bg := color.NRGBA{0xF3, 0xF3, 0xF3, 255} // light taskbar
		if dark {
			bg = color.NRGBA{0x20, 0x20, 0x20, 255}
		}
		for row, size := range sizes {
			y0 := (band*len(sizes) + row) * (32*zoom + gap)
			for col, s := range numbers {
				img := speedIconWindows(s, "1.0", col%2 == 0, dark, size)
				x0 := col * cellW
				for y := 0; y < size*zoom; y++ {
					for x := 0; x < size*zoom; x++ {
						c := img.NRGBAAt(x/zoom, y/zoom)
						a := float64(c.A) / 255
						mix := func(f, b uint8) uint8 { return uint8(float64(f)*a + float64(b)*(1-a) + 0.5) }
						out.SetNRGBA(x0+x, y0+y, color.NRGBA{mix(c.R, bg.R), mix(c.G, bg.G), mix(c.B, bg.B), 255})
					}
				}
			}
		}
	}
	f, err := os.Create(filepath.Join(dir, "speed-native.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, out); err != nil {
		t.Fatal(err)
	}
}
