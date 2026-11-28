package main

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// valueSlider puts s's current value, formatted with format (e.g. "%.0f pt"),
// to its right, so every slider in the app shows what it is set to. Set
// s.OnChanged before calling it.
func valueSlider(s *widget.Slider, format string) fyne.CanvasObject {
	value := widget.NewLabel(fmt.Sprintf(format, s.Value))
	value.Alignment = fyne.TextAlignTrailing
	onChanged := s.OnChanged
	s.OnChanged = func(v float64) {
		value.SetText(fmt.Sprintf(format, v))
		if onChanged != nil {
			onChanged(v)
		}
	}
	// Every value gets the same width, so the sliders in a form end in line.
	width := canvas.NewRectangle(color.Transparent)
	width.SetMinSize(fyne.NewSize(widget.NewLabel("888.8 mm").MinSize().Width, 0))
	return container.NewBorder(nil, nil, nil, container.NewStack(width, value), s)
}

// hint is small text in the placeholder colour (like the Lighter/Darker
// captions) explaining the setting above it, shown inside that setting's
// form row so it reads as part of it. An error shows in the error colour.
type hint struct {
	*widget.RichText
	seg *widget.TextSegment
}

func newHint(text string) *hint {
	seg := &widget.TextSegment{Text: text, Style: widget.RichTextStyle{
		ColorName: theme.ColorNamePlaceHolder, SizeName: theme.SizeNameCaptionText, Inline: true,
	}}
	rt := widget.NewRichText(seg)
	rt.Wrapping = fyne.TextWrapWord
	return &hint{RichText: rt, seg: seg}
}

// Set shows text, in the error colour if isErr.
func (h *hint) Set(text string, isErr bool) {
	h.seg.Text = text
	h.seg.Style.ColorName = theme.ColorNamePlaceHolder
	if isErr {
		h.seg.Style.ColorName = theme.ColorNameError
	}
	h.Refresh()
}
