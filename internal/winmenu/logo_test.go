package winmenu

import (
	"image"
	imgcolor "image/color"
	"testing"
)

func TestLogoScalesIntoTheIconBox(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 101, 101))
	for y := 0; y < 101; y++ {
		for x := 0; x < 101; x++ {
			src.Set(x, y, imgcolor.NRGBA{255, 128, 0, 255})
		}
	}
	lg := newLogo(src)
	pix := lg.at(16)
	if len(pix) != 16*16*4 {
		t.Fatalf("got %d bytes", len(pix))
	}
	for i := 0; i < len(pix); i += 4 { // BGRA, a solid square stays solid
		if pix[i] != 0 || pix[i+1] != 128 || pix[i+2] != 255 || pix[i+3] != 255 {
			t.Fatalf("pixel %d = %v", i/4, pix[i:i+4])
		}
	}
	if &lg.at(16)[0] != &pix[0] {
		t.Fatal("a size should be scaled once")
	}
}

func TestWideLogoIsCentred(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			src.Set(x, y, imgcolor.NRGBA{0, 0, 255, 255})
		}
	}
	pix := newLogo(src).at(16)
	alpha := func(x, y int) byte { return pix[(y*16+x)*4+3] }
	if alpha(8, 0) != 0 || alpha(8, 15) != 0 {
		t.Fatal("a wide logo must leave the top and bottom clear")
	}
	if alpha(0, 8) != 255 || alpha(15, 8) != 255 {
		t.Fatal("a wide logo must fill the width")
	}
}

func TestLogoBorderIsTrimmed(t *testing.T) {
	// Like the providers' logos: 101×101 with the drawing in the middle 80 or so.
	src := image.NewNRGBA(image.Rect(0, 0, 101, 101))
	for y := 10; y < 91; y++ {
		for x := 10; x < 91; x++ {
			src.Set(x, y, imgcolor.NRGBA{0, 0, 255, 255})
		}
	}
	pix := newLogo(src).at(16)
	for _, p := range [][2]int{{0, 0}, {15, 0}, {0, 15}, {15, 15}, {8, 8}} {
		if a := pix[(p[1]*16+p[0])*4+3]; a != 255 {
			t.Fatalf("the drawing should fill the icon box, alpha at %v = %d", p, a)
		}
	}
}

func TestEditRowSnapshot(t *testing.T) {
	parent := &Item{}
	it := parent.AddSubMenuEdit("Rename")
	it.SetEditText("Jio Fiber", "Ethernet 3")
	if rows := snapshot(parent.kids); rows[0].editing || rows[0].title != "Rename" || rows[0].icon != iconRename {
		t.Fatalf("idle edit row = %+v", rows[0])
	}
	editItem, editBuf = it, []rune("Ji")
	defer func() { editItem, editBuf = nil, nil }()
	r := snapshot(parent.kids)[0]
	if !r.editing || r.title != "Ji" || r.placeholder != "Ethernet 3" {
		t.Fatalf("editing row = %+v", r)
	}
}

func TestLogoAndGlobeReplaceTheAdapterIcon(t *testing.T) {
	row := &Item{title: "Jio Fiber:  ↓1 ↑1 Mbps", kids: []*Item{{}}}
	row.SetIconName("Ethernet 3")
	if r := snapshot([]*Item{row})[0]; r.icon != iconEthernet {
		t.Fatalf("renamed row lost its Ethernet icon: %q", r.icon)
	}
	row.SetLogo(nil, true)
	if r := snapshot([]*Item{row})[0]; r.icon != iconGlobe || r.logo != nil {
		t.Fatalf("a provider with no logo should get the globe, got %q", r.icon)
	}
	row.SetLogo(image.NewNRGBA(image.Rect(0, 0, 4, 4)), false)
	if r := snapshot([]*Item{row})[0]; r.logo == nil {
		t.Fatal("logo not shown")
	}
}

func TestEditedKeepsTheNewestText(t *testing.T) {
	it := (&Item{}).AddSubMenuEdit("Rename")
	it.edited("one")
	it.edited("two")
	if got := <-it.EditedCh; got != "two" {
		t.Fatalf("got %q", got)
	}
}
