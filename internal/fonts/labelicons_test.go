package fonts

import "testing"

// The label-icon picker (cmd/nelko-print/emojipicker.go) only offers emoji
// that render; keep this list in sync with labelIcons there.
func TestLabelIconsHaveGlyphs(t *testing.T) {
	for _, r := range "🏠🍳🛁🛏🚗🌱🎁🏷🔧🔨🪛🔩🧰✂📎🖊📦🗑🧊❄🔥💧⚡🔌🔋💡⚠✅❌⭐❤📅" {
		if !hasEmojiGlyph(r) {
			t.Errorf("Noto Emoji has no glyph for %c (%U)", r, r)
		}
	}
}
