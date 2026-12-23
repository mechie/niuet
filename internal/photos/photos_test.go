package photos

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db"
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
		f, err := s.Save(bytes.NewReader(c.body))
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

// adam7 is a see-through PNG whose rows come in seven passes, which
// image/png reads and doesn't write.
func adam7(w, h int) []byte {
	chunk := func(b []byte, kind string, data []byte) []byte {
		b = binary.BigEndian.AppendUint32(b, uint32(len(data)))
		sum := crc32.ChecksumIEEE(append([]byte(kind), data...))
		return binary.BigEndian.AppendUint32(append(append(b, kind...), data...), sum)
	}
	var rows bytes.Buffer
	z := zlib.NewWriter(&rows)
	for _, p := range [][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}} {
		across, down := (w-p[0]+p[2]-1)/p[2], (h-p[1]+p[3]-1)/p[3]
		z.Write(make([]byte, (1+4*across)*down))
	}
	z.Close()
	head := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, uint32(w)), uint32(h))
	b := chunk([]byte("\x89PNG\r\n\x1a\n"), "IHDR", append(head, 8, 6, 0, 0, 1))
	return chunk(chunk(b, "IDAT", rows.Bytes()), "IEND", nil)
}

// header is the start of a JPEG that says it's w×h, with these samplings.
func header(marker byte, w, h int, sampling ...byte) []byte {
	b := []byte{0xff, 0xd8, 0xff, marker, 0, byte(8 + 3*len(sampling)), 8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), byte(len(sampling))}
	for i, s := range sampling {
		b = append(b, byte(i+1), s, 0)
	}
	return append(b, 0xff, 0xda, 0, 2)
}

