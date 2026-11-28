package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nelko-print/internal/label"
)

// runTestCLI runs command-line mode against an empty preferences file.
func runTestCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Setenv("NELKO_PRINT_PREFS", filepath.Join(t.TempDir(), "none.json"))
	var out, errOut bytes.Buffer
	code = runCLI(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func readPNG(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func hasInk(img image.Image) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
				return true
			}
		}
	}
	return false
}

func TestCLIIsCLI(t *testing.T) {
	if isCLI(nil) || isCLI([]string{"-psn_0_12345"}) {
		t.Error("no arguments (or only Finder's -psn_) should open the app")
	}
	if !isCLI([]string{"--text", "x"}) {
		t.Error("arguments should start command-line mode")
	}
}

// The example from issue #9, rendered to a file instead of printed.
func TestCLITemplateWithText(t *testing.T) {
	out := filepath.Join(t.TempDir(), "label.png")
	code, _, stderr := runTestCLI(t, "--template", "small", "--text", "Hello World!", "--output", out)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	img := readPNG(t, out)
	if b := img.Bounds(); b.Dx() != 96 || b.Dy() != 284 || !hasInk(img) {
		t.Errorf("label %v, ink %v; want 96x284 with ink", b, hasInk(img))
	}
}

func TestCLITextSizeAndDesign(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "text.png")
	if code, _, e := runTestCLI(t, "--text", "Kitchen", "--font", "bold", "--size", "14x75", "--output", out); code != 0 {
		t.Fatalf("text: %s", e)
	}
	if b := readPNG(t, out).Bounds(); b.Dy() != 532 {
		t.Errorf("--size 14x75 gave %v", b)
	}

	design := filepath.Join(dir, "d.nlbl")
	el := label.NewText("Shelf")
	data, _ := label.MarshalDocument(&label.Document{LabelSize: "14x50mm", Elements: []label.Element{el}})
	os.WriteFile(design, data, 0o644)
	if code, _, e := runTestCLI(t, "--design", design, "--output", out); code != 0 {
		t.Fatalf("design: %s", e)
	}
	if b := readPNG(t, out).Bounds(); b.Dy() != 355 { // the design's own size
		t.Errorf("design size not used: %v", b)
	}
}

func TestCLIErrors(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--template", "nope", "--output", "x.png"}, 1, "no saved label named"},
		{[]string{"--template", "small", "--image", "a.png"}, 1, "only one of"},
		{[]string{"--copies", "2"}, 1, "nothing to print"},
		{[]string{"--text", "x", "--size", "99x99", "--output", "x.png"}, 1, "unknown label size"},
		{[]string{"--text", "x", "--font", "Comic", "--output", "x.png"}, 1, "unknown font"},
		{[]string{"--image", "a.png", "--text", "x", "--output", "x.png"}, 1, "--text works alone"},
		{[]string{"--design", "a.nlbl", "--text", "x", "--output", "x.png"}, 1, "--text works alone"},
		{[]string{"--text", "x", "--density", "16"}, 2, "--density must be from 0 to 15"},
		{[]string{"Hello"}, 2, "unexpected argument"},
		{[]string{"--bogus"}, 2, "flag provided but not defined"},
	} {
		code, _, stderr := runTestCLI(t, tc.args...)
		if code != tc.code || !strings.Contains(stderr, tc.want) {
			t.Errorf("%v: exit %d, stderr %q; want exit %d containing %q", tc.args, code, stderr, tc.code, tc.want)
		}
	}
}

func TestCLIListTemplatesAndVersion(t *testing.T) {
	code, out, _ := runTestCLI(t, "--list-templates")
	if code != 0 || !strings.Contains(out, "small") || !strings.Contains(out, "name and QR") {
		t.Errorf("list-templates: exit %d, %q", code, out)
	}
	if code, out, _ := runTestCLI(t, "--version"); code != 0 || !strings.Contains(out, AppVersion) {
		t.Errorf("version: exit %d, %q", code, out)
	}
	if code, _, _ := runTestCLI(t, "--help"); code != 0 {
		t.Errorf("--help should exit 0, got %d", code)
	}
}

func TestParseCopies(t *testing.T) {
	for s, want := range map[string]int{"1": 1, " 5 ": 5, "99": 99} {
		if n, err := parseCopies(s); err != nil || n != want {
			t.Errorf("parseCopies(%q) = %d, %v; want %d", s, n, err, want)
		}
	}
	for _, s := range []string{"0", "-1", "100", "", "two", "1.5"} {
		if _, err := parseCopies(s); err == nil {
			t.Errorf("parseCopies(%q) should be an error", s)
		}
	}
}

func TestCLICopiesLimit(t *testing.T) {
	code, _, stderr := runTestCLI(t, "--text", "x", "--copies", "100")
	if code != 2 || !strings.Contains(stderr, "--copies must be from 1 to 99") {
		t.Errorf("exit %d, %q", code, stderr)
	}
}

func TestCopiesWarningText(t *testing.T) {
	if got, want := copiesWarning(6), "⚠ This will print this label 6 times the same. Are you sure?"; got != want {
		t.Errorf("copiesWarning(6) = %q, want %q", got, want)
	}
}
