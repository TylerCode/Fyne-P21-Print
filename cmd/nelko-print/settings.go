package main

import (
	"encoding/json"
	"sync"
	"time"

	"fyne.io/fyne/v2"

	"nelko-print/internal/fonts"
	"nelko-print/internal/label"
	"nelko-print/internal/library"
	"nelko-print/internal/tspl"
)

// Settings and the current Designer design are remembered between launches
// (idea from allan-stampe/nelko-p21-ask-edition's settings package), stored
// in the app's preferences.
const (
	prefSettings = "settings.v1"
	prefDesign   = "design.v1"
	// settingsSaveDelay batches rapid changes (slider drags, typing).
	settingsSaveDelay = 500 * time.Millisecond
)

// savedSettings is what is remembered, as stored JSON.
type savedSettings struct {
	LabelSize     string  `json:"labelSize"`
	Density       int     `json:"density"`
	Copies        int     `json:"copies"`
	Threshold     uint8   `json:"threshold"`
	Invert        bool    `json:"invert"`
	AutoRotate    bool    `json:"autoRotate"`
	Text          string  `json:"text"`
	Orientation   string  `json:"orientation"` // Text tab dropdown value
	Font          string  `json:"font"`
	FontSize      float64 `json:"fontSize"`
	FitText       bool    `json:"fitText"`
	TextInvert    bool    `json:"textInvert"`
	WordBreakOnly bool    `json:"wordBreakOnly"`
	TextAlign     string  `json:"textAlign,omitempty"`
	// TextPaddingMM is the Text tab's side padding; nil in settings saved
	// before it moved here from its own preference.
	TextPaddingMM *float64 `json:"textPaddingMM,omitempty"`
	// Cable is the Cable tab, remembered like the Text tab.
	Cable *library.CableLabel `json:"cable,omitempty"`
}

// settingsSaver debounces saving; ready stays false while buildUI runs,
// because widget setup fires change callbacks before all values are set.
type settingsSaver struct {
	mu    sync.Mutex
	timer *time.Timer
	ready bool
}

// loadSettings restores remembered settings and the last design into a.
// Call before buildUI, so widgets start with these values. Invalid or
// missing values keep the defaults already in a.
func (a *App) loadSettings() {
	prefs := a.fyneApp.Preferences()
	a.textPaddingMM = prefs.FloatWithFallback(prefTextPadding, a.textPaddingMM)
	var s savedSettings
	if err := json.Unmarshal([]byte(prefs.String(prefSettings)), &s); err == nil {
		for _, size := range tspl.AllSizes {
			if size.Name == s.LabelSize {
				a.labelSize = size
			}
		}
		if s.Density >= 0 && s.Density <= 15 {
			a.density = s.Density
		}
		if s.Copies >= 1 && s.Copies <= maxCopies {
			a.copies = s.Copies
		}
		a.threshold = s.Threshold
		a.invert = s.Invert
		a.autoRotate = s.AutoRotate
		a.savedText = s.Text
		if s.Orientation == "Horizontal" || s.Orientation == "Vertical" || s.Orientation == library.AutoRotate {
			a.textOrientationName = s.Orientation
		}
		for _, f := range fonts.Names {
			if f == s.Font {
				a.textFont = f
			}
		}
		if s.FontSize >= 3 && s.FontSize <= 72 {
			a.fontSize = s.FontSize
		}
		a.fitText = s.FitText
		a.textInvert = s.TextInvert
		a.wordBreakOnly = s.WordBreakOnly
		if s.TextAlign == label.AlignLeft || s.TextAlign == label.AlignRight {
			a.textAlign = s.TextAlign
		}
		if p := s.TextPaddingMM; p != nil && *p >= 0 && *p <= 10 {
			a.textPaddingMM = *p
		}
		a.savedCable = s.Cable
	}
	if data := prefs.String(prefDesign); data != "" {
		if doc, err := label.UnmarshalDocument([]byte(data)); err == nil {
			a.designDoc = doc
		}
	}
}

// settingsChanged schedules saving the settings and design.
func (a *App) settingsChanged() {
	a.saver.mu.Lock()
	defer a.saver.mu.Unlock()
	if !a.saver.ready {
		return
	}
	if a.saver.timer != nil {
		a.saver.timer.Stop()
	}
	// The timer fires on its own goroutine; saving reads the widgets.
	a.saver.timer = time.AfterFunc(settingsSaveDelay, func() { fyne.Do(a.saveSettings) })
}

// saveSettings stores the current settings and design now.
func (a *App) saveSettings() {
	a.saver.mu.Lock()
	ready := a.saver.ready
	a.saver.mu.Unlock()
	if !ready {
		return
	}
	s := savedSettings{
		LabelSize:     a.labelSize.Name,
		Density:       a.density,
		Copies:        a.copies,
		Threshold:     a.threshold,
		Invert:        a.invert,
		AutoRotate:    a.autoRotate,
		Orientation:   a.textOrientationName,
		Font:          a.textFont,
		FontSize:      a.fontSize,
		FitText:       a.fitText,
		TextInvert:    a.textInvert,
		WordBreakOnly: a.wordBreakOnly,
		TextAlign:     a.textAlign,
		TextPaddingMM: &a.textPaddingMM,
	}
	if a.textEntry != nil {
		s.Text = a.textEntry.Text
	}
	if a.cable.entry != nil {
		c := a.cable.label()
		s.Cable = &c
	}
	prefs := a.fyneApp.Preferences()
	if b, err := json.Marshal(s); err == nil {
		prefs.SetString(prefSettings, string(b))
		prefs.RemoveValue(prefTextPadding) // now in settings.v1
	}
	if a.designDoc != nil {
		if b, err := label.MarshalDocument(a.designDoc); err == nil {
			prefs.SetString(prefDesign, string(b))
		}
	}
}
