package imaging

import (
	"image"
	"image/color"
	"testing"
)

// Transparent pixels print as paper (white), not black.
func TestToMonochromeTransparentIsWhite(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	src.Set(0, 0, color.NRGBA{0, 0, 0, 255})
	data := ToMonochrome(src, 8, 8, 128, false)
	if data[0]&0x80 == 0 {
		t.Fatal("opaque black pixel not printed")
	}
	for i, b := range data[1:] {
		if b != 0 {
			t.Fatalf("byte %d = %08b: transparent area printed as ink", i+1, b)
		}
	}
	if data[0]&0x7f != 0 {
		t.Fatalf("first row = %08b: transparent area printed as ink", data[0])
	}
}
