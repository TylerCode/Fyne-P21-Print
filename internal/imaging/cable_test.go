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
	// 5 mm cable: 15.7 mm around, 3 copies -> 5.2 mm pitch -> 6 copies on 35.5 mm.
	if !strings.Contains(info, "5.2 mm") {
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
	if got := flagOrientation(text, "", 96, 65); got != Horizontal {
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
	if got := flagOrientation("Hi", "", 96, 400); got != Vertical {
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
	if i := strings.Index(info, "text every "); i < 0 {
		t.Fatalf("no repeat in %q", info)
	} else if _, err := fmt.Sscanf(info[i:], "text every %f mm", &pitchMM); err != nil {
		t.Fatalf("%q: %v", info, err)
	}
	pitch := int(math.Round(pitchMM * dotsPerMM))
	whole, size := textFit("Kitchen light", 96, pitch, TextOptions{Orientation: Vertical, WordBreakOnly: true})
	if !whole || size < minWrapFontPt {
		t.Errorf("repeat of %.1f mm: whole words %v at %.1f pt", pitchMM, whole, size)
	}
}
