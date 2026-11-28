// Package library stores named labels ("templates") that can be opened in
// the app or printed from the command line. A saved label is either a
// Text-tab label with its settings or a Designer design. Concept from
// allan-stampe/nelko-p21-ask-edition's label library.
package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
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
)

// TextLabel is a Text tab label and its settings.
type TextLabel struct {
	Text          string  `json:"text"`
	Orientation   string  `json:"orientation"` // "Horizontal" (along the label) or "Vertical"
	FontName      string  `json:"fontName,omitempty"`
	FitText       bool    `json:"fitText"`
	FontSize      float64 `json:"fontSize"` // points, used when FitText is false
	Invert        bool    `json:"invert"`
	WordBreakOnly bool    `json:"wordBreakOnly"`
	PaddingMM     float64 `json:"paddingMM"`
}

// Item is one saved label.
type Item struct {
	Name      string          `json:"name"`
	Kind      Kind            `json:"kind"`
	LabelSize string          `json:"labelSize"`
	Text      *TextLabel      `json:"text,omitempty"`
	Design    json.RawMessage `json:"design,omitempty"` // label.MarshalDocument output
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
	}
}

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
	}
	return nil, fmt.Errorf("%q has unknown kind %q", it.Name, it.Kind)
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
