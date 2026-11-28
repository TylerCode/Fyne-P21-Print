package main

import (
	"reflect"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
)

func renderedTexts(o fyne.CanvasObject) (out []string) {
	switch v := o.(type) {
	case *canvas.Text:
		return []string{v.Text}
	case *fyne.Container:
		for _, c := range v.Objects {
			out = append(out, renderedTexts(c)...)
		}
	case fyne.Widget:
		for _, c := range test.WidgetRenderer(v).Objects() {
			out = append(out, renderedTexts(c)...)
		}
	}
	return out
}

// The Cable tab replaces its hint's lines on every change; the window must
// show the new ones.
func TestHintShowsNewLines(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	h := newHint("first\nsecond")
	w.SetContent(h)
	w.Resize(fyne.NewSize(400, 200))
	h.SetParts("changed\nlines", "warning")
	if got, want := renderedTexts(h), []string{"changed", "lines", "warning"}; !reflect.DeepEqual(got, want) {
		t.Errorf("shows %q, want %q", got, want)
	}
}
