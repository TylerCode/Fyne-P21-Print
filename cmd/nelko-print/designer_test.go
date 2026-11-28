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
