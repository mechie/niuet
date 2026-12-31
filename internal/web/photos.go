package web

import (
	"errors"
	"mime/multipart"
	"net/http"
	"slices"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
)

// mostPhotos is how many can be sent at once.
const mostPhotos = 12

// SentPhotos says whether a form came with any in a field. One that's
// shown again has lost them.
func SentPhotos(r *http.Request, field string) bool {
	return r.MultipartForm != nil && slices.ContainsFunc(r.MultipartForm.File[field], func(h *multipart.FileHeader) bool { return h.Size > 0 })
}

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
		kept, err := a.Photos.Save(f)
		f.Close()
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
