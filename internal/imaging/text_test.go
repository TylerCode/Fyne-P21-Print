package imaging

import (
	"image"
	"slices"
	"strings"
	"testing"

	"nelko-print/internal/fonts"
)

// 14x40 label as rendered for text along its length (imaging.Vertical).
const labelW, labelH = 284, 96

// testFont is the font name the auto-fit tests use.
func testFont(t *testing.T) string {
	t.Helper()
	return fonts.Regular
}

// inkBox returns the bounding box of dark pixels.
func inkBox(img image.Image) image.Rectangle {
	var box image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

func TestAutoFitStaysInsideMargins(t *testing.T) {
	for _, text := range []string{
		"A",
		"Random self-tapping screws",
		"fwefwefwefweffwefwe",
		"M3 x 10\nSHCS",
		strings.Repeat("word ", 40),
	} {
		for _, wordOnly := range []bool{true, false} {
			img, err := RenderTextWithOptions(text, labelH, labelW, TextOptions{
				Orientation: Vertical, WordBreakOnly: wordOnly})
			if err != nil {
				t.Fatal(err)
			}
			// Undo the print rotation to check in reading orientation.
			ink := inkBox(rotate90CCW(img))
			inner := image.Rect(textMarginX-1, textMarginY-1, labelW-textMarginX+1, labelH-textMarginY+1)
			if ink.Empty() || !ink.In(inner) {
				t.Errorf("%q wordOnly=%v: ink %v outside %v", text, wordOnly, ink, inner)
			}
		}
	}
}

func TestAutoFitFillsTheLabel(t *testing.T) {
	f := testFont(t)
	// A single short word is limited by the label height, so its ink should
	// use most of it.
	size := FitFontSize(f, "Hi", labelW, labelH, true)
	b := layoutText(f, "Hi", labelW, size, true)
	if b.inkH < (labelH-2*textMarginY)*9/10 {
		t.Errorf("ink height %d at %.2fpt, want most of %d", b.inkH, size, labelH-2*textMarginY)
	}
	// Longer text must come out smaller.
	if long := FitFontSize(f, "Random self-tapping screws", labelW, labelH, true); long >= size {
		t.Errorf("long text %.2fpt not smaller than short %.2fpt", long, size)
	}
}

// Word-only fitting may break after a hyphen ("self-|tapping") but never
// splits a word between letters.
func TestAutoFitDoesNotSplitWordsInWordOnlyMode(t *testing.T) {
	f := testFont(t)
	text := "Random self-tapping screws"
	size := FitFontSize(f, text, labelW, labelH, true)
	b := layoutText(f, text, labelW, size, true)
	whole, _ := breakPieces(text)
	for _, line := range b.lines {
		pieces, _ := breakPieces(line)
		for _, p := range pieces {
			if !slices.Contains(whole, p) {
				t.Errorf("word split between letters: line %q", line)
			}
		}
	}
}

func TestWordOnlyBreaksLongFirstWord(t *testing.T) {
	face, err := fonts.Face(fonts.Regular, 24, textDPI)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range wrapTextWordOnly("Supercalifragilistic word", face, 86) {
		if w := measureString(face, line); w > 86 {
			t.Errorf("line %q is %dpx wide, max 86", line, w)
		}
	}
}

// Side padding keeps ink away from both ends of the reading direction.
func TestRenderTextPaddingX(t *testing.T) {
	const w, h, pad = 284, 96, 24 // landscape label, 3 mm padding
	img, err := RenderTextWithOptions("WIDE TEXT LABEL", w, h, TextOptions{PaddingX: pad})
	if err != nil {
		t.Fatal(err)
	}
	minX, maxX := w, -1
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
			}
		}
	}
	if maxX < 0 {
		t.Fatal("no ink rendered")
	}
	if minX < pad || maxX >= w-pad {
		t.Errorf("ink spans x=%d..%d, want within %d..%d", minX, maxX, pad, w-pad-1)
	}
	// Auto-fit should still use most of the padded width.
	if maxX-minX < (w-2*pad)*3/4 {
		t.Errorf("ink width %d too small for padded width %d", maxX-minX, w-2*pad)
	}
}

func TestRotateToFit(t *testing.T) {
	landscape := image.NewRGBA(image.Rect(10, 20, 310, 120)) // non-zero origin
	got := RotateToFit(landscape, 96, 284)
	if b := got.Bounds(); b.Dx() != 100 || b.Dy() != 300 {
		t.Errorf("landscape on portrait label: got %v, want 100x300", b)
	}
	portrait := image.NewRGBA(image.Rect(0, 0, 100, 300))
	if RotateToFit(portrait, 96, 284) != image.Image(portrait) {
		t.Error("portrait image on portrait label should be unchanged")
	}
	square := image.NewRGBA(image.Rect(0, 0, 50, 50))
	if RotateToFit(square, 96, 284) != image.Image(square) {
		t.Error("square image should be unchanged")
	}
}

