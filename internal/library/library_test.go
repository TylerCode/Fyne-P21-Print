package library

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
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

func TestImageAndCableItemsRender(t *testing.T) {
	size := tspl.Label14x40
	src := image.NewGray(image.Rect(0, 0, 96, 284))
	for y := 100; y < 180; y++ {
		for x := 20; x < 76; x++ {
			src.SetGray(x, y, color.Gray{0})
		}
	}
	il, err := NewImageLabel(src, size, 128, false, false)
	if err != nil {
		t.Fatal(err)
	}
	items := []Item{
		{Name: "pic", Kind: KindImage, Image: il},
		{Name: "usb", Kind: KindCable, Cable: &CableLabel{Text: "USB-C", DiameterMM: 4}},
	}
	for _, it := range items {
		img, err := it.Render(size, "")
		if err != nil {
			t.Fatalf("%s: %v", it.Name, err)
		}
		if b := img.Bounds(); b.Dx() != size.PixelW || b.Dy() != size.PixelH {
			t.Errorf("%s: %v", it.Name, b)
		}
	}
	if items[1].Title() != "USB-C" || items[0].Title() != "Image" {
		t.Errorf("titles: %q %q", items[1].Title(), items[0].Title())
	}
	a := Item{Name: "x", Kind: KindText, Text: &TextLabel{Text: "Hi"}}
	b := a
	b.Name = "y"
	if !SameLabel(a, b) {
		t.Error("same content with different names should be the same label")
	}
	b.Text = &TextLabel{Text: "Ho"}
	if SameLabel(a, b) {
		t.Error("different text should differ")
	}
}

// An auto-rotated picture is stored as loaded and turned when printed; one
// saved as "Original" prints as stored.
func TestImageItemKeepsOrientation(t *testing.T) {
	size := tspl.Label14x40
	landscape := image.NewGray(image.Rect(0, 0, 568, 192)) // twice the label, turned
	for _, auto := range []bool{true, false} {
		il, err := NewImageLabel(landscape, size, 128, false, auto)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := png.Decode(bytes.NewReader(il.PNG))
		if err != nil {
			t.Fatal(err)
		}
		b := stored.Bounds()
		if b.Dx() <= b.Dy() {
			t.Errorf("auto=%v: stored %v, want the picture as loaded (landscape)", auto, b)
		}
		if auto && (il.Orientation != AutoRotate || b.Dx() != size.PixelH) {
			t.Errorf("auto: orientation %q, stored %v; want it to fill the label once turned", il.Orientation, b)
		}
		if !auto && il.Orientation != "" {
			t.Errorf("original: orientation %q", il.Orientation)
		}
	}
}

func TestCableFontSizeReachesRenderer(t *testing.T) {
	c := CableLabel{Text: "x", DiameterMM: 4, FontSize: 7.5}
	if got := c.Options(tspl.Label14x40).FontSize; got != 7.5 {
		t.Errorf("FontSize = %v, want 7.5", got)
	}
}
