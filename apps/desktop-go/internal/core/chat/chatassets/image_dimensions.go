package chatassets

import (
	"bytes"
	"image"
)

// ImageDimensions validates a supported image header without decoding its full
// pixel buffer. WebP uses the same bounded RIFF parser as the asset catalog.
func ImageDimensions(b []byte) (int, int, bool) {
	if w, h, ok := webpSize(b); ok {
		return w, h, true
	}
	c, _, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || c.Width <= 0 || c.Height <= 0 {
		return 0, 0, false
	}
	return c.Width, c.Height, true
}
