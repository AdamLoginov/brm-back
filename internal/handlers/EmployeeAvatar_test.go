package handlers

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestEmployeeAvatarPreview(t *testing.T) {
	for _, size := range [][4]int{{320, 400, 0, 0}, {480, 360, 0, 0}, {900, 1200, 360, 480}, {1600, 800, 480, 240}} {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, size[0], size[1])), nil); err != nil {
			t.Fatal(err)
		}
		preview := makeAvatar(bytes.NewReader(b.Bytes()))
		if size[2] == 0 {
			if preview.data != nil {
				t.Fatal("small image was re-encoded")
			}
			continue
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(preview.data))
		if err != nil || cfg.Width != size[2] || cfg.Height != size[3] {
			t.Fatalf("%v: %v %v", size, cfg, err)
		}
		t.Logf("%dx%d: %d -> %d bytes", size[0], size[1], b.Len(), len(preview.data))
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 600, 900))); err != nil {
		t.Fatal(err)
	}
	if makeAvatar(bytes.NewReader(b.Bytes())).mime != "image/png" {
		t.Fatal("lost transparency")
	}
	if makeAvatar(bytes.NewReader([]byte("invalid"))).data != nil {
		t.Fatal("invalid input")
	}
}
