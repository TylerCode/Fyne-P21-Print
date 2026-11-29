package tspl

import (
	"bytes"
	"fmt"
	"testing"
)

// The bitmap is followed by bitmapPadRows blank rows, so the label's last
// row is never the BITMAP's last row (the P21 prints that one thin and
// broken).
func TestBuildPrintJobPadsBitmap(t *testing.T) {
	size := Label14x40
	wb := size.PixelW / 8
	bitmap := bytes.Repeat([]byte{0x00}, wb*size.PixelH) // all black
	job := BuildPrintJob(size, 10, bitmap, 1)

	header := fmt.Sprintf("BITMAP 0,0,%d,%d,1,", wb, size.PixelH+bitmapPadRows)
	i := bytes.Index(job, []byte(header))
	if i < 0 {
		t.Fatalf("missing %q in job", header)
	}
	data := job[i+len(header):]
	if len(data) < wb*(size.PixelH+bitmapPadRows) {
		t.Fatal("bitmap data too short")
	}
	if !bytes.Equal(data[:len(bitmap)], bitmap) {
		t.Error("label bitmap changed")
	}
	pad := data[len(bitmap) : len(bitmap)+wb*bitmapPadRows]
	if !bytes.Equal(pad, bytes.Repeat([]byte{0xFF}, len(pad))) {
		t.Error("padding rows are not blank (0xFF)")
	}
	if len(bitmap) != wb*size.PixelH {
		t.Error("caller's bitmap was modified")
	}
}
