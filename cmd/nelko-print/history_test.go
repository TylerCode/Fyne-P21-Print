package main

import (
	"fmt"
	"testing"
	"time"
)

func TestAddToHistoryNewestFirstAndDeduped(t *testing.T) {
	a := textHistoryEntry{Text: "Kitchen", LabelSize: "14x40mm", PrintedAt: time.Unix(1, 0)}
	b := textHistoryEntry{Text: "Garage", LabelSize: "14x40mm", PrintedAt: time.Unix(2, 0)}
	list := addToHistory(nil, a)
	list = addToHistory(list, b)
	// Reprinting a moves it to the top instead of duplicating it.
	a2 := a
	a2.PrintedAt = time.Unix(3, 0)
	list = addToHistory(list, a2)
	if len(list) != 2 || list[0].Text != "Kitchen" || list[1].Text != "Garage" {
		t.Fatalf("got %+v", list)
	}
	// Same text with different settings is a different label.
	c := a
	c.PaddingMM = 2
	if list = addToHistory(list, c); len(list) != 3 {
		t.Fatalf("different settings deduped: %+v", list)
	}
}

func TestAddToHistoryCapped(t *testing.T) {
	var list []textHistoryEntry
	for i := 0; i < maxTextHistory+10; i++ {
		list = addToHistory(list, textHistoryEntry{Text: fmt.Sprint(i)})
	}
	if len(list) != maxTextHistory || list[0].Text != fmt.Sprint(maxTextHistory+9) {
		t.Fatalf("len=%d first=%q", len(list), list[0].Text)
	}
}

func TestHistoryTitle(t *testing.T) {
	if got := historyTitle(textHistoryEntry{Text: "  Line one\nLine two"}); got != "Line one …" {
		t.Errorf("got %q", got)
	}
}
