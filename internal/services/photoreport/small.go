package photoreport

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // the photos may be PNG
)

const (
	smallSide = 360
	// maxPixels is the largest photo made small (a phone gives up to 50 megapixels, the site sends about 2).
	maxPixels = 60_000_000
)

// smaller makes a JPEG with the longer side of 360 pixels out of a photo; a photo already small or not known to the decoders
// (WebP) is left as it is.
func smaller(content []byte) ([]byte, bool) {
	config, _, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil || max(config.Width, config.Height) <= smallSide || config.Width*config.Height > maxPixels {
		return nil, false
	}
	src, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return nil, false
	}
	b := src.Bounds()
	side := max(b.Dx(), b.Dy())
	w, h := max(1, b.Dx()*smallSide/side), max(1, b.Dy()*smallSide/side)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	// A pixel is the middle color of up to 4×4 points of its square.
	const points = 4
	for y := range h {
		for x := range w {
			var red, green, blue uint32
			for i := range points * points {
				px := b.Min.X + (x*points+i%points)*b.Dx()/(w*points)
				py := b.Min.Y + (y*points+i/points)*b.Dy()/(h*points)
				r, g, bl, _ := src.At(px, py).RGBA()
				red, green, blue = red+r>>8, green+g>>8, blue+bl>>8
			}
			n := uint32(points * points)
			out.SetRGBA(x, y, color.RGBA{R: uint8(red / n), G: uint8(green / n), B: uint8(blue / n), A: 255})
		}
	}
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, out, &jpeg.Options{Quality: 78}); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}
