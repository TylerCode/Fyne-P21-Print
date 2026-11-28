package imaging

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestCableWrapRepeatsAroundCable(t *testing.T) {
	img, info, err := RenderCableLabel(CableLabel{Text: "NAS", Mode: CableWrap, DiameterMM: 5, LabelLenMM: 40}, 96, 284)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 96 || b.Dy() != 284 {
		t.Fatalf("size %v", b)
	}
	// 5 mm cable: 15.7 mm around, 3 copies -> 5.3 mm pitch (whole dots) -> 6 copies on 35.5 mm.
	if !strings.Contains(info, "5.3 mm") {
		t.Errorf("info %q", info)
	}
}

func TestCableFlagTooThick(t *testing.T) {
	if _, _, err := RenderCableLabel(CableLabel{Text: "x", Mode: CableFlag, DiameterMM: 12, LabelLenMM: 40}, 96, 284); err == nil {
		t.Error("12 mm cable on a 40 mm label cannot leave two 6 mm flags")
	}
	if _, _, err := RenderCableLabel(CableLabel{Text: "x", Mode: CableFlag, DiameterMM: 5, LabelLenMM: 40}, 96, 284); err != nil {
		t.Error(err)
	}
}

// On a 40 mm label, a 6 mm cable leaves 8 mm of printable tab: too short for
// "Wohnzimmer" along the label, so the text turns across the tape, where it
// fits whole and larger.
func TestCableFlagTurnsTextWhenRoomier(t *testing.T) {
	const text = "Wohnzimmer rechts (2)"
	if got := AutoOrientation(text, 96, 65, TextOptions{WordBreakOnly: true}); got != Horizontal {
		t.Errorf("orientation %v, want Horizontal (across)", got)
	}
	_, info, err := RenderCableLabel(CableLabel{Text: text, Mode: CableFlag, DiameterMM: 6, LabelLenMM: 40}, 96, 284)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(info, "across") {
		t.Errorf("info %q should say the text runs across", info)
	}
	// A long tab keeps the usual direction along the label.
	if got := AutoOrientation("Hi", 96, 400, TextOptions{WordBreakOnly: true}); got != Vertical {
		t.Errorf("long tab: orientation %v, want Vertical (along)", got)
	}
}

// A chosen direction overrides auto-rotate, for flags and wraps alike.
func TestCableTextDirection(t *testing.T) {
	auto := func() Orientation { return Horizontal }
	if got := CableTextAlong.orientation(auto); got != Vertical {
		t.Errorf("along: %v, want Vertical (imaging runs Vertical along the label)", got)
	}
	if got := CableTextAcross.orientation(func() Orientation { return Vertical }); got != Horizontal {
		t.Errorf("across: %v, want Horizontal", got)
	}
	if got := CableTextAuto.orientation(auto); got != Horizontal {
		t.Errorf("auto: %v, want what auto picks", got)
	}
	// Forced along on the tight flag: no "across" note in the summary.
	_, info, err := RenderCableLabel(CableLabel{Text: "Wohnzimmer rechts (2)", Mode: CableFlag, DiameterMM: 6,
		LabelLenMM: 40, TextDir: CableTextAlong}, 96, 284)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(info, "across") {
		t.Errorf("info %q mentions across, but along was chosen", info)
	}
}

// Text along a wrap label on a thin cable used to get a third of the
// circumference per copy, which split words between letters.
func TestCableWrapAlongKeepsWholeWords(t *testing.T) {
	_, info, err := RenderCableLabel(CableLabel{Text: "Kitchen light", Mode: CableWrap,
		DiameterMM: 3, LabelLenMM: 40, TextDir: CableTextAlong}, 96, 284)
	if err != nil {
		t.Fatal(err)
	}
	var pitchMM float64
	if i := strings.Index(info, "repeats every "); i < 0 {
		t.Fatalf("no repeat in %q", info)
	} else if _, err := fmt.Sscanf(info[i:], "repeats every %f mm", &pitchMM); err != nil {
		t.Fatalf("%q: %v", info, err)
	}
	pitch := int(math.Round(pitchMM * dotsPerMM))
	whole, size := textFit("Kitchen light", 96, pitch, TextOptions{Orientation: Vertical, WordBreakOnly: true})
	if !whole || size < minWrapFontPt {
		t.Errorf("repeat of %.1f mm: whole words %v at %.1f pt", pitchMM, whole, size)
	}
}

