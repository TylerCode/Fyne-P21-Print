package label

import (
	"image"
	"image/color"
	"testing"
)

func TestImageElementThresholds(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			src.Set(x, y, color.RGBA{0, 0, 0, 255}) // all black
		}
	}
	ie := NewImage(src)
	ie.SetBounds(Rect{0, 0, 8, 8})
	img := ie.Raster(1.0)
	if img.Bounds().Dx() != 8 || img.Bounds().Dy() != 8 {
		t.Errorf("dims=%v want 8x8", img.Bounds())
	}
	r, _, _, a := img.At(4, 4).RGBA()
	if a == 0 || r != 0 {
		t.Errorf("black source pixel should stay black opaque, got r%d a%d", r, a)
	}
}

// A transparent PNG background is paper, not black: RGBA() is premultiplied,
// so a fully transparent pixel used to read as (0,0,0) and print solid.
func TestImageTransparentIsWhite(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	src.Set(0, 0, color.NRGBA{0, 0, 0, 255}) // one opaque black dot
	out := NewImage(src).Raster(1)
	if _, _, _, a := out.At(0, 0).RGBA(); a == 0 {
		t.Fatal("opaque black pixel lost")
	}
	if _, _, _, a := out.At(2, 2).RGBA(); a != 0 {
		t.Fatal("transparent pixel rendered as ink")
	}
}
