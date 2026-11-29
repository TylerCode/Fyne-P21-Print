package main

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"

	"nelko-print/internal/label"
	"nelko-print/internal/tspl"
)

// An element reaching past the label is drawn only inside the canvas, not
// over the rest of the window (a large image covered the left panel).
func TestDesignerCanvasClipsElements(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	size := tspl.Label14x40
	doc := &label.Document{}
	c := newLabelCanvas(doc, size, func() {})
	shape := label.NewShape(label.FilledRect)
	doc.Elements = append(doc.Elements, shape)
	shape.SetBounds(label.Rect{X: -2000, Y: -2000, W: 5000, H: 5000}) // covers everything

	left := canvas.NewRectangle(color.White) // stands in for the left panel
	left.SetMinSize(fyne.NewSize(200, 10))
	w := test.NewWindow(container.NewHSplit(left, newClipKeepMin(c)))
	defer w.Close()
	w.Resize(fyne.NewSize(900, 400))
	c.Rebuild()

	img := w.Canvas().Capture()
	scale := float32(img.Bounds().Dx()) / w.Canvas().Size().Width
	if r, g, b, _ := img.At(int(50*scale), int(200*scale)).RGBA(); r < 0x8000 && g < 0x8000 && b < 0x8000 {
		t.Fatal("element drawn over the left panel")
	}
	if min := newClipKeepMin(c).MinSize(); min != c.MinSize() {
		t.Fatalf("clip min size %v, want the canvas's %v", min, c.MinSize())
	}
}
