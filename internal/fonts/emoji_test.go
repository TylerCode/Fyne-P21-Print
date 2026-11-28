package fonts

import (
	"image"
	"image/draw"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

func TestEmojiFontLoads(t *testing.T) {
	if loadEmoji() == nil {
		t.Fatal("embedded Noto Emoji failed to load")
	}
	for _, r := range []rune{'🏠', '⚡', '❄', '🔧', '📦'} {
		if !hasEmojiGlyph(r) {
			t.Errorf("no emoji glyph for %U", r)
		}
	}
}

// inkWidth draws s and returns the number of columns containing ink.
func inkWidth(t *testing.T, s string) int {
	f, err := Face(Regular, 24, 203)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img := image.NewGray(image.Rect(0, 0, 600, 120))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	d := font.Drawer{Dst: img, Src: image.Black, Face: f, Dot: fixed.P(5, 90)}
	d.DrawString(s)
	cols := 0
	for x := 0; x < 600; x++ {
		for y := 0; y < 120; y++ {
			if img.GrayAt(x, y).Y < 128 {
				cols++
				break
			}
		}
	}
	return cols
}

func TestMixedFaceDrawsEmoji(t *testing.T) {
	if inkWidth(t, "🏠") == 0 {
		t.Error("emoji drew no ink")
	}
	// Text glyphs still come from the text font.
	if inkWidth(t, "A") == 0 {
		t.Error("text drew no ink")
	}
}

func TestModifiersAreInvisible(t *testing.T) {
	// "❄️" is snowflake + variation selector; the selector must add nothing.
	plain, withVS := inkWidth(t, "❄"), inkWidth(t, "❄️")
	if plain == 0 || plain != withVS {
		t.Errorf("snowflake ink %d, with selector %d", plain, withVS)
	}
	f, _ := Face(Regular, 24, 203)
	if adv, ok := f.GlyphAdvance(0xFE0F); !ok || adv != 0 {
		t.Errorf("variation selector advance = %v, %v; want 0, true", adv, ok)
	}
}
