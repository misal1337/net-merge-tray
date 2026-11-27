package winmenu

import (
	"fmt"
	"testing"
)

// numberCases are speeds as the tray writes them: one decimal below 10, whole numbers above.
func numberCases() []string {
	var out []string
	for i := 0; i < 100; i++ {
		out = append(out, fmt.Sprintf("%d.%d", i/10, i%10))
	}
	for i := 10; i < 1000; i++ {
		out = append(out, fmt.Sprint(i))
	}
	for i := 10; i < 100; i++ {
		out = append(out, fmt.Sprintf("%d.%dG", i/10, i%10))
	}
	for i := 10; i < 100; i++ {
		out = append(out, fmt.Sprintf("%dG", i))
	}
	return append(out, "-")
}

// A number put together from its cached characters must look like DirectWrite drawing it whole.
func TestNumberFromCharactersMatchesWholeText(t *testing.T) {
	num.mu.Lock()
	defer num.mu.Unlock()
	if !num.init() {
		t.Skip("no DirectWrite")
	}
	for _, size := range []int{16, 20, 24, 32} {
		worst, worstAt, off := 0, "", 0
		for _, s := range numberCases() {
			main, suffix := splitSuffix(s)
			shape := []byte(main)
			for i, c := range shape {
				if c >= '0' && c <= '9' {
					shape[i] = '0'
				}
			}
			fk := fitKey{string(shape) + suffix, size}
			lay, ok := num.layouts[fk]
			if !ok {
				if lay, ok = num.layout(string(shape), suffix, size); !ok {
					t.Fatalf("%q at %d: no layout", s, size)
				}
				num.layouts[fk] = lay
			}
			a := num.render(main, suffix, size, fk, lay, 255, 255, 255)
			b := num.renderWhole(main, suffix, size, lay, 255, 255, 255)
			if a == nil || b == nil {
				t.Fatalf("%q at %d: not drawn", s, size)
			}
			for i := 3; i < len(a.Pix); i += 4 {
				d := int(a.Pix[i]) - int(b.Pix[i])
				if d < 0 {
					d = -d
				}
				if d > 2 {
					off++
				}
				if d > worst {
					worst, worstAt = d, s
				}
			}
		}
		t.Logf("size %d: largest difference %d/255 (%q), %d pixels off by more than 2 over %d numbers", size, worst, worstAt, off, len(numberCases()))
		if worst > 8 {
			t.Errorf("size %d: %q differs from the whole text by %d/255", size, worstAt, worst)
		}
	}
}

func BenchmarkNumberNewSpeed(b *testing.B) {
	NumberImage("1.0", 16, 1, 2, 3) // the characters are drawn once
	cases := numberCases()
	for _, s := range cases {
		NumberImage(s, 16, 1, 2, 3)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ { // a new colour each time, so never a cached picture
		NumberImage(cases[i%len(cases)], 16, byte(i), byte(i>>8), byte(i>>16)|0x80)
	}
}
