package photos

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // a decoder for image.Decode
	"io"
	"iter"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync"

	_ "golang.org/x/image/webp" // as above
)

// What a photo is kept as (decision "Photos are made small, and lose
// where they were taken"): one to look at, as wide as a phone's screen
// has pixels with some to zoom into, and a square one for lists.
const (
	side        = 1600
	thumbSide   = 400
	jpegQuality = 82
	// maxPixels bounds the time an image can take, and maxFile (its bytes,
	// all read at once) and maxDecoded the memory, in a container that has
	// 128 MB.
	maxFile    = 20 << 20
	maxPixels  = 40_000_000
	maxDecoded = 48 << 20
	maxSide    = 1 << 15
	// unseen is how much more a WebP can come to hold between two looks at
	// what it does, and after the last: some 230 times what's read.
	unseen = 1 << 20
)

// decodeMu lets one photo be read and decoded at a time, so that several
// sent together don't take several times the memory.
var decodeMu sync.Mutex

// shrink turns an image (JPEG, PNG or WebP) into the two that are kept,
// both JPEG and with nothing in them but the picture.
func shrink(from io.Reader) (photo, thumb []byte, size image.Point, err error) {
	decodeMu.Lock()
	defer decodeMu.Unlock()
	defer debug.FreeOSMemory()
	body, err := io.ReadAll(io.LimitReader(from, maxFile+1))
	if err != nil {
		return nil, nil, size, err
	}
	if len(body) > maxFile {
		return nil, nil, size, fmt.Errorf("%w: over %d bytes", ErrTooBig, maxFile)
	}
	img, err := load(body)
	if err != nil {
		return nil, nil, size, err
	}
	if photo, err = encode(img); err != nil {
		return nil, nil, size, err
	}
	thumb, err = encode(square(img, thumbSide))
	return photo, thumb, img.Rect.Size(), err
}

// load reads an image that's within the limits, upright and no larger
// than side.
func load(body []byte) (*image.RGBA, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrImage, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("%w: %d×%d pixels", ErrImage, cfg.Width, cfg.Height)
	}
	if max(cfg.Width, cfg.Height) > maxSide || cfg.Width*cfg.Height > maxPixels ||
		decoded(cfg, format, body) > maxDecoded {
		return nil, fmt.Errorf("%w: %d×%d %s", ErrTooBig, cfg.Width, cfg.Height, format)
	}
	var from io.Reader = bytes.NewReader(body)
	if format == "webp" {
		runtime.GC()
		// Of the 7 bytes for each pixel, 3 come once it's read.
		from = &frugal{Reader: from, most: held() + maxDecoded - unseen - 3*uint64(cfg.Width*cfg.Height)} // #nosec G115 -- within maxPixels
	}
	img, _, err := image.Decode(from)
	if errors.Is(err, ErrTooBig) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrImage, err)
	}
	small := fit(img, img.Bounds(), side, side)
	if format == "jpeg" {
		small = turn(small, orientation(body))
	}
	return small, nil
}

// frugal is an image that ends with ErrTooBig once the program holds more
// than most. A lossless WebP can hold thousands of tables of codes that
// its size doesn't tell and that take far more memory than its pixels.
type frugal struct {
	io.Reader
	most uint64
	read int // bytes, since it last looked
}

func (f *frugal) Read(p []byte) (int, error) {
	n, err := f.Reader.Read(p)
	if f.read += n; f.read >= 4<<10 {
		f.read = 0
		if held() > f.most {
			runtime.GC() // what's no longer used counted too
			if held() > f.most {
				return 0, fmt.Errorf("%w: it takes too much memory", ErrTooBig)
			}
		}
	}
	return n, err
}

// held is how much memory the program has in use, or had and hasn't
// collected.
func held() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

// decoded is the most memory that decoding an image takes.
func decoded(cfg image.Config, format string, body []byte) float64 {
	w, h, more := cfg.Width, cfg.Height, 0
	switch format {
	case "jpeg": // it's decoded in whole blocks, of 32 pixels at most
		w, h = (w+31)&^31, (h+31)&^31
	case "webp":
		more = unseen
	}
	return float64(w*h)*bytesPerPixel(cfg, format, body) + float64(more)
}

