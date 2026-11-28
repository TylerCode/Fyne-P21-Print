package fonts

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"image"
	"io"
	"sync"

	"github.com/golang/freetype/truetype"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Noto Emoji is Google's black-and-white emoji font (SIL Open Font License,
// see NotoEmoji-OFL.txt), which suits a thermal printer. It is stored
// gzip-compressed (2.0 MB -> 1.2 MB) and unpacked once, on first use.
// The font file comes from xXJohnConstantinexX/Fyne-P21-Print.
//
//go:embed NotoEmoji.ttf.gz
var notoEmojiGz []byte

var (
	emojiOnce sync.Once
	emojiData []byte // unpacked TTF
	emojiFont *sfnt.Font
	emojiMu   sync.Mutex // guards emojiBuf (sfnt.Buffer is not concurrency safe)
	emojiBuf  sfnt.Buffer
)

func loadEmoji() *sfnt.Font {
	emojiOnce.Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(notoEmojiGz))
		if err != nil {
			return
		}
		data, err := io.ReadAll(zr)
		if err != nil {
			return
		}
		emojiData = data
		emojiFont, _ = opentype.Parse(data) // nil on error: text renders without emoji
	})
	return emojiFont
}

// NotoEmojiTTF returns the unpacked Noto Emoji font file, or nil if it
// could not be loaded. The app also uses it for emoji in Fyne's own text
// fields (see cmd/nelko-print/fyneemoji.go).
func NotoEmojiTTF() []byte {
	loadEmoji()
	return emojiData
}

func hasEmojiGlyph(r rune) bool {
	f := loadEmoji()
	if f == nil {
		return false
	}
	emojiMu.Lock()
	defer emojiMu.Unlock()
	i, err := f.GlyphIndex(&emojiBuf, r)
	return err == nil && i != 0
}

// invisible reports characters that only modify an emoji: variation
// selectors, the zero-width joiner, skin tones and tag characters. Without
// text shaping they can't combine with their emoji, so they are skipped
// instead of drawn as boxes (the base emoji still shows).
func invisible(r rune) bool {
	switch {
	case r == 0xFE0E || r == 0xFE0F || r == 0x200D:
		return true
	case r >= 0x1F3FB && r <= 0x1F3FF: // skin tones
		return true
	case r >= 0xE0020 && r <= 0xE007F: // tags (subdivision flags)
		return true
	}
	return false
}

// Face returns a face for the named label font that falls back to Noto
// Emoji for characters the font lacks, so emoji can be mixed into label
// text. size is in points at dpi.
func Face(name string, size, dpi float64) (font.Face, error) {
	tf, err := Get(name)
	if err != nil {
		return nil, err
	}
	m := &mixedFace{
		textFont: tf,
		text:     truetype.NewFace(tf, &truetype.Options{Size: size, DPI: dpi, Hinting: font.HintingFull}),
	}
	if ef := loadEmoji(); ef != nil {
		if e, err := opentype.NewFace(ef, &opentype.FaceOptions{Size: size, DPI: dpi, Hinting: font.HintingNone}); err == nil {
			m.emoji = e
		}
	}
	return m, nil
}

// mixedFace draws each character with the text font if it has a glyph for
// it, otherwise with the emoji font. Line metrics come from the text font,
// so line spacing is unchanged by emoji.
type mixedFace struct {
	textFont *truetype.Font
	text     font.Face
	emoji    font.Face // nil if the emoji font failed to load
}

// pick returns the face for r, or nil for an invisible modifier.
func (m *mixedFace) pick(r rune) font.Face {
	if invisible(r) {
		return nil
	}
	if m.textFont.Index(r) != 0 || m.emoji == nil || !hasEmojiGlyph(r) {
		return m.text // also draws the "missing" box for unknown characters
	}
	return m.emoji
}

func (m *mixedFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	f := m.pick(r)
	if f == nil {
		return image.Rectangle{}, nil, image.Point{}, 0, false // skipped by font.Drawer
	}
	return f.Glyph(dot, r)
}

func (m *mixedFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	f := m.pick(r)
	if f == nil {
		return fixed.Rectangle26_6{}, 0, false
	}
	return f.GlyphBounds(r)
}

func (m *mixedFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	f := m.pick(r)
	if f == nil {
		return 0, true // zero width
	}
	return f.GlyphAdvance(r)
}

func (m *mixedFace) Kern(r0, r1 rune) fixed.Int26_6 {
	if m.pick(r0) == m.text && m.pick(r1) == m.text {
		return m.text.Kern(r0, r1)
	}
	return 0
}

func (m *mixedFace) Metrics() font.Metrics { return m.text.Metrics() }

func (m *mixedFace) Close() error {
	if m.emoji != nil {
		m.emoji.Close()
	}
	return m.text.Close()
}