func TestSaveInterlaced(t *testing.T) {
	t.Parallel()
	if img, err := load(adam7(1000, 900)); err != nil || img.Rect.Size() != image.Pt(1000, 900) {
		t.Error(err)
	}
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
		"interlaced":        {adam7(3500, 3500), ErrTooBig},
		"cut short":         {whole[:len(whole)/3], ErrImage},
		"50 megapixels":     {header(0xc0, 8200, 6100, 0x22, 0x11, 0x11), ErrTooBig},
		"very long":         {header(0xc0, 40000, 10, 0x11), ErrTooBig},
		"narrow in blocks":  {header(0xc2, 193, 32768, 0x22, 0x11, 0x11), ErrTooBig},
		"narrow":            {header(0xc2, 192, 32768, 0x22, 0x11, 0x11), ErrImage}, // it ends there
		"large progressive": {header(0xc2, 4000, 3000, 0x22, 0x11, 0x11), ErrTooBig},
	} {
		if _, err := s.Save(bytes.NewReader(c.body)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if files, _ := os.ReadDir(s.Dir); len(files) > 0 {
		t.Errorf("kept %v", files)
	}
}

// A small picture in a huge file isn't read whole into memory.
func TestHugeFile(t *testing.T) {
	t.Parallel()
	s := &Files{Dir: filepath.Join(t.TempDir(), "photos")}
	body := make([]byte, maxFile+1<<20)
	copy(body, jpg(t, corner(300, 200)))
	if _, err := s.Save(bytes.NewReader(body[:maxFile])); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	from := bytes.NewReader(body)
	if _, err := s.Save(from); !errors.Is(err, ErrTooBig) || from.Len() == 0 {
		t.Errorf("over it: %v, with %d bytes left unread", err, from.Len())
	}
}

func TestPNGBytesPerPixel(t *testing.T) {
	t.Parallel()
	plain, passes := make([]byte, 29), make([]byte, 29)
	passes[28] = 1
	for name, c := range map[string]struct {
		model color.Model
		png   []byte
		want  float64
	}{
		"plain":               {color.NRGBAModel, plain, 4},
		"16 bits":             {color.RGBA64Model, plain, 8},
		"16 bits see-through": {color.NRGBA64Model, plain, 8},
		"16 bits grey":        {color.Gray16Model, plain, 8},
		"grey":                {color.GrayModel, plain, 4},
		"interlaced":          {color.NRGBAModel, passes, 8},
		"cut":                 {color.NRGBAModel, passes[:28], 4},
	} {
		if got := bytesPerPixel(image.Config{ColorModel: c.model}, "png", c.png); got != c.want {
			t.Errorf("%s: %g, want %g", name, got, c.want)
		}
	}
}

func TestBytesPerPixel(t *testing.T) {
	t.Parallel()
	if got := bytesPerPixel(image.Config{ColorModel: color.NYCbCrAModel}, "webp", nil); got != 7 {
		t.Errorf("a WebP: %g, want 7", got)
	}
	// Go copies some to be in one piece, however few samples they have.
	for model, want := range map[color.Model]float64{color.YCbCrModel: 1.5, color.RGBAModel: 5.5, color.CMYKModel: 5.5} {
		if got := bytesPerPixel(image.Config{ColorModel: model}, "jpeg", header(0xc0, 9, 9, 0x22, 0x11, 0x11)); got != want {
			t.Errorf("%T: %g, want %g", model, got, want)
		}
	}
	// It says so after its picture.
	late := func(transform byte) []byte {
		return slices.Concat(header(0xc0, 9, 9, 0x22, 0x11, 0x11), []byte("\xff\xee\x00\x02\xff\xee\x00\x0eAdobe\x00\x64\x00\x00\x00\x00"), []byte{transform})
	}
	for transform, want := range map[byte]float64{0: 5.5, 1: 1.5} {
		if got := bytesPerPixel(image.Config{ColorModel: color.YCbCrModel}, "jpeg", late(transform)); got != want {
			t.Errorf("transform %d: %g, want %g", transform, got, want)
		}
	}
	if got := bytesPerPixel(image.Config{ColorModel: color.YCbCrModel}, "jpeg", late(0)[:len(late(0))-1]); got != 1.5 {
		t.Errorf("cut: %g, want 1.5", got)
	}
	for name, c := range map[string]struct {
		jpg  []byte
		want float64
	}{
		"grey":             {header(0xc0, 9, 9, 0x11), 1},
		"a phone's":        {header(0xc0, 9, 9, 0x22, 0x11, 0x11), 1.5},
		"extended":         {header(0xc1, 9, 9, 0x21, 0x11, 0x11), 2},
		"progressive":      {header(0xc2, 9, 9, 0x22, 0x11, 0x11), 7.5},
		"not subsampled":   {header(0xc0, 9, 9, 0x11, 0x11, 0x11), 3},
		"four colours":     {header(0xc0, 9, 9, 0x11, 0x11, 0x11, 0x11), 4},
		"half of two":      {header(0xc0, 9, 9, 0x22, 0x11, 0x11, 0x22), 2.5},
		"a quarter":        {header(0xc0, 9, 9, 0x42, 0x11, 0x11), 1.25},
		"half of four":     {header(0xc0, 9, 9, 0x44, 0x22, 0x22), 1.5},
		"sharper colours":  {header(0xc0, 9, 9, 0x11, 0x22, 0x11), 3},
		"uneven colours":   {header(0xc2, 9, 9, 0x22, 0x21, 0x12), 11},
		"less across":      {header(0xc0, 9, 9, 0x12, 0x21, 0x21), 3},
		"tall":             {header(0xc0, 9, 9, 0x14, 0x11, 0x11), 3},
		"no colours":       {header(0xc0, 9, 9, 0x22, 0x01, 0x01), 3},
		"no colours' rows": {header(0xc0, 9, 9, 0x22, 0x10, 0x10), 3},
		"no samples":       {header(0xc0, 9, 9, 0x00), 20},
		"no components":    {header(0xc0, 9, 9), 20},
		"no header":        {[]byte{0xff, 0xd8, 0xff, 0xe0, 0, 2}, 20},
		"cut":              {[]byte{0xff, 0xd8, 0xff, 0xc0, 0, 4, 8, 0}, 20},
		"cut in the parts": {[]byte{0xff, 0xd8, 0xff, 0xc0, 0, 9, 8, 0, 9, 0, 9, 1, 1}, 20},
	} {
		if got := jpegBytesPerPixel(c.jpg); got != c.want {
			t.Errorf("%s: %g, want %g", name, got, c.want)
		}
	}
}

// Each pixel is the mean of what it covers, also where that isn't whole.
func TestFit(t *testing.T) {
	grey := func(w int, values ...uint8) image.Image {
		img := image.NewGray(image.Rect(5, 5, 5+w, 5+len(values)/w)) // not at 0
		copy(img.Pix, values)
		return img
	}
	for _, tc := range []struct {
		name  string
		img   image.Image
		w, h  int
		want  []uint8
		wantW int
	}{
		{"as it is", grey(3, 1, 2, 3, 4, 5, 6), 3, 2, []uint8{1, 2, 3, 4, 5, 6}, 3},
		{"blocks", grey(4, 0, 10, 100, 200, 20, 30, 0, 100), 2, 2, []uint8{15, 100}, 2},
		{"parts of them across", grey(3, 0, 90, 240), 2, 1, []uint8{30, 190}, 2},
		{"and down", grey(1, 0, 90, 240), 1, 2, []uint8{30, 190}, 1},
		{"both", grey(3, 0, 90, 240, 0, 90, 240, 90, 90, 90), 2, 2, []uint8{30, 190, 70, 123}, 2},
		{"rounded", grey(2, 0, 1), 1, 1, []uint8{1}, 1},
		{"no thinner than a pixel", grey(4, 0, 0, 0, 4), 2, 9, []uint8{0, 2}, 2},
	} {
		got := fit(tc.img, tc.img.Bounds(), tc.w, tc.h)
		var reds []uint8
		for i := 0; i < len(got.Pix); i += 4 {
			reds = append(reds, got.Pix[i])
		}
		if !slices.Equal(reds, tc.want) || got.Rect.Dx() != tc.wantW {
			t.Errorf("%s: %d wide, %v", tc.name, got.Rect.Dx(), reds)
		}
	}
}

// One as large as they can be leaves no room for a copy of it that's
// smaller than twice what's kept.
func TestFitMemory(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 2*side-1, 2*side-1))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fit(img, img.Rect, side, side)
	runtime.ReadMemStats(&after)
	if took := after.TotalAlloc - before.TotalAlloc; took > 11<<20 { // what's kept takes 10 MB
		t.Errorf("it took %d MB", took>>20)
	}
}

