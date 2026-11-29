package label

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"nelko-print/internal/tspl"
)

func TestRenderDims(t *testing.T) {
	doc := &Document{}
	img := Render(doc, tspl.Label14x40)
	if img.Bounds().Dx() != tspl.Label14x40.PixelW || img.Bounds().Dy() != tspl.Label14x40.PixelH {
		t.Errorf("dims=%v want %dx%d", img.Bounds(), tspl.Label14x40.PixelW, tspl.Label14x40.PixelH)
	}
}

func TestRenderEmptyIsWhite(t *testing.T) {
	img := Render(&Document{}, tspl.Label14x40)
	r, g, b, _ := img.At(10, 10).RGBA()
	if r < 0xf000 || g < 0xf000 || b < 0xf000 {
		t.Errorf("empty label pixel not white: %d,%d,%d", r, g, b)
	}
}

func TestRenderPlacesDarkPixels(t *testing.T) {
	doc := &Document{}
	s := NewShape(FilledRect)
	s.SetBounds(Rect{0, 0, 50, 50}) // top-left of landscape canvas
	doc.Elements = []Element{s}
	img := Render(doc, tspl.Label14x40)
	dark := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, _, _, _ := img.At(x, y).RGBA()
			if r < 0x4000 {
				dark++
			}
		}
	}
	if dark == 0 {
		t.Error("expected dark pixels from filled rect, found none")
	}
}

func TestPlaceCentersRotated(t *testing.T) {
	s := NewShape(FilledRect)
	s.SetBounds(Rect{10, 10, 20, 20})
	s.SetAngle(45)
	img, x, y := Place(s, 1.0)
	// rotated 20x20 box bounding box is ~29x29, centered on (20,20)
	cx := x + float64(img.Bounds().Dx())/2
	cy := y + float64(img.Bounds().Dy())/2
	if cx < 18 || cx > 22 || cy < 18 || cy > 22 {
		t.Errorf("center=(%.1f,%.1f) want ~(20,20)", cx, cy)
	}
}

// A 1-dot frame around the whole label must survive the rotation into the
// print buffer on all four edges (the rotation used to drop the label's top
// row of dots and shift everything by one).
func TestRenderKeepsAllEdges(t *testing.T) {
	size := tspl.Label14x40
	frame := NewShape(Rectangle)
	frame.StrokeWidth = 1
	frame.SetBounds(Rect{0, 0, float64(size.PixelH), float64(size.PixelW)})
	img := Render(&Document{Elements: []Element{frame}}, size)
	dark := func(x, y int) bool { r, _, _, _ := img.At(x, y).RGBA(); return r < 0x8000 }
	w, h := size.PixelW, size.PixelH
	edges := map[string]func(i int) bool{
		"left column":  func(i int) bool { return dark(0, i) },
		"right column": func(i int) bool { return dark(w-1, i) },
		"top row":      func(i int) bool { return dark(i, 0) },
		"bottom row":   func(i int) bool { return dark(i, h-1) },
	}
	for name, at := range edges {
		n := h
		if strings.Contains(name, "row") {
			n = w
		}
		inked := 0
		for i := 0; i < n; i++ {
			if at(i) {
				inked++
			}
		}
		if inked < n*9/10 {
			t.Errorf("%s: only %d of %d dots inked", name, inked, n)
		}
	}
}

// Rotating by 90° must be an exact pixel permutation.
func TestRotate90IsExact(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.Set(0, 0, color.Black) // top-left
	src.Set(3, 1, color.Black) // bottom-right
	dst := RotateImage(src, 90)
	if b := dst.Bounds(); b.Dx() != 2 || b.Dy() != 4 {
		t.Fatalf("bounds %v", b)
	}
	// 90° clockwise: top-left goes to top-right, bottom-right to bottom-left.
	for _, p := range []image.Point{{1, 0}, {0, 3}} {
		if _, _, _, a := dst.At(p.X, p.Y).RGBA(); a == 0 {
			t.Errorf("expected a black pixel at %v", p)
		}
	}
}
