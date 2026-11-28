package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"

	_ "github.com/gen2brain/avif" // pure Go (WASM), no cgo: builds everywhere
	_ "github.com/gen2brain/heic"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// ImageExts are the file extensions Decode reads, for open dialogs.
var ImageExts = []string{
	"png", "jpg", "jpeg", "gif", "bmp", "webp",
	"avif", "heic", "heif", "tif", "tiff", "svg",
}

// svgLongSide is the pixel size of an SVG's longer side once drawn: a little
// more than the longest label (532 dots), so it prints sharp at any size.
const svgLongSide = 600

// Decode reads any image format the app supports: the raster formats
// registered with the image package, plus SVG, which is drawn to pixels.
func Decode(r io.Reader) (image.Image, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err == nil {
		return img, nil
	}
	if !errors.Is(err, image.ErrFormat) {
		return nil, err
	}
	if looksLikeSVG(data) {
		return decodeSVG(data)
	}
	return nil, fmt.Errorf("unsupported image format (supported: PNG, JPEG, GIF, BMP, WebP, AVIF, HEIC, TIFF, SVG)")
}

func looksLikeSVG(data []byte) bool {
	head := data
	if len(head) > 4096 {
		head = head[:4096]
	}
	return bytes.Contains(bytes.ToLower(head), []byte("<svg"))
}

func decodeSVG(data []byte) (image.Image, error) {
	icon, err := oksvg.ReadIconStream(bytes.NewReader(data), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("svg: %w", err)
	}
	vw, vh := icon.ViewBox.W, icon.ViewBox.H
	if vw <= 0 || vh <= 0 {
		vw, vh = svgLongSide, svgLongSide
	}
	s := svgLongSide / max(vw, vh)
	w, h := max(1, int(vw*s+0.5)), max(1, int(vh*s+0.5))
	icon.SetTarget(0, 0, float64(w), float64(h))
	img := image.NewRGBA(image.Rect(0, 0, w, h)) // transparent: prints as paper
	icon.Draw(rasterx.NewDasher(w, h, rasterx.NewScannerGV(w, h, img, img.Bounds())), 1)
	return img, nil
}
