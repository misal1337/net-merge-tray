package winmenu

import (
	"image"
	"math"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// NumberImage draws a short number, such as a speed ("79", "7.0", "126"), as large as it fits in a
// size x size square, in Windows 11's own font (Segoe UI Variable, semibold) through DirectWrite, the way
// the menu draws its text. The ink is r, g, b; the picture's alpha is the text's antialiased coverage.
// It returns nil if DirectWrite can't be used, so the caller can fall back on something else.
//
// It may be called from any goroutine: it has its own factories and target, separate from the menu
// thread's, and a lock around them.
func NumberImage(s string, size int, r, g, b uint8) *image.NRGBA {
	if s == "" || size < 8 {
		return nil
	}
	num.mu.Lock()
	defer num.mu.Unlock()
	if !num.init() {
		return nil
	}
	key := numberKey{s, size, r, g, b}
	if img, ok := num.done[key]; ok { // speeds repeat: the same picture is not drawn twice
		return img
	}
	// Segoe UI's digits all have the same width, so the fitted size depends only on the number's shape:
	// "126" and "999" are both "000". Fitting takes several drawings; it is done once per shape and size.
	shape := []byte(s)
	for i, c := range shape {
		if c >= '0' && c <= '9' {
			shape[i] = '0'
		}
	}
	fk := fitKey{string(shape), size}
	fit, ok := num.fits[fk]
	if !ok {
		var good bool
		if fit, good = num.fit(string(shape), size); !good {
			return nil
		}
		num.fits[fk] = fit
	}
	img := num.render(s, size, fk, fit, r, g, b)
	if img != nil {
		if len(num.done) >= 512 { // a few days of different speeds: start again rather than grow
			clear(num.done)
		}
		num.done[key] = img
	}
	return img
}

type numberKey struct {
	s       string
	size    int
	r, g, b uint8
}

type fitKey struct {
	shape string
	size  int
}

// numberFit is the font size a number's shape gets in a square, and where its ink then is.
type numberFit struct {
	px  float64
	box inkBox
}

func (n *numberText) fit(s string, size int) (numberFit, bool) {
	num := n
	// Measure the ink at a first guess, scale the font to the square, and repeat until it settles:
	// the strokes change a little with the size, so one step is not exact.
	px := float64(size)
	var box inkBox
	for i := 0; i < 5; i++ {
		var ok bool
		if box, ok = num.measure(s, px, size); !ok {
			return numberFit{}, false
		}
		f := math.Min(float64(size)/box.w(), float64(size)/box.h())
		px *= f
		if math.Abs(f-1) < 0.01 {
			break
		}
	}
	for i := 0; i < 40; i++ { // then make sure it fits: never cut off a digit
		var ok bool
		if box, ok = num.measure(s, px, size); !ok {
			return numberFit{}, false
		}
		if box.w() <= float64(size) && box.h() <= float64(size) {
			break
		}
		px -= 0.25
	}
	return numberFit{px, box}, true
}

// render puts s together from its characters, each drawn once by DirectWrite in its own place in the
// number and kept: after the first few updates a new speed costs only adding up a few hundred bytes.
// A character is drawn alone by drawing the number's shape with the others clear (see draw), so it lands
// on the same fractional position, with the same antialiasing, as in the whole number. Where two
// characters' soft edges meet they are combined the way Direct2D draws one over the other.
func (n *numberText) render(s string, size int, fk fitKey, fit numberFit, r, g, b uint8) *image.NRGBA {
	if len(s) != len(fk.shape) {
		return nil
	}
	cov := make([]byte, size*size)
	for k := 0; k < len(s); k++ {
		gk := glyphKey{fk, k, s[k]}
		gl, ok := n.glyphs[gk]
		if !ok {
			text := []byte(fk.shape)
			text[k] = s[k]
			if gl = n.drawFitted(string(text), size, fit, k); gl == nil {
				return nil
			}
			n.glyphs[gk] = gl
		}
		for i, a := range gl {
			if a != 0 {
				c := int(cov[i])
				cov[i] = byte(c + int(a) - (c*int(a)+127)/255)
			}
		}
	}
	return coverageImage(cov, size, r, g, b)
}

// renderWhole draws all of s in one go, as DirectWrite would: what render must match (see the test).
func (n *numberText) renderWhole(s string, size int, fit numberFit, r, g, b uint8) *image.NRGBA {
	cov := n.drawFitted(s, size, fit, -1)
	if cov == nil {
		return nil
	}
	return coverageImage(cov, size, r, g, b)
}

// drawFitted draws text at the fitted size, centred in the square on whole pixels so the strokes land
// where DirectWrite put them, and returns the square's coverage. It is drawn with the same room around it
// as when it was measured, then cut out: a layout as narrow as the icon would not draw the same.
func (n *numberText) drawFitted(text string, size int, fit numberFit, only int) []byte {
	pad := size * 2
	w, h := size*6+pad*2, size*3+pad*2
	x := math.Round((float64(size)-fit.box.w())/2 - fit.box.left)
	y := math.Round((float64(size)-fit.box.h())/2 - fit.box.top)
	all := n.draw(text, fit.px, w, h, float64(pad)+x, float64(pad)+y, only)
	if all == nil {
		return nil
	}
	cov := make([]byte, size*size)
	for py := 0; py < size; py++ {
		copy(cov[py*size:(py+1)*size], all[(pad+py)*w+pad:])
	}
	return cov
}

func coverageImage(cov []byte, size int, r, g, b uint8) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for i, a := range cov {
		if a != 0 {
			o := i * 4
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = r, g, b, a
		}
	}
	return img
}