func TestServe(t *testing.T) {
	t.Parallel()
	s := &Files{Dir: filepath.Join(t.TempDir(), "photos")}
	f, err := s.Save(bytes.NewReader(jpg(t, corner(30, 20))))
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
	f, err := s.Save(bytes.NewReader(jpg(t, corner(30, 20))))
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

// A copy that was cut short, as a full disk or a power cut leaves one, is
// made again. Going the other way, it doesn't replace the whole one.
func TestCopyCutShort(t *testing.T) {
	t.Parallel()
	from, to := t.TempDir(), t.TempDir()
	const name = "abcdefghijklmnopqrstuvwxyz.jpg"
	write := func(dir, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(from, "whole")
	write(to, "wh")
	if n, err := Copy(from, to); n != 0 || err != nil {
		t.Errorf("the cut one went over the whole one: %d, %v", n, err)
	}
	if n, err := Copy(to, from); n != 1 || err != nil {
		t.Errorf("copied %d: %v", n, err)
	}
	if got, _ := os.ReadFile(filepath.Join(to, name)); string(got) != "whole" {
		t.Errorf("the copy is %q", got)
	}
}

// One picture that can't be copied doesn't keep the others from it.
func TestCopyOneFails(t *testing.T) {
	t.Parallel()
	from, to := t.TempDir(), t.TempDir()
	for _, c := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(from, strings.Repeat(c, 26)+".jpg"), make([]byte, 1), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(to, strings.Repeat("a", 26)+".jpg"), 0o700); err != nil {
		t.Fatal(err)
	}
	if n, err := Copy(to, from); n != 1 || err == nil {
		t.Errorf("copied %d: %v", n, err)
	}
	if n, err := Uncopied(to, from, time.Now().Add(time.Hour)); n != 1 || err != nil {
		t.Errorf("with a folder in its place, %d aren't copied: %v", n, err)
	}
}

// goneEntry is a picture that was deleted since its folder was read.
type goneEntry struct{ fs.DirEntry }

func (goneEntry) Name() string               { return strings.Repeat("a", 26) + ".jpg" }
func (goneEntry) Info() (fs.FileInfo, error) { return nil, fs.ErrNotExist }

func TestWholeGone(t *testing.T) {
	t.Parallel()
	if same, err := whole(t.TempDir(), goneEntry{}); !same || err != nil {
		t.Errorf("a deleted one is left to copy: %v, %v", same, err)
	}
}

// What's missing is what any section's rows name, in a database of any
// age, and isn't in the folder, the small one included.
func TestMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d, err := db.Open(t.Context(), filepath.Join(dir, "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := &Files{Dir: filepath.Join(dir, "photos")}
	missing := func(want ...string) {
		t.Helper()
		if got, err := Missing(t.Context(), d, s.Dir); !slices.Equal(got, want) || err != nil {
			t.Errorf("missing %q (%v), want %q", got, err, want)
		}
	}
	missing()
	f, err := s.Save(bytes.NewReader(jpg(t, corner(30, 20))))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`CREATE TABLE a_photos (id INTEGER PRIMARY KEY, file TEXT);
		CREATE TABLE b_photos (id INTEGER PRIMARY KEY, file TEXT);
		CREATE TABLE photos (x TEXT); -- not a section's
		INSERT INTO a_photos (file) VALUES ('` + f.Name + `');
		INSERT INTO b_photos (file) VALUES ('b.jpg');
		CREATE TABLE change_log (table_name TEXT, before TEXT, after TEXT);
		INSERT INTO change_log VALUES ('b_photos', NULL, '{"file": "b.jpg"}'), ('b_photos', '{"file": "c.jpg"}', NULL), ('notes', '{"file": "d.jpg"}', NULL)`); err != nil {
		t.Fatal(err)
	}
	missing("b.jpg", "b-t.jpg", "c.jpg", "c-t.jpg") // one that was taken off, too
	if err := os.Remove(filepath.Join(s.Dir, thumb(f.Name))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "b.jpg"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(s.Dir, "c.jpg"), 0o700); err != nil {
		t.Fatal(err)
	}
	missing(thumb(f.Name), "b.jpg", "b-t.jpg", "c.jpg", "c-t.jpg") // an empty one is no picture, nor is a folder
	s.Dir = filepath.Join(s.Dir, f.Name)                           // no folder: it can't tell
	if got, err := Missing(t.Context(), d, s.Dir); err == nil {
		t.Errorf("in a file: %q", got)
	}
}

// One that's gone already is fine, and one that can't be looked at isn't.
func TestExpire(t *testing.T) {
	t.Parallel()
	s := &Files{Dir: t.TempDir()}
	if gone, err := s.expire("a.jpg", time.Now()); gone || err != nil {
		t.Errorf("one that's gone: %v, %v", gone, err)
	}
	s.Dir = filepath.Join(s.Dir, "file")
	if err := os.WriteFile(s.Dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if gone, err := s.expire("a.jpg", time.Now()); gone || err == nil {
		t.Errorf("in what's no folder: %v, %v", gone, err)
	}
}

// A copy goes once its picture is gone and no snapshot names it.
func TestTrim(t *testing.T) {
	t.Parallel()
	from, to := t.TempDir(), t.TempDir()
	const there, needed, gone = "abcdefghijklmnopqrstuvwxya.jpg", "abcdefghijklmnopqrstuvwxyb.jpg", "abcdefghijklmnopqrstuvwxyc.jpg"
	for _, file := range []string{
		filepath.Join(from, there),
		filepath.Join(to, there), filepath.Join(to, needed), filepath.Join(to, gone), filepath.Join(to, "other.jpg"),
	} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	broken := errors.New("broken")
	var asked int
	trim := func(from string, fails error, deleted int, left ...string) {
		t.Helper()
		n, err := Trim(to, from, func() (map[string]bool, error) { asked++; return map[string]bool{needed: true}, fails })
		if n != deleted || err != fails {
			t.Errorf("deleted %d (%v), want %d", n, err, deleted)
		}
		files, _ := os.ReadDir(to)
		var got []string
		for _, f := range files {
			got = append(got, f.Name())
		}
		if !slices.Equal(got, left) {
			t.Errorf("left %v, want %v", got, left)
		}
	}
	trim(filepath.Join(from, "lost"), nil, 0, there, needed, gone, "other.jpg")
	trim(from, broken, 0, there, needed, gone, "other.jpg")
	trim(from, nil, 1, there, needed, "other.jpg")
	if err := os.Remove(filepath.Join(to, needed)); err != nil {
		t.Fatal(err)
	}
	asked = 0
	trim(from, nil, 0, there, "other.jpg")
	if asked != 0 {
		t.Error("it asked what's needed with nothing to delete")
	}

	// Nor does it fail for one that another backup deleted meanwhile.
	twice := t.TempDir()
	for _, name := range []string{needed, gone} {
		if err := os.WriteFile(filepath.Join(twice, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := Trim(twice, from, func() (map[string]bool, error) { return nil, os.Remove(filepath.Join(twice, needed)) }); n != 1 || err != nil {
		t.Errorf("one already deleted: deleted %d, %v", n, err)
	}

	// One that can't be deleted isn't counted: here a full folder took its
	// name meanwhile.
	stuck := t.TempDir()
	if err := os.WriteFile(filepath.Join(stuck, gone), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := Trim(stuck, from, func() (map[string]bool, error) {
		return nil, errors.Join(os.Remove(filepath.Join(stuck, gone)), os.MkdirAll(filepath.Join(stuck, gone, "full"), 0o700))
	})
	if n != 0 || err == nil {
		t.Errorf("one that stays: deleted %d, %v", n, err)
	}
}

func TestUncopied(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, to := &Files{Dir: filepath.Join(dir, "photos")}, filepath.Join(dir, "backup")
	now := time.Now()
	left := func(before time.Time, want int) {
		t.Helper()
		if n, err := Uncopied(to, s.Dir, before); n != want || err != nil {
			t.Errorf("%d (%v), want %d", n, err, want)
		}
	}
	left(now, 0) // there's no folder yet
	if _, err := s.Save(bytes.NewReader(jpg(t, corner(30, 20)))); err != nil {
		t.Fatal(err)
	}
	left(now.Add(-time.Hour), 0) // they're newer
	left(now.Add(time.Hour), 2)
	if _, err := Copy(to, s.Dir); err != nil {
		t.Fatal(err)
	}
	left(now.Add(time.Hour), 0)
}

// What's being written has a name nothing serves or copies, and a picture
// that couldn't be written leaves nothing.
// Two backups at once may copy the same photo: whoever looks finds all of
// it, and neither fails.
func TestPutTogether(t *testing.T) {
	dir, name := t.TempDir(), strings.Repeat("a", 26)+".jpg"
	body := bytes.Repeat([]byte("photo"), 100000)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 10 {
				if err := put(dir, name, body); err != nil {
					t.Error(err)
				}
				if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || len(got) != len(body) {
					t.Errorf("%d bytes, %v", len(got), err)
				}
			}
		})
	}
	wg.Wait()
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Errorf("there are %v, %v", files, err)
	}
}

func TestPut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const name = "abcdefghijklmnopqrstuvwxyz.jpg"
	if names.MatchString(name + ".123.tmp") {
		t.Error("one being written looks like a picture")
	}
	if err := os.MkdirAll(filepath.Join(dir, name, "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := put(dir, name, []byte("x")); err == nil {
		t.Error("wrote over a folder")
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("left %v", files)
	}
}

// What a decoder takes besides the pixels: a JPEG's come in blocks.
func TestDecoded(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		format string
		w, h   int
		body   []byte
		want   float64
	}{
		{"jpeg", 33, 32, header(0xc0, 33, 32, 0x22, 0x11, 0x11), 64 * 32 * 1.5},
		{"jpeg", 32, 33, header(0xc0, 32, 33, 0x22, 0x11, 0x11), 32 * 64 * 1.5},
		{"png", 33, 32, nil, 33 * 32 * 4},
		{"webp", 33, 32, nil, 33*32*7 + unseen},
	} {
		if got := decoded(image.Config{Width: c.w, Height: c.h}, c.format, c.body); got != c.want {
			t.Errorf("%s of %d×%d: %g, want %g", c.format, c.w, c.h, got, c.want)
		}
	}
}

// tables is a black lossless WebP with n groups of five tables of codes, one
// for each 4×4 square.
func tables(n int) []byte {
	var out []byte
	var free int
	put := func(v, n int) { // the lowest bit first
		for i := range n {
			if free == 0 {
				out, free = append(out, 0), 8
			}
			out[len(out)-1] |= byte(v>>i&1) << (8 - free)
			free--
		}
	}
	code := func(v, n int) { // the highest first
		for i := range n {
			put(v>>(n-1-i), 1)
		}
	}
	one := func() { put(0b0001, 4) } // a table with one symbol, 0
	// table is one with a code of so many bits for each of some symbols, and
	// of one more for each of the rest.
	table := func(bits, some, rest int) {
		put(0, 1)
		put(19-4, 4) // the lengths of the lengths' codes, all 19
		for _, l := range []int{17, 18, 0, 1, 2, 3, 4, 5, 16, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15} {
			switch l {
			case 16: // the last one 3 to 6 times more
				put(1, 3)
			case bits, bits + 1:
				put(2, 3)
			default:
				put(0, 3)
			}
		}
		put(0, 1) // every symbol has a length
		for of, left := range []int{some, rest} {
			if left == 0 {
				break
			}
			code(0b10+of, 2)
			for left--; left > 0; {
				again := min(left, 6)
				if left-again == 1 || left-again == 2 {
					again = 3
				}
				put(0, 1)
				put(again-3, 2)
				left -= again
			}
		}
	}

	const across = 48
	put(0x2f, 8)
	put(4*across-1, 14)
	put((n+across-1)/across*4-1, 14)
	put(1, 1)  // see-through
	put(0, 3)  // the version
	put(0, 1)  // nothing's transformed
	put(1, 1)  // the latest colours are kept,
	put(11, 4) // 2048 of them
	put(1, 1)  // there's more than one group
	put(0, 3)  // for each 4×4
	// An image of which group each has, in its green and red.
	put(0, 1)
	table(8, 232, 48) // 24 of green's are for repeating pixels
	table(8, 256, 0)
	one()
	one()
	one()
	for i := range (n + across - 1) / across * across {
		group := min(i, n-1)
		if green := group & 255; green < 232 {
			code(green, 8)
		} else {
			code(232+green, 9)
		}
		code(group>>8, 8)
	}
	for range n {
		table(11, 1768, 560) // green's 280 and the kept colours
		table(8, 256, 0)
		table(8, 256, 0)
		table(8, 256, 0)
		one()
	}
	// The first row, and then each as the one above it.
	for range 4 * across {
		code(0, 11)
		code(0, 8)
		code(0, 8)
		code(255, 8)
	}
	for range (n+across-1)/across*4 - 1 {
		code(256+14, 11)
		put(63, 6)
	}
	if len(out)%2 == 1 {
		out = append(out, 0)
	}
	file := []byte("RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00")
	binary.LittleEndian.PutUint32(file[4:], uint32(len(out)+12))
	binary.LittleEndian.PutUint32(file[16:], uint32(len(out)))
	return append(file, out...)
}

// TestWebPTables sends small WebPs, one of which would take over 100 MB.
func TestWebPTables(t *testing.T) {
	for n, want := range map[int]error{2400: ErrTooBig, 980: ErrTooBig, 480: nil} {
		body := tables(n)
		if img, err := load(body); !errors.Is(err, want) || err == nil && img.Rect.Size() != image.Pt(192, 40) {
			t.Errorf("%d groups, %d bytes: %v", n, len(body), err)
		}
	}
}

func TestMarkdown(t *testing.T) {
	t.Parallel()
	f := File{Name: "x.jpg"}
	for caption, want := range map[string]string{
		"":                    "![Photo](../photos/x.jpg)",
		`[a] tin\`:            `![\[a\] tin\\](../photos/x.jpg)`,
		`http://a.example/_\`: `![http://a.example/\_\\](../photos/x.jpg)`,
		`the \ [lid]`:         `![the \\ \[lid\]](../photos/x.jpg)`,
	} {
		if got := f.Markdown("..", caption); got != want {
			t.Errorf("%s: %s", caption, got)
		}
	}
}