// A chosen font size lengthens a wrap label's repeats instead of
// squeezing the text, and says when the text can't fit at all.
func TestCableWrapFontSize(t *testing.T) {
	render := func(size float64) string {
		_, info, err := RenderCableLabel(CableLabel{Text: "TB4 USB-Dock\nMonitor rechts", Mode: CableWrap,
			DiameterMM: 4, LabelLenMM: 40, FontSize: size}, 96, 284)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	if info := render(0); !strings.Contains(info, "repeats every 4.1 mm") {
		t.Errorf("fitted: %q", info)
	}
	if info := render(9); strings.Contains(info, "repeats every 4.1 mm") || strings.Contains(info, "too large") {
		t.Errorf("9 pt should lengthen the repeat and fit: %q", info)
	}
	if info := render(30); !strings.Contains(info, "too large") {
		t.Errorf("30 pt should be reported as too large: %q", info)
	}
}

// The Cable tab shows the fitted size on its font slider.
func TestCableLabelReportsFontSize(t *testing.T) {
	c := CableLabel{Text: "TB4 USB-Dock\nMonitor rechts", Mode: CableWrap, DiameterMM: 4, LabelLenMM: 40}
	_, l, err := RenderCableLayout(c, 96, 284)
	fitted := l.FontPt
	if err != nil || fitted < minFontSize || fitted > 12 {
		t.Fatalf("fitted size %v, %v", fitted, err)
	}
	c.FontSize = 7.25
	if _, l, _ := RenderCableLayout(c, 96, 284); l.FontPt != 7.25 {
		t.Errorf("chosen size reported as %v", l.FontPt)
	}
	if img, _, err := RenderCableLabel(CableLabel{Text: "x"}, 96, 284); err == nil || img != nil {
		t.Errorf("no diameter: img %v, err %v", img, err)
	}
}

// Configurations that can't work on the cable say so.
func TestCableWrapWarnings(t *testing.T) {
	two := "TB4 USB-Dock\nMonitor rechts"
	for _, tc := range []struct {
		c    CableLabel
		want string // "" = no warning
	}{
		{CableLabel{Text: two, DiameterMM: 4}, ""},
		{CableLabel{Text: two, DiameterMM: 4, FontSize: 3}, ""},
		{CableLabel{Text: two, DiameterMM: 4, FontSize: 7.2}, "turn the cable to read it"},
		{CableLabel{Text: two, DiameterMM: 4, FontSize: 30}, "too large"},
		{CableLabel{Text: two, DiameterMM: 15}, "can't close"},
		{CableLabel{Text: "Kitchen light", DiameterMM: 3, TextDir: CableTextAlong}, "turn the cable to read it"},
	} {
		tc.c.Mode, tc.c.LabelLenMM = CableWrap, 40
		_, l, err := RenderCableLayout(tc.c, 96, 284)
		if err != nil {
			t.Fatal(err)
		}
		if tc.want == "" && l.Warning != "" || !strings.Contains(l.Warning, tc.want) {
			t.Errorf("%+v: warning %q, want %q", tc.c, l.Warning, tc.want)
		}
	}
}

func TestFitFontSizeTenths(t *testing.T) {
	for _, h := range []int{20, 33, 57, 96} {
		s := FitFontSize("", "TB4 USB-Dock", 284, h, true)
		if s < minFontSize || math.Abs(s*10-math.Round(s*10)) > 1e-9 {
			t.Errorf("height %d: size %v is not a whole tenth >= %v", h, s, minFontSize)
		}
	}
}