type glyphKey struct {
	fit  fitKey
	slot int
	ch   byte
}

// inkBox is where the drawn text has ink, in pixels from the layout's origin.
type inkBox struct{ left, top, right, bottom float64 }

func (b inkBox) w() float64 { return b.right - b.left }
func (b inkBox) h() float64 { return b.bottom - b.top }

type numberText struct {
	mu            sync.Mutex
	tried         bool
	d2d, dw       *comObject
	target, brush *comObject
	clear, tnum   *comObject // a see-through brush, and the tabular-digits feature
	family        string
	fits          map[fitKey]numberFit
	done          map[numberKey]*image.NRGBA
	glyphs        map[glyphKey][]byte
}

var num numberText

func (n *numberText) init() bool {
	if n.tried {
		return n.brush != nil
	}
	n.tried = true
	n.fits, n.done, n.glyphs = map[fitKey]numberFit{}, map[numberKey]*image.NRGBA{}, map[glyphKey][]byte{}
	pD2D1CreateFactory.Call(0, uintptr(unsafe.Pointer(&iidD2DFactory)), 0, uintptr(unsafe.Pointer(&n.d2d)))
	pDWriteCreateFactory.Call(0, uintptr(unsafe.Pointer(&iidDWFactory)), uintptr(unsafe.Pointer(&n.dw)))
	if n.d2d == nil || n.dw == nil {
		return false
	}
	const software, bgra8, premultiplied, grayscale = 1, 87, 1, 2
	props := struct {
		kind, format, alpha uint32
		dpiX, dpiY          float32
		usage, minLevel     uint32
	}{kind: software, format: bgra8, alpha: premultiplied, dpiX: baseDPI, dpiY: baseDPI}
	if failed(n.d2d.call(d2dFactoryCreateDCTarget, uintptr(unsafe.Pointer(&props)), uintptr(unsafe.Pointer(&n.target)))) || n.target == nil {
		n.target = nil
		return false
	}
	n.target.call(rtSetTextAntialias, grayscale)
	var params *comObject
	const flatPixels, naturalSymmetric = 0, 5
	n.dw.call(dwCustomParams, float32Arg(textGamma), float32Arg(0), float32Arg(0), flatPixels, naturalSymmetric, uintptr(unsafe.Pointer(&params)))
	if params != nil {
		n.target.call(rtSetTextParams, uintptr(unsafe.Pointer(params)))
		params.release()
	}
	white := [4]float32{1, 1, 1, 1}
	n.target.call(rtCreateSolidBrush, uintptr(unsafe.Pointer(&white)), 0, uintptr(unsafe.Pointer(&n.brush)))
	clearInk := [4]float32{0, 0, 0, 0}
	n.target.call(rtCreateSolidBrush, uintptr(unsafe.Pointer(&clearInk)), 0, uintptr(unsafe.Pointer(&n.clear)))
	if n.dw.call(dwCreateTypography, uintptr(unsafe.Pointer(&n.tnum))) == 0 && n.tnum != nil {
		const tnum = 't' | 'n'<<8 | 'u'<<16 | 'm'<<24
		n.tnum.call(typographyAddFeature, tnum|1<<32) // DWRITE_FONT_FEATURE{tnum, 1}, by value
	}
	n.family = firstInstalledIn(n.dw, "Segoe UI Variable Display", "Segoe UI")
	return n.brush != nil && n.clear != nil
}