// bytesPerPixel is the most a decoder holds for each pixel.
func bytesPerPixel(cfg image.Config, format string, body []byte) float64 {
	switch {
	case format == "jpeg":
		need := jpegBytesPerPixel(body)
		if cfg.ColorModel == color.RGBAModel || cfg.ColorModel == color.CMYKModel ||
			cfg.ColorModel == color.YCbCrModel && saysRGB(body) { // these are copied to be so
			need += 4
		}
		return need
	case format == "png":
		need := 4.
		switch cfg.ColorModel { // a see-through grey one is decoded in colour
		case color.RGBA64Model, color.NRGBA64Model, color.Gray16Model:
			need = 8
		}
		if interlaced(body) { // its seven passes are images too
			need *= 2
		}
		return need
	case format == "webp": // a see-through one's colours, how see-through they are, and both
		return 7
	}
	return 4
}

// interlaced says whether a PNG is, which the header it starts with ends
// in.
func interlaced(png []byte) bool { return len(png) > 28 && png[28] != 0 }

// saysRGB says whether a JPEG has anywhere what makes image/jpeg take its
// colours as red, green and blue: an Adobe segment without a transform. One
// after the first scan counts too, which image.DecodeConfig doesn't see.
func saysRGB(jpg []byte) bool {
	for rest := jpg; ; {
		at := bytes.Index(rest, []byte{0xff, 0xee})
		if at < 0 || len(rest) < at+16 {
			return false
		}
		rest = rest[at+2:]
		if bytes.HasPrefix(rest[2:], []byte("Adobe")) && rest[13] == 0 {
			return true
		}
	}
}

// jpegBytesPerPixel works out from its header what image/jpeg needs to
// decode a JPEG: a byte for each sample a pixel has after subsampling, or
// for each of its three colours if that's done in a way image.YCbCr has no
// name for, and 4 more for each sample of a progressive file's.
func jpegBytesPerPixel(jpg []byte) float64 {
	const worst = 20
	for marker, seg := range segments(jpg) {
		if marker != 0xc0 && marker != 0xc1 && marker != 0xc2 {
			continue
		}
		if len(seg) < 6 || len(seg) < 6+3*int(seg[5]) {
			return worst
		}
		var sum, h, v int
		for i := range int(seg[5]) {
			ch, cv := int(seg[7+3*i]>>4), int(seg[7+3*i]&15)
			sum, h, v = sum+ch*cv, max(h, ch), max(v, cv)
		}
		if h*v == 0 {
			return worst
		}
		samples := float64(sum) / float64(h*v)
		need := samples
		if seg[5] == 3 && !named(h, v, seg[7], seg[10], seg[13]) {
			need = 3
		}
		if marker == 0xc2 {
			need += 4 * samples
		}
		return need
	}
	return worst
}

// named says whether image.YCbCr can hold a JPEG with these sampling
// factors as it is: h and v are the largest.
func named(h, v int, y, cb, cr byte) bool {
	if cb != cr || cb>>4 == 0 || cb&15 == 0 || int(y>>4) != h || int(y&15) != v {
		return false
	}
	switch [2]int{h / int(cb>>4), v / int(cb&15)} {
	case [2]int{1, 1}, [2]int{1, 2}, [2]int{2, 1}, [2]int{2, 2}, [2]int{4, 1}, [2]int{4, 2}:
		return true
	}
	return false
}

// segments yields a JPEG's marker segments up to the image data. It stops
// at anything but a plain one, where a decoder could read the bytes
// differently.
func segments(jpg []byte) iter.Seq2[byte, []byte] {
	return func(yield func(byte, []byte) bool) {
		if len(jpg) < 4 || jpg[0] != 0xff || jpg[1] != 0xd8 {
			return
		}
		for i := 2; i+4 <= len(jpg) && jpg[i] == 0xff; {
			marker := jpg[i+1]
			if marker == 0x00 || marker == 0xff || (marker >= 0xd0 && marker <= 0xda) {
				return
			}
			n := int(binary.BigEndian.Uint16(jpg[i+2:]))
			if n < 2 || i+2+n > len(jpg) || !yield(marker, jpg[i+4:i+2+n]) {
				return
			}
			i += 2 + n
		}
	}
}

