// Package library stores named labels ("templates") that can be opened in
// the app or printed from the command line. A saved label is either a
// Text-tab label with its settings or a Designer design. Concept from
// allan-stampe/nelko-p21-ask-edition's label library.
package library

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"sort"
	"strings"
	"time"

	"nelko-print/internal/fonts"
	"nelko-print/internal/imaging"
	"nelko-print/internal/label"
	"nelko-print/internal/tspl"
)

// Kind of saved label.
type Kind string

const (
	KindText   Kind = "text"   // Text tab label
	KindDesign Kind = "design" // Designer design
	KindImage  Kind = "image"  // Image tab picture
	KindCable  Kind = "cable"  // Cable tab label
)

// ImageLabel is an Image tab picture, stored at label resolution (it is
// printed at 1 bit per dot anyway) with its conversion settings.
type ImageLabel struct {
	PNG       []byte `json:"png"`
	Threshold uint8  `json:"threshold"`
	Invert    bool   `json:"invert"`
	// Orientation is AutoRotate to turn the picture to fit the label when
	// printed, or "" to print it as stored (labels saved before this field
	// stored the picture already turned).
	Orientation string `json:"orientation,omitempty"`
}

// CableLabel is a Cable tab label.
type CableLabel struct {
	Text       string  `json:"text"`
	Flag       bool    `json:"flag"` // flag style; false = wrap around
	DiameterMM float64 `json:"diameterMM"`
	Invert     bool    `json:"invert"`
	// Orientation is "Horizontal" (along the label), "Vertical" (across
	// the tape) or AutoRotate; "" (labels saved before) also auto-rotates.
	Orientation string `json:"orientation,omitempty"`
	// FontSize in points; 0 (and labels saved before) fits the text.
	FontSize float64 `json:"fontSize,omitempty"`
}

// TextLabel is a Text tab label and its settings.
type TextLabel struct {
	Text          string  `json:"text"`
	Orientation   string  `json:"orientation"` // "Horizontal" (along the label), "Vertical" or "Auto-rotate"
	FontName      string  `json:"fontName,omitempty"`
	FitText       bool    `json:"fitText"`
	FontSize      float64 `json:"fontSize"` // points, used when FitText is false
	Invert        bool    `json:"invert"`
	WordBreakOnly bool    `json:"wordBreakOnly"`
	PaddingMM     float64 `json:"paddingMM"`
	Align         string  `json:"align,omitempty"` // "Left", "Center" or "Right"; "" = center
}

// Item is one saved label.
type Item struct {
	Name      string          `json:"name"`
	Kind      Kind            `json:"kind"`
	LabelSize string          `json:"labelSize"`
	Text      *TextLabel      `json:"text,omitempty"`
	Design    json.RawMessage `json:"design,omitempty"` // label.MarshalDocument output
	Image     *ImageLabel     `json:"image,omitempty"`
	Cable     *CableLabel     `json:"cable,omitempty"`
	SavedAt   time.Time       `json:"savedAt"`
}

// Library is the list of saved labels, sorted by name.
type Library struct {
	Items []Item `json:"items"`
}

// ErrNotFound means no saved label has the given name.
var ErrNotFound = errors.New("no saved label with that name")

// Parse reads a library stored by Marshal; "" is an empty library.
func Parse(data string) (Library, error) {
	var l Library
	if strings.TrimSpace(data) == "" {
		return l, nil
	}
	err := json.Unmarshal([]byte(data), &l)
	l.sort()
	return l, err
}

// Marshal returns the library as JSON for storing.
func (l Library) Marshal() (string, error) {
	b, err := json.Marshal(l)
	return string(b), err
}

func (l *Library) sort() {
	sort.SliceStable(l.Items, func(i, j int) bool {
		return strings.ToLower(l.Items[i].Name) < strings.ToLower(l.Items[j].Name)
	})
}

func (l *Library) index(name string) int {
	for i, it := range l.Items {
		if strings.EqualFold(it.Name, strings.TrimSpace(name)) {
			return i
		}
	}
	return -1
}

// Find returns the saved label with this name (case-insensitive).
func (l Library) Find(name string) (Item, bool) {
	if i := l.index(name); i >= 0 {
		return l.Items[i], true
	}
	return Item{}, false
}

// Put saves it under it.Name, replacing a saved label of the same name.
func (l *Library) Put(it Item) error {
	it.Name = strings.TrimSpace(it.Name)
	if it.Name == "" {
		return errors.New("a saved label needs a name")
	}
	if it.SavedAt.IsZero() {
		it.SavedAt = time.Now()
	}
	if i := l.index(it.Name); i >= 0 {
		l.Items[i] = it
	} else {
		l.Items = append(l.Items, it)
	}
	l.sort()
	return nil
}

