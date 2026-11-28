package main

import (
	_ "unsafe" // for go:linkname

	"fyne.io/fyne/v2"
	_ "fyne.io/fyne/v2/theme" // declares the emoji font variable below

	"nelko-print/internal/fonts"
)

// fyneEmojiFont is Fyne's built-in emoji fallback font for its own widgets
// (fyne.io/fyne/v2/theme.emoji). Fyne 2.4 bundles EmojiOne, which lacks
// newer emoji (e.g. 🥳), so text fields showed "?". It has no public setter,
// hence the linkname. The Makefile builds with -tags no_emoji, which leaves
// EmojiOne out of the binary (the variable then starts nil).
//
//go:linkname fyneEmojiFont fyne.io/fyne/v2/theme.emoji
var fyneEmojiFont fyne.Resource

// useNotoEmojiInUI makes Fyne's widgets draw emoji with the bundled Noto
// Emoji, the same font labels print with. Call before any text is drawn.
func useNotoEmojiInUI() {
	if data := fonts.NotoEmojiTTF(); data != nil {
		fyneEmojiFont = fyne.NewStaticResource("NotoEmoji.ttf", data)
	}
}
