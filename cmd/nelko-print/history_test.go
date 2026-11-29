package main

import (
	"fmt"
	"testing"
	"time"

	"nelko-print/internal/library"
)

func textItem(s string) library.Item {
	return library.Item{Kind: library.KindText, LabelSize: "14x40mm", Text: &library.TextLabel{Text: s}}
}

func TestAddToHistoryNewestFirstAndDeduped(t *testing.T) {
	a, b := textItem("Kitchen"), textItem("Garage")
	a.SavedAt, b.SavedAt = time.Unix(1, 0), time.Unix(2, 0)
	list := addToHistory(nil, a)
	list = addToHistory(list, b)
	// Reprinting a moves it to the top instead of duplicating it.
	a2 := a
	a2.SavedAt = time.Unix(3, 0)
	list = addToHistory(list, a2)
	if len(list) != 2 || list[0].Title() != "Kitchen" || list[1].Title() != "Garage" {
		t.Fatalf("got %+v", list)
	}
	// Same text with different settings, or another kind, is a new label.
	c := textItem("Kitchen")
	c.Text.PaddingMM = 2
	cable := library.Item{Kind: library.KindCable, LabelSize: "14x40mm", Cable: &library.CableLabel{Text: "Kitchen", DiameterMM: 4}}
	if list = addToHistory(addToHistory(list, c), cable); len(list) != 4 {
		t.Fatalf("different labels deduped: %d entries", len(list))
	}
}

func TestAddToHistoryCapped(t *testing.T) {
	var list []library.Item
	for i := 0; i < maxHistory+10; i++ {
		list = addToHistory(list, textItem(fmt.Sprint(i)))
	}
	if len(list) != maxHistory || list[0].Title() != fmt.Sprint(maxHistory+9) {
		t.Fatalf("len=%d first=%q", len(list), list[0].Title())
	}
}

// Old Text-tab history entries convert to library items losslessly.
func TestTextEntryConversion(t *testing.T) {
	e := textHistoryEntry{Text: "Shelf", LabelSize: "14x50mm", Orientation: "Vertical", FontName: "Bold",
		FitText: false, FontSize: 18, Invert: true, WordBreakOnly: true, PaddingMM: 1.5}
	back := entryFromTextLabel(textLabelFromEntry(e), e.LabelSize)
	if back != e {
		t.Fatalf("round trip changed the entry:\n%+v\n%+v", e, back)
	}
}
