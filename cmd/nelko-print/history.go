package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Text tab print history: every successful text print is remembered with
// its settings, so it can be loaded again later.
const (
	prefTextHistory = "textHistory"
	maxTextHistory  = 50
)

// textHistoryEntry is one printed text label and the settings it used.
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
	PrintedAt     time.Time `json:"printedAt"`
}

// sameLabel reports whether two entries would print the same label.
func (e textHistoryEntry) sameLabel(o textHistoryEntry) bool {
	e.PrintedAt, o.PrintedAt = time.Time{}, time.Time{}
	return e == o
}

// addToHistory puts e first, dropping an older identical entry and
// keeping at most maxTextHistory entries.
func addToHistory(list []textHistoryEntry, e textHistoryEntry) []textHistoryEntry {
	out := []textHistoryEntry{e}
	for _, old := range list {
		if !old.sameLabel(e) && len(out) < maxTextHistory {
			out = append(out, old)
		}
	}
	return out
}

func (a *App) loadTextHistory() []textHistoryEntry {
	var list []textHistoryEntry
	if s := a.fyneApp.Preferences().String(prefTextHistory); s != "" {
		_ = json.Unmarshal([]byte(s), &list) // corrupt data: start empty
	}
	return list
}

func (a *App) saveTextHistory(list []textHistoryEntry) {
	b, err := json.Marshal(list)
	if err != nil {
		return
	}
	a.fyneApp.Preferences().SetString(prefTextHistory, string(b))
}

// recordTextPrint adds a successfully printed text label to the history.
func (a *App) recordTextPrint(e textHistoryEntry) {
	e.PrintedAt = time.Now()
	a.saveTextHistory(addToHistory(a.loadTextHistory(), e))
}

// historyTitle is the list row text: the first line of the label text.
func historyTitle(e textHistoryEntry) string {
	first, _, more := strings.Cut(strings.TrimSpace(e.Text), "\n")
	if more {
		first += " …"
	}
	return first
}

func historyDetail(e textHistoryEntry) string {
	return fmt.Sprintf("%s · %s · %s", e.LabelSize, e.Orientation, e.PrintedAt.Local().Format("2 Jan 2006, 15:04"))
}

// showTextHistory opens the history list. Tapping an entry loads it into
// the Text tab via a.applyTextEntry; the bin icon removes it.
func (a *App) showTextHistory() {
	list := a.loadTextHistory()
	var d dialog.Dialog

	empty := widget.NewLabel("No text labels printed yet. Labels you print from the Text tab appear here.")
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
			texts.Objects[0].(*widget.Label).SetText(historyTitle(list[i]))
			texts.Objects[1].(*widget.Label).SetText(historyDetail(list[i]))
			row.Objects[1].(*widget.Button).OnTapped = func() {
				list = append(list[:i:i], list[i+1:]...)
				a.saveTextHistory(list)
				lst.UnselectAll()
				lst.Refresh()
				if len(list) == 0 {
					empty.Show()
				}
			}
		},
	)
	lst.OnSelected = func(i widget.ListItemID) {
		e := list[i]
		d.Hide()
		a.applyTextEntry(e)
		a.statusLabel.SetText("Loaded from history: " + historyTitle(e))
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
