package demo

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand/v2"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
)

// photo keeps a picture that passes for a photo of a plate on a table,
// w by h, with food of these colours.
func (sd *seeder) photo(w, h int, food ...color.RGBA) photos.File {
	if sd.err != nil {
		return photos.File{}
	}
	var b bytes.Buffer
	if sd.err = jpeg.Encode(&b, plate(w, h, food), nil); sd.err != nil {
		return photos.File{}
	}
	f, err := sd.files.Save(b.Bytes())
	sd.err = err
	return f
}

func plate(w, h int, food []color.RGBA) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	rnd := rand.New(rand.NewPCG(uint64(len(food)), 7)) // #nosec G404 -- a picture, the same each time
	type blob struct {
		x, y, r float64
		c       color.RGBA
	}
	cx, cy, size := float64(w)/2, float64(h)*0.54, float64(min(w, h))*0.42
	var blobs []blob
	for i := range 260 {
		a, d := rnd.Float64()*2*math.Pi, math.Sqrt(rnd.Float64())*size*0.62
		blobs = append(blobs, blob{cx + d*math.Cos(a), cy + d*math.Sin(a), size * (0.05 + 0.08*rnd.Float64()), food[i%len(food)]})
	}
	shade := func(c color.RGBA, by float64) color.RGBA {
		dim := func(v uint8) uint8 { return uint8(max(0, min(255, float64(v)*by))) }
		return color.RGBA{dim(c.R), dim(c.G), dim(c.B), 255}
	}
	for y := range h {
		for x := range w {
			fx, fy := float64(x), float64(y)
			c := shade(color.RGBA{139, 94, 60, 255}, 0.85+0.1*math.Sin(fy/9+3*math.Sin(fx/170))+0.05*rnd.Float64()) // wood
			switch d := math.Hypot(fx-cx, fy-cy) / size; {
			case d < 0.78:
				c = color.RGBA{238, 232, 222, 255}
			case d < 1:
				c = shade(color.RGBA{250, 247, 241, 255}, 0.9+0.1*math.Abs(d-0.89)/0.11)
			case math.Hypot(fx-cx-size*0.05, fy-cy-size*0.09) < size:
				c = shade(c, 0.6)
			}
			img.SetRGBA(x, y, c)
		}
	}
	for _, b := range blobs {
		for y := int(b.y - b.r); y <= int(b.y+b.r); y++ {
			for x := int(b.x - b.r); x <= int(b.x+b.r); x++ {
				if d := math.Hypot(float64(x)-b.x, float64(y)-b.y) / b.r; d < 1 {
					// Lit from the top left.
					light := 1.15 - 0.45*d*d - 0.15*(float64(x)-b.x+float64(y)-b.y)/b.r
					img.SetRGBA(x, y, shade(b.c, light))
				}
			}
		}
	}
	// And it's a little brighter by the window.
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, shade(img.RGBAAt(x, y), 1.12-0.3*(float64(x)/float64(w)+float64(y)/float64(h))/2))
		}
	}
	return img
}

// shots adds photos to a recipe, and returns the first one's ID.
func (sd *seeder) shots(by house.User, recipe int64, files ...photos.File) int64 {
	if sd.err != nil {
		return 0
	}
	if _, sd.err = sd.cooking.AddPhotos(sd.ctx, house.By{User: by.ID}, recipe, files); sd.err != nil {
		return 0
	}
	r, err := sd.cooking.Recipe(sd.ctx, recipe, 0)
	if sd.err = err; err != nil {
		return 0
	}
	return r.Photos[len(r.Photos)-len(files)].ID
}
