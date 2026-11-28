package main

import (
	"encoding/json"
	"fmt"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nelko-print/internal/library"
)

// Print history: every successful print, from any tab, is remembered as a
// library item (same format as the Label library), so it can be opened
// again later.
const (
	prefHistory = "history.v2"
	// prefTextHistory is the old, Text-tab-only history; migrated on load.
	prefTextHistory = "textHistory"
	maxHistory      = 50
)

// textHistoryEntry is the Text tab's settings, as read from and restored to
// its widgets (also the format of the old Text-tab-only history).
type textHistoryEntry struct {
	Text          string    `json:"text"`
	LabelSize     string    `json:"labelSize"`
	Orientation   string    `json:"orientation"` // Text tab dropdown value
	FontName      string    `json:"fontName,omitempty"`
	FitText       bool      `json:"fitText"`
	FontSize      float64   `json:"fontSize"`
	Invert        bool      `json:"invert"`
	WordBreakOnly bool      `json:"wordBreakOnly"`
	PaddingMM     float64   `json:"paddingMM"`
	Align         string    `json:"align,omitempty"` // "Left", "Center" or "Right"
	PrintedAt     time.Time `json:"printedAt"`
}

// addToHistory puts it first, dropping an older entry for the same label
// and keeping at most maxHistory entries.
func addToHistory(list []library.Item, it library.Item) []library.Item {
	out := []library.Item{it}
	for _, old := range list {
		if !library.SameLabel(old, it) && len(out) < maxHistory {
			out = append(out, old)
		}
	}
	return out
}

func (a *App) loadHistory() []library.Item {
	prefs := a.fyneApp.Preferences()
	var list []library.Item
	if s := prefs.String(prefHistory); s != "" {
		_ = json.Unmarshal([]byte(s), &list) // corrupt data: start empty
	}
	// Migrate the old Text-tab-only history once.
	if s := prefs.String(prefTextHistory); s != "" {
		var old []textHistoryEntry
		if json.Unmarshal([]byte(s), &old) == nil {
			for _, e := range old {
				list = append(list, library.Item{
					Kind: library.KindText, LabelSize: e.LabelSize,
					Text: textLabelFromEntry(e), SavedAt: e.PrintedAt,
				})
			}
		}
		if len(list) > maxHistory {
			list = list[:maxHistory]
		}
		a.saveHistory(list)
		prefs.RemoveValue(prefTextHistory)
	}
	return list
}

func (a *App) saveHistory(list []library.Item) {
	b, err := json.Marshal(list)
	if err != nil {
		return
	}
	a.fyneApp.Preferences().SetString(prefHistory, string(b))
}

// recordPrint adds a successfully printed label to the history.
func (a *App) recordPrint(it library.Item) {
	it.SavedAt = time.Now()
	a.saveHistory(addToHistory(a.loadHistory(), it))
}

func historyDetail(it library.Item) string {
	return fmt.Sprintf("%s · %s · %s", it.KindName(), it.LabelSize, it.SavedAt.Local().Format("2 Jan 2006, 15:04"))
}

// showHistory opens the list of printed labels. Tapping one opens it in its
// tab; the bin icon removes it.
func (a *App) showHistory() {
	list := a.loadHistory()
	var d dialog.Dialog

	empty := widget.NewLabel("No labels printed yet. Every label you print appears here.")
	empty.Wrapping = fyne.TextWrapWord
	empty.Alignment = fyne.TextAlignCenter

	var lst *widget.List
	lst = widget.NewList(
		func() int { return len(list) },
		func() fyne.CanvasObject {
			title := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			title.Truncation = fyne.TextTruncateEllipsis
			detail := widget.NewLabel("")
			del := widget.NewButtonWithIcon("", theme.DeleteIcon(), nil)
			del.Importance = widget.LowImportance
			return container.NewBorder(nil, nil, nil, del, container.NewVBox(title, detail))
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			row := o.(*fyne.Container)
			texts := row.Objects[0].(*fyne.Container)
			texts.Objects[0].(*widget.Label).SetText(list[i].Title())
			texts.Objects[1].(*widget.Label).SetText(historyDetail(list[i]))
			row.Objects[1].(*widget.Button).OnTapped = func() {
				list = append(list[:i:i], list[i+1:]...)
				a.saveHistory(list)
				lst.UnselectAll()
				lst.Refresh()
				if len(list) == 0 {
					empty.Show()
				}
			}
		},
	)
	lst.OnSelected = func(i widget.ListItemID) {
		it := list[i]
		d.Hide()
		if err := a.openLibraryItem(it); err != nil {
			dialog.ShowError(err, a.window)
			return
		}
		a.statusLabel.SetText("Opened from history: " + it.Title())
	}
	if len(list) > 0 {
		empty.Hide()
	}

	// The empty message must get the full width: a wrapping label inside
	// container.NewCenter is squeezed to its narrowest size and wraps after
	// every letter. Spacers center it vertically instead.
	emptyBox := container.NewVBox(layout.NewSpacer(), empty, layout.NewSpacer())
	d = dialog.NewCustom("Print history", "Close", container.NewStack(lst, emptyBox), a.window)
	d.Resize(fyne.NewSize(520, 420))
	d.Show()
}