// Delete removes the saved label with this name.
func (l *Library) Delete(name string) error {
	i := l.index(name)
	if i < 0 {
		return ErrNotFound
	}
	l.Items = append(l.Items[:i], l.Items[i+1:]...)
	return nil
}

// Rename gives a saved label a new name that no other label uses.
func (l *Library) Rename(oldName, newName string) error {
	newName = strings.TrimSpace(newName)
	i := l.index(oldName)
	if i < 0 {
		return ErrNotFound
	}
	if newName == "" {
		return errors.New("a saved label needs a name")
	}
	if j := l.index(newName); j >= 0 && j != i {
		return fmt.Errorf("a saved label named %q already exists", newName)
	}
	l.Items[i].Name = newName
	l.sort()
	return nil
}

// Size returns the item's label size, or fallback if it has none or an
// unknown one.
func (it Item) Size(fallback tspl.LabelSize) tspl.LabelSize {
	for _, s := range tspl.AllSizes {
		if s.Name == it.LabelSize {
			return s
		}
	}
	return fallback
}

// Document parses a design item.
func (it Item) Document() (*label.Document, error) {
	if it.Kind != KindDesign {
		return nil, fmt.Errorf("%q is not a Designer label", it.Name)
	}
	return label.UnmarshalDocument(it.Design)
}

// Options are the renderer options for a text label.
func (t TextLabel) Options() imaging.TextOptions {
	size := t.FontSize
	if t.FitText {
		size = 0 // auto-fit
	}
	// The Text tab's "Horizontal" runs along the label, which the renderer
	// calls Vertical (the print buffer is portrait).
	o := imaging.Vertical
	if t.Orientation == "Vertical" {
		o = imaging.Horizontal
	}
	return imaging.TextOptions{
		FontName:      t.FontName,
		FontSize:      size,
		Orientation:   o,
		Invert:        t.Invert,
		WordBreakOnly: t.WordBreakOnly,
		PaddingX:      int(t.PaddingMM*imaging.DotsPerMM + 0.5),
		Align:         imaging.TextAlignNamed(t.Align),
		AutoRotate:    t.Orientation == AutoRotate,
	}
}

// AutoRotate is the Text tab orientation that picks the direction in which
// the text fits larger.
const AutoRotate = "Auto-rotate"

// Render draws the saved label for printing (portrait print buffer of
// size). For a text template, text replaces the saved text if not empty.
func (it Item) Render(size tspl.LabelSize, text string) (image.Image, error) {
	switch it.Kind {
	case KindText:
		if it.Text == nil {
			return nil, fmt.Errorf("%q has no text settings", it.Name)
		}
		t := *it.Text
		if text != "" {
			t.Text = text
		}
		return imaging.RenderTextWithOptions(t.Text, size.PixelW, size.PixelH, t.Options())
	case KindDesign:
		doc, err := it.Document()
		if err != nil {
			return nil, err
		}
		if text != "" {
			// Replace the text of the first text element, so designs work
			// as templates too.
			for _, el := range doc.Elements {
				if te, ok := el.(*label.TextElement); ok {
					te.Text = text
					break
				}
			}
		}
		return label.Render(doc, size), nil
	case KindImage:
		if it.Image == nil {
			return nil, fmt.Errorf("%q has no image", it.Name)
		}
		src, err := png.Decode(bytes.NewReader(it.Image.PNG))
		if err != nil {
			return nil, fmt.Errorf("%q: %w", it.Name, err)
		}
		if it.Image.Orientation == AutoRotate {
			src = imaging.RotateToFit(src, size.PixelW, size.PixelH)
		}
		// Apply the item's own threshold and invert, so the result prints
		// the same with any settings.
		mono := imaging.ToMonochrome(src, size.PixelW, size.PixelH, it.Image.Threshold, it.Image.Invert)
		return imaging.PreviewMonochrome(mono, size.PixelW, size.PixelH), nil
	case KindCable:
		if it.Cable == nil {
			return nil, fmt.Errorf("%q has no cable settings", it.Name)
		}
		c := *it.Cable
		if text != "" {
			c.Text = text
		}
		img, _, err := imaging.RenderCableLabel(c.Options(size), size.PixelW, size.PixelH)
		return img, err
	}
	return nil, fmt.Errorf("%q has unknown kind %q", it.Name, it.Kind)
}

