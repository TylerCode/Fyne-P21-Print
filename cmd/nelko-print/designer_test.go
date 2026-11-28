package main

import (
	"image"
	"testing"

	"nelko-print/internal/tspl"
)

// A photo added in the Designer fits the label, keeps its shape and is
// stored at a size that keeps the remembered design small.
func TestNewDesignerImageFitsLabel(t *testing.T) {
	size := tspl.Label14x40 // canvas 284 x 96
	el := newDesignerImage(image.NewRGBA(image.Rect(0, 0, 4000, 3000)), size)
	b := el.Bounds()
	if b.W > float64(size.PixelH) || b.H > float64(size.PixelW) {
		t.Errorf("box %vx%v is larger than the label", b.W, b.H)
	}
	if b.H != float64(size.PixelW) || b.W != 128 {
		t.Errorf("box %vx%v, want 128x96 (fills the height, keeps 4:3)", b.W, b.H)
	}
	if s := el.Src.Bounds(); max(s.Dx(), s.Dy()) > maxDesignerImagePx {
		t.Errorf("stored image %v, want at most %d px", s, maxDesignerImagePx)
	}
}

func TestKeepAspect(t *testing.T) {
	src := image.Pt(200, 100) // 2:1
	for _, c := range []struct{ w, h, ww, wh float64 }{
		{300, 100, 300, 150}, // dragged mostly right: width leads
		{100, 120, 240, 120}, // dragged mostly down: height leads
		{200, 100, 200, 100}, // already 2:1
	} {
		if w, h := keepAspect(c.w, c.h, src); w != c.ww || h != c.wh {
			t.Errorf("keepAspect(%v, %v) = %v, %v; want %v, %v", c.w, c.h, w, h, c.ww, c.wh)
		}
	}
}
