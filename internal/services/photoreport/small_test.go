package photoreport

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestSmallerPhoto(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1600, 1200))
	for y := range 1200 {
		for x := range 1600 {
			src.SetRGBA(x, y, color.RGBA{R: 200, G: uint8(x / 8), B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, nil); err != nil {
		t.Fatal(err)
	}
	small, ok := smaller(buf.Bytes())
	if !ok {
		t.Fatal("the photo is not made small")
	}
	got, err := jpeg.Decode(bytes.NewReader(small))
	if err != nil || got.Bounds().Dx() != 360 || got.Bounds().Dy() != 270 {
		t.Fatalf("the size %v %v", got.Bounds(), err)
	}
	if r, _, b, _ := got.At(180, 135).RGBA(); r>>8 < 185 || r>>8 > 215 || b>>8 > 60 {
		t.Fatalf("the color %d %d", r>>8, b>>8)
	}
	if _, ok = smaller(small); ok {
		t.Fatal("a small photo is made small again")
	}
	if _, ok = smaller([]byte("not a photo")); ok {
		t.Fatal("not a photo")
	}
}
