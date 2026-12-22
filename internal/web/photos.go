package web

import (
	"errors"
	"io"
	"net/http"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
)

// mostPhotos is how many can be sent at once.
const mostPhotos = 12

// SavePhotos keeps the pictures sent in a multipart form's field, or
// refuses them all. Whoever asks drops them again if what they're for
// isn't saved.
func (a *App) SavePhotos(r *http.Request, field string) ([]photos.File, error) {
	if r.MultipartForm == nil {
		return nil, nil
	}
	sent := r.MultipartForm.File[field]
	if len(sent) > mostPhotos {
		return nil, house.Invalid(field, "error.photo_many", mostPhotos)
	}
	var out []photos.File
	for _, h := range sent {
		if h.Size == 0 { // nothing was picked
			continue
		}
		f, err := h.Open()
		if err != nil {
			a.Photos.Drop(out...)
			return nil, err
		}
		body, err := io.ReadAll(f)
		f.Close()
		var kept photos.File
		if err == nil {
			kept, err = a.Photos.Save(body)
		}
		if err != nil {
			a.Photos.Drop(out...)
			switch {
			case errors.Is(err, photos.ErrImage):
				err = house.Invalid(field, "error.photo")
			case errors.Is(err, photos.ErrTooBig):
				err = house.Invalid(field, "error.photo_big")
			}
			return nil, err
		}
		out = append(out, kept)
	}
	return out, nil
}
