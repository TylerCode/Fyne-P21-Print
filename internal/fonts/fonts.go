// Package fonts provides the bundled label fonts. They are embedded in the
// binary (from golang.org/x/image/font/gofont), so a label renders the same
// on every computer. Ported from allan-stampe/nelko-p21-ask-edition, with
// parsed fonts cached instead of parsed on every render.
package fonts

import (
	"sync"

	"github.com/golang/freetype/truetype"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

// Font names as shown in the UI and stored in saved labels and history.
const (
	Regular = "Regular"
	Bold    = "Bold"
	Mono    = "Mono"
)

// Names lists the fonts in UI order; the first is the default.
var Names = []string{Regular, Bold, Mono}

var (
	mu     sync.Mutex
	parsed = map[string]*truetype.Font{}
)

// Get returns the named font, falling back to Regular for unknown or empty
// names (e.g. labels saved before fonts were selectable).
func Get(name string) (*truetype.Font, error) {
	data := goregular.TTF
	switch name {
	case Bold:
		data = gobold.TTF
	case Mono:
		data = gomono.TTF
	default:
		name = Regular
	}
	mu.Lock()
	defer mu.Unlock()
	if f, ok := parsed[name]; ok {
		return f, nil
	}
	f, err := truetype.Parse(data)
	if err != nil {
		return nil, err
	}
	parsed[name] = f
	return f, nil
}
