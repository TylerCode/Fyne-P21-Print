package main

import (
	"reflect"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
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

// Print says why it is off.
func TestPrintButtonLabel(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	app := &App{fyneApp: a}
	app.printBtn = widget.NewButton("Print", nil)
	app.updatePrintButton()
	if !app.printBtn.Disabled() || app.printBtn.Text != "Print (please connect a printer)" {
		t.Errorf("no printer: %q, disabled %v", app.printBtn.Text, app.printBtn.Disabled())
	}
	app.printing = true
	app.updatePrintButton()
	if !app.printBtn.Disabled() || app.printBtn.Text != "Printing…" {
		t.Errorf("printing: %q, disabled %v", app.printBtn.Text, app.printBtn.Disabled())
	}
}