func encode(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality})
	return buf.Bytes(), err
}

// square crops img around its centre to a square, at most n on a side.
func square(img image.Image, n int) *image.RGBA {
	b := img.Bounds()
	s := min(b.Dx(), b.Dy())
	r := image.Rect(0, 0, s, s).Add(b.Min).Add(image.Pt((b.Dx()-s)/2, (b.Dy()-s)/2))
	return fit(img, r, n, n)
}

// fit is the r part of img over white, which flattens any transparency,
// scaled down to fit w×h: each pixel is the mean of those of img that it
// covers, by how much of each. It takes img a row at a time, since beside
// one that's as large as they can be there's no memory for a second.
func fit(img image.Image, r image.Rectangle, w, h int) *image.RGBA {
	sw, sh := r.Dx(), r.Dy()
	dw, dh := sw, sh
	if dw > w {
		dw, dh = w, max(1, dh*w/dw)
	}
	if dh > h {
		dw, dh = max(1, dw*h/dh), h
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	row := image.NewRGBA(image.Rect(0, 0, sw, 1))
	across, sums := make([]int, dst.Stride), make([]int, dst.Stride)
	// Down img there are sh×dh steps: a row of img is dh of them, and one
	// of dst is sh.
	out, filled := dst.Pix, 0
	for y := range sh {
		draw.Draw(row, row.Rect, image.White, image.Point{}, draw.Src)
		draw.Draw(row, row.Rect, img, image.Pt(r.Min.X, r.Min.Y+y), draw.Over)
		narrow(across, row.Pix, sw, dw)
		for left := dh; left > 0; {
			part := min(left, sh-filled)
			for i, sum := range across {
				sums[i] += sum * part
			}
			left -= part
			if filled += part; filled == sh {
				for i, sum := range sums {
					out[i] = uint8((sum + sw*sh/2) / (sw * sh)) // #nosec G115 -- the mean of bytes fits in a byte
				}
				clear(sums)
				out, filled = out[dst.Stride:], 0
			}
		}
	}
	return dst
}

// narrow sums a row of sw pixels into dw, as fit does with rows: each is
// sw times its mean.
func narrow(sums []int, row []uint8, sw, dw int) {
	clear(sums)
	filled := 0
	for ; len(row) > 0; row = row[4:] {
		for left := dw; left > 0; {
			part := min(left, sw-filled)
			for c := range 4 {
				sums[c] += int(row[c]) * part
			}
			left -= part
			if filled += part; filled == sw {
				sums, filled = sums[4:], 0
			}
		}
	}
}

// turn turns img the way an EXIF orientation (1 to 8) says it should be
// shown.
func turn(img *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if o >= 5 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			dx, dy := x, y
			if o >= 5 { // across the top-left diagonal
				dx, dy = y, x
			}
			switch o {
			case 2, 6:
				dx = dst.Rect.Dx() - 1 - dx
			case 3, 7:
				dx, dy = dst.Rect.Dx()-1-dx, dst.Rect.Dy()-1-dy
			case 4, 8:
				dy = dst.Rect.Dy() - 1 - dy
			}
			copy(dst.Pix[dst.PixOffset(dx, dy):], img.Pix[img.PixOffset(x, y):][:4])
		}
	}
	return dst
}

// orientation reads a JPEG's EXIF orientation; 1 (as it is) when it says
// none.
func orientation(jpg []byte) int {
	for marker, seg := range segments(jpg) {
		if t, ok := bytes.CutPrefix(seg, []byte("Exif\x00\x00")); marker == 0xe1 && ok {
			return tiffOrientation(t)
		}
	}
	return 1
}

// tiffOrientation finds tag 0x0112 in a TIFF header's first directory.
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if string(t[:2]) == "II" {
		order = binary.LittleEndian
	}
	at := int(order.Uint32(t[4:]))
	if at < 8 || at+2 > len(t) {
		return 1
	}
	for i := range int(order.Uint16(t[at:])) {
		e := at + 2 + 12*i
		if e+12 > len(t) {
			break
		}
		if order.Uint16(t[e:]) == 0x0112 {
			return int(order.Uint16(t[e+8:]))
		}
	}
	return 1
}
