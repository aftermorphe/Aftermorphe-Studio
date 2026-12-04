package httpapi

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestShrinkJPEG(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1600, 2000))
	for y := 0; y < 2000; y++ {
		for x := 0; x < 1600; x++ {
			src.Set(x, y, color.RGBA{200, 100, 50, 255})
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, src, nil)
	out := shrinkJPEG(buf.Bytes(), 640)
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 512 || b.Dy() != 640 {
		t.Fatalf("want 512x640, got %v", b)
	}
	if got := shrinkJPEG([]byte("not an image"), 640); string(got) != "not an image" {
		t.Fatal("undecodable data should pass through")
	}
}