// vtable indexes used only here (dwrite.h).
const (
	dwCreateTypography     = 16
	typographyAddFeature   = 3
	layoutSetDrawingEffect = 38
	layoutSetTypography    = 40
)

// measure draws s at px with room around it and reports where its ink is.
func (n *numberText) measure(s string, px float64, size int) (inkBox, bool) {
	pad := size * 2
	w, h := size*6+pad*2, size*3+pad*2
	cov := n.draw(s, px, w, h, float64(pad), float64(pad), -1)
	if cov == nil {
		return inkBox{}, false
	}
	x0, y0, x1, y1 := w, h, -1, -1
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if cov[y*w+x] > 8 { // the faintest fringe doesn't count as the digit's edge
				x0, y0 = min(x0, x), min(y0, y)
				x1, y1 = max(x1, x), max(y1, y)
			}
		}
	}
	if x1 < 0 {
		return inkBox{}, false
	}
	p := float64(pad)
	return inkBox{float64(x0) - p, float64(y0) - p, float64(x1+1) - p, float64(y1+1) - p}, true
}

// draw renders s in white at px, its layout's origin at x, y, into a w x h frame, and returns each
// pixel's coverage (the alpha, 0 to 255). only >= 0 draws only that character, the others laid out as usual
// but painted with a clear brush, so it lands exactly where it does in the whole text. Digits are tabular
// (the font's tnum feature): all as wide as each other, so a number keeps its width and its places.
func (n *numberText) draw(s string, px float64, w, h int, x, y float64, only int) []byte {
	const semibold, normalStyle, normalStretch = 600, 0, 5
	var f *comObject
	wfamily, _ := windows.UTF16PtrFromString(n.family)
	wlocale, _ := windows.UTF16PtrFromString("en-us")
	n.dw.call(dwCreateTextFormat, uintptr(unsafe.Pointer(wfamily)), 0, semibold, normalStyle, normalStretch, float32Arg(px), uintptr(unsafe.Pointer(wlocale)), uintptr(unsafe.Pointer(&f)))
	if f == nil {
		return nil
	}
	defer f.release()
	const noWrap = 1
	f.call(fmtSetWrapping, noWrap)
	u, _ := windows.UTF16FromString(s)
	var l *comObject
	n.dw.call(dwCreateTextLayout, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(f)), float32Arg(float64(w)), float32Arg(float64(h)), uintptr(unsafe.Pointer(&l)))
	if l == nil {
		return nil
	}
	defer l.release()
	whole := uintptr(len(u)-1) << 32 // DWRITE_TEXT_RANGE{0, all}, passed by value
	if n.tnum != nil {
		l.call(layoutSetTypography, uintptr(unsafe.Pointer(n.tnum)), whole)
	}
	if only >= 0 {
		l.call(layoutSetDrawingEffect, uintptr(unsafe.Pointer(n.clear)), whole)
		l.call(layoutSetDrawingEffect, 0, uintptr(only)|1<<32)
	}

	frame := newDIB(w, h)
	if frame == nil {
		return nil
	}
	defer frame.free()
	clear(frame.pix)
	rc := rect32{0, 0, int32(w), int32(h)}
	if failed(n.target.call(dcBindDC, frame.dc, uintptr(unsafe.Pointer(&rc)))) {
		return nil
	}
	n.target.call(rtBeginDraw)
	origin := uintptr(math.Float32bits(float32(x))) | uintptr(math.Float32bits(float32(y)))<<32
	n.target.call(rtDrawTextLayout, origin, uintptr(unsafe.Pointer(l)), uintptr(unsafe.Pointer(n.brush)), 0)
	if failed(n.target.call(rtEndDraw, 0, 0)) {
		return nil
	}
	cov := make([]byte, w*h)
	for i := range cov {
		cov[i] = frame.pix[i*4+3]
	}
	return cov
}

// firstInstalledIn is firstInstalled with a factory of its own.
func firstInstalledIn(dw *comObject, names ...string) string {
	var fonts *comObject
	dw.call(dwGetSystemFonts, uintptr(unsafe.Pointer(&fonts)), 0)
	if fonts == nil {
		return names[len(names)-1]
	}
	defer fonts.release()
	for _, name := range names {
		var index, exists uint32
		wname, _ := windows.UTF16PtrFromString(name)
		fonts.call(collFindFamily, uintptr(unsafe.Pointer(wname)), uintptr(unsafe.Pointer(&index)), uintptr(unsafe.Pointer(&exists)))
		if exists != 0 {
			return name
		}
	}
	return names[len(names)-1]
}
