package imaging

import (
	"bytes"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/gen2brain/avif"
	"golang.org/x/image/tiff"
)

// halfBlack is a 16x16 image, left half opaque black, right half transparent.
func halfBlack() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.NRGBA{0, 0, 0, 255})
		}
	}
	return img
}

func checkHalfBlack(t *testing.T, img image.Image) {
	t.Helper()
	b := img.Bounds()
	left := rgbToGray(img.At(b.Min.X+b.Dx()/4, b.Min.Y+b.Dy()/2))
	right := rgbToGray(img.At(b.Min.X+b.Dx()*3/4, b.Min.Y+b.Dy()/2))
	if left > 64 || right < 192 {
		t.Fatalf("left gray %d (want dark), right gray %d (want light)", left, right)
	}
}

func TestDecodeAVIF(t *testing.T) {
	var buf bytes.Buffer
	if err := avif.Encode(&buf, halfBlack(), avif.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	img, err := Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	checkHalfBlack(t, img)
}

func TestDecodeTIFF(t *testing.T) {
	var buf bytes.Buffer
	if err := tiff.Encode(&buf, halfBlack(), nil); err != nil {
		t.Fatal(err)
	}
	img, err := Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	checkHalfBlack(t, img)
}

func TestDecodeSVG(t *testing.T) {
	svg := `<?xml version="1.0"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 10">
  <rect x="0" y="0" width="10" height="10" fill="#000"/>
</svg>`
	img, err := Decode(strings.NewReader(svg))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != svgLongSide || b.Dy() != svgLongSide/2 {
		t.Fatalf("size %v, want %dx%d", b.Size(), svgLongSide, svgLongSide/2)
	}
	checkHalfBlack(t, img)
}

func TestDecodeUnknown(t *testing.T) {
	if _, err := Decode(strings.NewReader("not an image")); err == nil {
		t.Fatal("want an error")
	}
}
