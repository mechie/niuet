package photos

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

var (
	red  = color.RGBA{220, 30, 30, 255}
	blue = color.RGBA{30, 30, 220, 255}
)

// corner is a w×h picture, blue but for its top left quarter, in red.
func corner(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Rect, image.NewUniform(blue), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, w/2, h/2), image.NewUniform(red), image.Point{}, draw.Src)
	return img
}

func jpg(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// exif is a JPEG with an EXIF segment that says how it's turned, and
// where it was taken.
func exif(jpg []byte, order binary.AppendByteOrder, orientation uint16) []byte {
	tiff := []byte("MM\x00*")
	if order == binary.LittleEndian {
		tiff = []byte("II*\x00")
	}
	tiff = order.AppendUint32(tiff, 8)
	tiff = order.AppendUint16(tiff, 2)
	for _, e := range [][3]uint16{{0x010f, 3, 9}, {0x0112, 3, orientation}} {
		tiff = order.AppendUint16(tiff, e[0])
		tiff = order.AppendUint16(tiff, e[1])
		tiff = order.AppendUint32(tiff, 1)
		tiff = order.AppendUint16(tiff, e[2])
		tiff = order.AppendUint16(tiff, 0)
	}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	seg = append(seg, "GPS: at home"...)
	out := append([]byte{0xff, 0xd8, 0xff, 0xe1}, binary.BigEndian.AppendUint16(nil, uint16(len(seg)+2))...)
	return append(append(out, seg...), jpg[2:]...)
}

func isRed(c color.Color) bool {
	r, _, b, _ := c.RGBA()
	return r > 0xa000 && b < 0x6000
}

func open(t *testing.T, s *Files, name string) image.Image {
	t.Helper()
	f, err := os.Open(filepath.Join(s.Dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, format, err := image.Decode(f)
	if err != nil || format != "jpeg" {
		t.Fatal(format, err)
	}
	return img
}

func TestSave(t *testing.T) {
	t.Parallel()
	pngOf := func(img image.Image) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	for name, c := range map[string]struct {
		body  []byte
		w, h  int // as kept
		thumb int
	}{
		"small stays":         {jpg(t, corner(300, 200)), 300, 200, 200},
		"large":               {jpg(t, corner(3000, 2000)), 1600, 1066, 400},
		"tall":                {jpg(t, corner(1000, 4000)), 400, 1600, 400},
		"just over":           {jpg(t, corner(1700, 100)), 1600, 94, 94},
		"PNG":                 {pngOf(corner(500, 500)), 500, 500, 400},
		"16-bit PNG":          {pngOf(image.NewRGBA64(image.Rect(0, 0, 40, 40))), 40, 40, 40},
		"a sliver":            {pngOf(corner(9000, 2)), 1600, 1, 1},
		"turned, big endian":  {exif(jpg(t, corner(300, 200)), binary.BigEndian, 1), 300, 200, 200},
		"on its side, little": {exif(jpg(t, corner(3200, 2000)), binary.LittleEndian, 6), 1000, 1600, 400},
	} {
		s := &Files{Dir: filepath.Join(t.TempDir(), "photos")}
		f, err := s.Save(c.body)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		img, small := open(t, s, f.Name), open(t, s, thumb(f.Name))
		if got := img.Bounds().Size(); got != image.Pt(c.w, c.h) || f.W != c.w || f.H != c.h {
			t.Errorf("%s: kept as %v, and says %d×%d; want %d×%d", name, got, f.W, f.H, c.w, c.h)
		}
		if got := small.Bounds().Size(); got != image.Pt(c.thumb, c.thumb) {
			t.Errorf("%s: a thumbnail of %v, want %d", name, got, c.thumb)
		}
		// Both are red in the top left quarter and nowhere else, the
		// thumbnail too since it's cut around the centre.
		for _, img := range []image.Image{img, small} {
			w, h := img.Bounds().Dx(), img.Bounds().Dy()
			if h < 80 || name == "on its side, little" {
				continue
			}
			for y := 3; y < h; y += h / 8 {
				for x := 3; x < w; x += w / 8 {
					if want := x < w/2-3 && y < h/2-3; (x < w/2-3 || x > w/2+3) && (y < h/2-3 || y > h/2+3) && isRed(img.At(x, y)) != want {
						t.Fatalf("%s: %d,%d of %d×%d is %v", name, x, y, w, h, img.At(x, y))
					}
				}
			}
		}
		for _, n := range []string{f.Name, thumb(f.Name)} {
			raw, _ := os.ReadFile(filepath.Join(s.Dir, n))
			if bytes.Contains(raw, []byte("GPS")) || bytes.Contains(raw, []byte("Exif")) {
				t.Errorf("%s: %s still says where it was taken", name, n)
			}
			if fi, _ := os.Stat(filepath.Join(s.Dir, n)); fi.Mode().Perm() != 0o600 {
				t.Errorf("%s: %s is %v", name, n, fi.Mode())
			}
		}
	}
}

// Where the red corner ends up, for each way a camera can be held.
func TestTurned(t *testing.T) {
	t.Parallel()
	const topLeft, topRight, bottomRight, bottomLeft = 0, 1, 2, 3
	for o, want := range map[uint16]int{0: topLeft, 1: topLeft, 2: topRight, 3: bottomRight, 4: bottomLeft, 5: topLeft, 6: topRight, 7: bottomRight, 8: bottomLeft, 9: topLeft} {
		for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
			img, err := load(exif(jpg(t, corner(240, 160)), order, o))
			if err != nil {
				t.Fatal(err)
			}
			w, h := img.Rect.Dx(), img.Rect.Dy()
			if sideways := o >= 5 && o <= 8; sideways != (w < h) {
				t.Errorf("orientation %d: %d×%d", o, w, h)
			}
			for i, at := range []image.Point{{8, 8}, {w - 9, 8}, {w - 9, h - 9}, {8, h - 9}} {
				if isRed(img.At(at.X, at.Y)) != (i == want) {
					t.Errorf("orientation %d: corner %d is %v", o, i, img.At(at.X, at.Y))
				}
			}
		}
	}
}

// Not all of a file may have arrived, and EXIF is easy to write wrong.
func TestBrokenExif(t *testing.T) {
	t.Parallel()
	whole := []byte("II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00")
	if got := tiffOrientation(whole); got != 6 {
		t.Fatalf("whole: %d", got)
	}
	for n := range whole {
		if got := tiffOrientation(whole[:n]); got != 1 {
			t.Errorf("%d bytes of it: %d", n, got)
		}
	}
	for _, at := range []byte{0, 7, 21, 22, 255} {
		b := bytes.Clone(whole)
		b[4] = at
		if got := tiffOrientation(b); got != 1 {
			t.Errorf("directory at %d: %d", at, got)
		}
	}
	for _, b := range [][]byte{nil, {0xff, 0xd8}, {0xff, 0xd8, 0xff, 0xe1, 0, 1}, {0xff, 0xd8, 0xff, 0xe1, 0, 9, 'E'}, {0xff, 0xd8, 0xff, 0xda, 0, 2}} {
		for range segments(b) {
			t.Errorf("% x has a segment", b)
		}
	}
}

func TestSaveSeeThrough(t *testing.T) {
	t.Parallel()
	for _, n := range []int{20, 3300} {
		img := image.NewNRGBA(image.Rect(0, 0, n, n))
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		got, err := load(b.Bytes())
		if err != nil || got.RGBAAt(10, 10) != (color.RGBA{255, 255, 255, 255}) {
			t.Errorf("%d: see-through became %v (%v)", n, got.At(10, 10), err)
		}
	}
}

// header is the start of a JPEG that says it's w×h, with these samplings.
func header(marker byte, w, h int, sampling ...byte) []byte {
	b := []byte{0xff, 0xd8, 0xff, marker, 0, byte(8 + 3*len(sampling)), 8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), byte(len(sampling))}
	for i, s := range sampling {
		b = append(b, byte(i+1), s, 0)
	}
	return append(b, 0xff, 0xda, 0, 2)
}

func TestRefuses(t *testing.T) {
	t.Parallel()
	s := &Files{Dir: filepath.Join(t.TempDir(), "photos")}
	whole := jpg(t, corner(300, 200))
	for name, c := range map[string]struct {
		body []byte
		want error
	}{
		"nothing":           {nil, ErrImage},
		"text":              {[]byte("a recipe"), ErrImage},
		"HEIC":              {[]byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00"), ErrImage},
		"GIF":               {[]byte("GIF89a\x01\x00\x01\x00\x80\x00\x00"), ErrImage},
		"cut short":         {whole[:len(whole)/3], ErrImage},
		"50 megapixels":     {header(0xc0, 8200, 6100, 0x22, 0x11, 0x11), ErrTooBig},
		"very long":         {header(0xc0, 40000, 10, 0x11), ErrTooBig},
		"large progressive": {header(0xc2, 4000, 3000, 0x22, 0x11, 0x11), ErrTooBig},
	} {
		if _, err := s.Save(c.body); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if files, _ := os.ReadDir(s.Dir); len(files) > 0 {
		t.Errorf("kept %v", files)
	}
}

func TestBytesPerPixel(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		jpg  []byte
		want float64
	}{
		"grey":             {header(0xc0, 9, 9, 0x11), 1},
		"a phone's":        {header(0xc0, 9, 9, 0x22, 0x11, 0x11), 1.5},
		"extended":         {header(0xc1, 9, 9, 0x21, 0x11, 0x11), 2},
		"progressive":      {header(0xc2, 9, 9, 0x22, 0x11, 0x11), 7.5},
		"not subsampled":   {header(0xc0, 9, 9, 0x11, 0x11, 0x11), 7},
		"four colours":     {header(0xc0, 9, 9, 0x11, 0x11, 0x11, 0x11), 8},
		"no samples":       {header(0xc0, 9, 9, 0x00), 24},
		"no components":    {header(0xc0, 9, 9), 24},
		"no header":        {[]byte{0xff, 0xd8, 0xff, 0xe0, 0, 2}, 24},
		"cut":              {[]byte{0xff, 0xd8, 0xff, 0xc0, 0, 4, 8, 0}, 24},
		"cut in the parts": {[]byte{0xff, 0xd8, 0xff, 0xc0, 0, 9, 8, 0, 9, 0, 9, 1, 1}, 24},
	} {
		if got := jpegBytesPerPixel(c.jpg); got != c.want {
			t.Errorf("%s: %g, want %g", name, got, c.want)
		}
	}
}

func TestServe(t *testing.T) {
	t.Parallel()
	s := &Files{Dir: filepath.Join(t.TempDir(), "photos")}
	f, err := s.Save(jpg(t, corner(30, 20)))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "secret.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	for _, u := range []string{f.URL(), f.Thumb()} {
		if w := get(u); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
			t.Errorf("%s: %d %v", u, w.Code, w.Header())
		}
	}
	s.Drop(f)
	for _, u := range []string{f.URL(), f.Thumb(), "/photos/", "/photos/secret.txt", "/photos/..%2fniuet.db"} {
		if w := get(u); w.Code != 404 {
			t.Errorf("%s: %d", u, w.Code)
		}
	}
}

func TestCopy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, to := &Files{Dir: filepath.Join(dir, "photos")}, filepath.Join(dir, "backup", "photos")
	copied := func(want int) {
		t.Helper()
		if n, err := Copy(to, s.Dir); n != want || err != nil {
			t.Errorf("copied %d (%v), want %d", n, err, want)
		}
	}
	copied(0) // there's no folder yet
	if _, err := os.Stat(to); err == nil {
		t.Error("made a folder for no photos")
	}
	f, err := s.Save(jpg(t, corner(30, 20)))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "other.jpg"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	copied(2)
	copied(0)
	open(t, &Files{Dir: to}, f.Name)
	if files, _ := os.ReadDir(to); len(files) != 2 {
		t.Errorf("the copy has %v", files)
	}
	if err := os.Remove(filepath.Join(to, f.Name)); err != nil {
		t.Fatal(err)
	}
	copied(1)
}