// Emoji are measured too: auto-fitted text with emoji stays inside the
// margins, and the emoji adds ink compared with the text alone.
func TestAutoFitWithEmoji(t *testing.T) {
	render := func(s string) image.Rectangle {
		img, err := RenderTextWithOptions(s, labelH, labelW, TextOptions{Orientation: Vertical, WordBreakOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		return inkBox(RotatePreviewForDisplay(img))
	}
	with, without := render("🏠 Kitchen"), render("Kitchen")
	if with.Empty() {
		t.Fatal("no ink")
	}
	if with.Min.X < textMarginX-1 || with.Max.X > labelW-textMarginX+1 {
		t.Errorf("ink %v outside the %dpx margins of a %dpx label", with, textMarginX, labelW)
	}
	if with.Dx() < without.Dx()/2 {
		t.Errorf("emoji label ink %v unexpectedly small vs %v", with, without)
	}
}

// inkSpanX returns the leftmost and rightmost dark columns of img.
func inkSpanX(img image.Image) (minX, maxX int) {
	b := img.Bounds()
	minX, maxX = b.Max.X, -1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
				minX, maxX = min(minX, x), max(maxX, x)
			}
		}
	}
	return minX, maxX
}

// Left and right alignment put short text against the padded edge, so the
// side padding is the gap to that end of the label.
func TestRenderTextAlign(t *testing.T) {
	const w, h, pad = 284, 96, 32 // landscape label, 4 mm padding
	render := func(a TextAlign) (int, int) {
		img, err := RenderTextWithOptions("Hi", w, h, TextOptions{FontSize: 14, PaddingX: pad, Align: a})
		if err != nil {
			t.Fatal(err)
		}
		minX, maxX := inkSpanX(img)
		if maxX < 0 {
			t.Fatal("no ink rendered")
		}
		return minX, maxX
	}
	near := func(got, want int) bool { return got >= want-3 && got <= want+3 }

	if l, _ := render(AlignLeft); !near(l, pad+textMarginX) {
		t.Errorf("left: ink starts at x=%d, want about %d", l, pad+textMarginX)
	}
	if _, r := render(AlignRight); !near(r, w-pad-textMarginX-1) {
		t.Errorf("right: ink ends at x=%d, want about %d", r, w-pad-textMarginX-1)
	}
	if l, r := render(AlignCenter); !near(l, w-1-r) {
		t.Errorf("center: ink spans x=%d..%d, not centered in %d", l, r, w)
	}
}

func TestTextAlignNamed(t *testing.T) {
	for name, want := range map[string]TextAlign{"Left": AlignLeft, "Center": AlignCenter, "Right": AlignRight, "": AlignCenter} {
		if got := TextAlignNamed(name); got != want {
			t.Errorf("TextAlignNamed(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestBreakPieces(t *testing.T) {
	for in, want := range map[string]string{
		"Wohn-zimmer rechts (2)": "Wohn-|zimmer|rechts|(2)",
		"Ein/Aus":                "Ein/|Aus",
		"a--b  -x y-":            "a-|-b|-x|y-",
		"/usr/bin":               "/usr/|bin",
		"":                       "",
	} {
		pieces, _ := breakPieces(in)
		if got := strings.Join(pieces, "|"); got != want {
			t.Errorf("breakPieces(%q) = %q, want %q", in, got, want)
		}
	}
}

// Text breaks after "-" and "/" before it is split between letters, and
// word-only fitting treats the parts as words.
func TestWrapAtDividers(t *testing.T) {
	face, err := fonts.Face(fonts.Regular, 6, textDPI)
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	w := measureString(face, "Wohn-") + 2
	if got := strings.Join(wrapNatural("Wohn-zimmer", face, max(w, measureString(face, "zimmer")+2)), "|"); got != "Wohn-|zimmer" {
		t.Errorf("wrapped to %q, want Wohn-|zimmer", got)
	}
	if got := strings.Join(wrapNatural("Licht Ein/Aus", face, measureString(face, "Licht Ein/")+1), "|"); got != "Licht Ein/|Aus" {
		t.Errorf("wrapped to %q, want Licht Ein/|Aus", got)
	}
	// Fitted in word-only mode, a hyphenated word may break at its hyphen
	// instead of forcing a smaller size than the unhyphenated word needs.
	const cw, ch = 70, 96
	plain := FitFontSize("", "Wohnzimmer", cw, ch, true)
	hyph := FitFontSize("", "Wohn-zimmer", cw, ch, true)
	if hyph <= plain {
		t.Errorf("hyphenated fits at %.2f pt, plain at %.2f pt; hyphen should allow larger", hyph, plain)
	}
}

// Auto-rotate turns a few short lines across a long label, where they fit
// larger, and keeps a long line along it.
func TestAutoOrientation(t *testing.T) {
	const w, h = 96, 284 // 14x40 mm buffer: across the head x along the label
	opts := TextOptions{FontName: fonts.Mono, WordBreakOnly: true, PaddingX: 12}
	if got := AutoOrientation("1\n2\n3 ABC", w, h, opts); got != Horizontal {
		t.Errorf("short lines: %v, want Horizontal (across the label)", got)
	}
	if got := AutoOrientation("Kitchen drawer", w, h, opts); got != Vertical {
		t.Errorf("long line: %v, want Vertical (along the label)", got)
	}
	// Rendering with AutoRotate is the same as rendering in that direction.
	opts.AutoRotate = true
	auto, err := RenderTextWithOptions("1\n2\n3 ABC", w, h, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.AutoRotate, opts.Orientation = false, Horizontal
	fixed, _ := RenderTextWithOptions("1\n2\n3 ABC", w, h, opts)
	if auto.Bounds() != fixed.Bounds() {
		t.Fatalf("auto %v vs fixed %v", auto.Bounds(), fixed.Bounds())
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if auto.At(x, y) != fixed.At(x, y) {
				t.Fatalf("auto-rotated render differs from Horizontal at %d,%d", x, y)
			}
		}
	}
}
