package library

import (
	"testing"

	"nelko-print/internal/tspl"
)

func TestPutFindRenameDelete(t *testing.T) {
	var l Library
	if err := l.Put(Item{Name: " Kitchen ", Kind: KindText, Text: &TextLabel{Text: "Kitchen"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Find("kitchen"); !ok {
		t.Fatal("Find should be case-insensitive and trim names")
	}
	// Saving under an existing name replaces it.
	_ = l.Put(Item{Name: "KITCHEN", Kind: KindText, Text: &TextLabel{Text: "New"}})
	if len(l.Items) != 1 || l.Items[0].Text.Text != "New" {
		t.Fatalf("Put did not replace: %+v", l.Items)
	}
	_ = l.Put(Item{Name: "Garage", Kind: KindText, Text: &TextLabel{}})
	if err := l.Rename("Garage", "kitchen"); err == nil {
		t.Error("rename onto an existing name should fail")
	}
	if err := l.Rename("Garage", "Attic"); err != nil {
		t.Fatal(err)
	}
	if l.Items[0].Name != "Attic" { // sorted by name
		t.Errorf("not sorted: %s", l.Items[0].Name)
	}
	if err := l.Delete("attic"); err != nil || len(l.Items) != 1 {
		t.Fatalf("delete: %v, %d items", err, len(l.Items))
	}
	if err := l.Put(Item{Name: "  "}); err == nil {
		t.Error("empty name should be refused")
	}
}

func TestRoundTripAndStartersRender(t *testing.T) {
	l := Starters()
	data, err := l.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(data)
	if err != nil || len(got.Items) != len(l.Items) {
		t.Fatalf("round trip: %v, %d items", err, len(got.Items))
	}
	for _, it := range got.Items {
		size := it.Size(tspl.Label14x40)
		img, err := it.Render(size, "Hello World!")
		if err != nil {
			t.Fatalf("%s: %v", it.Name, err)
		}
		if b := img.Bounds(); b.Dx() != size.PixelW || b.Dy() != size.PixelH {
			t.Errorf("%s: rendered %v, want %dx%d", it.Name, b, size.PixelW, size.PixelH)
		}
	}
	if empty, err := Parse(""); err != nil || len(empty.Items) != 0 {
		t.Error("empty data should give an empty library")
	}
}