// Options are the cable renderer's options for a label of size.
func (c CableLabel) Options(size tspl.LabelSize) imaging.CableLabel {
	mode := imaging.CableWrap
	if c.Flag {
		mode = imaging.CableFlag
	}
	dir := imaging.CableTextAuto
	switch c.Orientation {
	case "Horizontal":
		dir = imaging.CableTextAlong
	case "Vertical":
		dir = imaging.CableTextAcross
	}
	return imaging.CableLabel{Text: c.Text, Mode: mode, DiameterMM: c.DiameterMM, LabelLenMM: size.Height,
		Invert: c.Invert, TextDir: dir, FontSize: c.FontSize}
}

// NewImageLabel stores img for an image item of size. With autoRotate the
// picture is stored as loaded and turned to fit when printed (see Render);
// either way it is stored at label resolution, as it prints at 1 bit per
// dot and a photo would make the preferences file huge.
func NewImageLabel(img image.Image, size tspl.LabelSize, threshold uint8, invert, autoRotate bool) (*ImageLabel, error) {
	w, h := size.PixelW, size.PixelH
	orientation := ""
	if autoRotate {
		orientation = AutoRotate
		// Fit it so that it fills the label once turned (as RotateToFit
		// decides from the shapes).
		if b := img.Bounds(); b.Dx() != b.Dy() && (b.Dx() > b.Dy()) != (w > h) {
			w, h = h, w
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, imaging.ResizeToFit(img, w, h)); err != nil {
		return nil, err
	}
	return &ImageLabel{PNG: buf.Bytes(), Threshold: threshold, Invert: invert, Orientation: orientation}, nil
}

// Title is a short description of the label's content, e.g. its text.
func (it Item) Title() string {
	first := func(s string) string {
		s = strings.TrimSpace(s)
		line, _, more := strings.Cut(s, "\n")
		if more {
			line += " …"
		}
		return line
	}
	switch it.Kind {
	case KindText:
		if it.Text != nil && strings.TrimSpace(it.Text.Text) != "" {
			return first(it.Text.Text)
		}
	case KindCable:
		if it.Cable != nil && strings.TrimSpace(it.Cable.Text) != "" {
			return first(it.Cable.Text)
		}
	case KindDesign:
		if doc, err := it.Document(); err == nil {
			for _, el := range doc.Elements {
				if te, ok := el.(*label.TextElement); ok && strings.TrimSpace(te.Text) != "" {
					return first(te.Text)
				}
			}
			return fmt.Sprintf("Design with %d element(s)", len(doc.Elements))
		}
	case KindImage:
		return "Image"
	}
	return "Label"
}

// KindName is the kind as shown to the user.
func (it Item) KindName() string {
	switch it.Kind {
	case KindDesign:
		return "Designer"
	case KindImage:
		return "Image"
	case KindCable:
		return "Cable"
	}
	return "Text"
}

// SameLabel reports whether two items print the same label (ignoring name
// and time), used to avoid duplicate history entries.
func SameLabel(a, b Item) bool {
	a.Name, b.Name = "", ""
	a.SavedAt, b.SavedAt = time.Time{}, time.Time{}
	ja, err1 := json.Marshal(a)
	jb, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(ja, jb)
}

// Starters are the templates a new library begins with.
func Starters() Library {
	l := Library{}
	_ = l.Put(Item{Name: "small", Kind: KindText, LabelSize: tspl.Label14x40.Name, Text: &TextLabel{
		Text: "Label", Orientation: "Horizontal", FontName: fonts.Regular, FontSize: 14, WordBreakOnly: true, PaddingMM: 1,
	}})
	_ = l.Put(Item{Name: "big", Kind: KindText, LabelSize: tspl.Label14x40.Name, Text: &TextLabel{
		Text: "Label", Orientation: "Horizontal", FontName: fonts.Bold, FitText: true, FontSize: 24, WordBreakOnly: true, PaddingMM: 1,
	}})
	name := label.NewText("Name")
	name.FontName = fonts.Bold
	name.FontSize = 12
	name.Alignment = label.AlignLeft
	name.SetBounds(label.Rect{X: 8, Y: 8, W: 190, H: 80})
	qr := label.NewBarcode(label.QR, "https://example.com")
	qr.SetBounds(label.Rect{X: 200, Y: 8, W: 80, H: 80})
	if b, err := label.MarshalDocument(&label.Document{LabelSize: tspl.Label14x40.Name, Elements: []label.Element{name, qr}}); err == nil {
		_ = l.Put(Item{Name: "name and QR", Kind: KindDesign, LabelSize: tspl.Label14x40.Name, Design: b})
	}
	return l
}
