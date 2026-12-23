package photos

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

// Any file is a photo made small, or refused as one that isn't.
func FuzzShrink(f *testing.F) {
	img := corner(24, 16)
	var j, p bytes.Buffer
	if err := errors.Join(jpeg.Encode(&j, img, nil), png.Encode(&p, img)); err != nil {
		f.Fatal(err)
	}
	f.Add(j.Bytes())
	f.Add(p.Bytes())
	f.Add(exif(j.Bytes(), binary.LittleEndian, 6))
	f.Add(exif(j.Bytes(), binary.BigEndian, 8))
	f.Add([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "))
	f.Fuzz(func(t *testing.T, body []byte) {
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(body)); err == nil && cfg.Width*cfg.Height > 1<<20 {
			t.Skip() // right, but slow
		}
		photo, small, size, err := shrink(bytes.NewReader(body))
		if err != nil {
			if !errors.Is(err, ErrImage) && !errors.Is(err, ErrTooBig) {
				t.Fatal(err)
			}
			return
		}
		for _, made := range []struct {
			jpg  []byte
			most int
		}{{photo, side}, {small, thumbSide}} {
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(made.jpg))
			if err != nil || max(cfg.Width, cfg.Height) > made.most || min(cfg.Width, cfg.Height) < 1 {
				t.Fatalf("%d×%d, %v", cfg.Width, cfg.Height, err)
			}
		}
		if size.X < 1 || size.Y < 1 {
			t.Fatal(size)
		}
	})
}
