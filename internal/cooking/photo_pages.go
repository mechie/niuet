package cooking

import (
	"fmt"
	"net/http"

	"github.com/mechie/niuet/internal/web"
)

func (s *pages) photoRoutes(mux web.Router) {
	mux.HandleFunc("POST /cooking/r/{recipe}/photos", s.photoAdd)
	mux.HandleFunc("GET /cooking/photos/{photo}", s.photoOpen)
	mux.HandleFunc("POST /cooking/photos/{photo}", s.photoSave)
}

func (s *pages) photoAdd(w http.ResponseWriter, r *http.Request) {
	to := Path(recipeID(r), "") + "#photos"
	sent := s.sent.of(r)
	sent.Lock()
	defer sent.Unlock()
	if sent.saved {
		s.Did(w, r, sent.action)
		web.SeeOther(w, r, to)
		return
	}
	files, err := s.SavePhotos(r, "photos")
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if len(files) == 0 {
		s.Fail(w, r, invalid("photos", "error.photo_none"))
		return
	}
	action, err := s.AddPhotos(r.Context(), s.By(r), recipeID(r), 0, files)
	if err != nil {
		s.Photos.Drop(files...)
		s.Fail(w, r, err)
		return
	}
	sent.saved, sent.action = true, action
	s.Did(w, r, action)
	web.SeeOther(w, r, to)
}

// photoPage is a photo to look at, and what can be done with it.
type photoPage struct {
	Photo
	URL    string
	Recipe string
	On     string // when it was added
	Cover  bool
}

func photoURL(photo int64) string { return fmt.Sprintf("/cooking/photos/%d", photo) }

// photoOf is the photo an address names.
func (s *pages) photoOf(r *http.Request) (d photoPage, of Named, err error) {
	id, _ := web.PathID(r, "photo")
	d.Photo, of, d.Cover, err = s.Photo(r.Context(), id)
	d.URL, d.Recipe = photoURL(id), of.Title
	return d, of, err
}

func (s *pages) photoOpen(w http.ResponseWriter, r *http.Request) {
	d, of, err := s.photoOf(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d.On = day(s.Printer(r), d.At, s.Today(r).Location())
	s.Render(w, r, http.StatusOK, "cooking/photo", &web.Page{
		Title: s.Printer(r).T("cooking.photo_of", of.Title), Tab: home, Data: d,
		Back: &web.Link{URL: Path(of.ID, of.Title), Label: of.Title},
	})
}

// photoSave does what the button tapped says: remove it, show it as the
// recipe's picture or not, or else save its caption.
func (s *pages) photoSave(w http.ResponseWriter, r *http.Request) {
	d, of, err := s.photoOf(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	var action int64
	switch by, f := s.By(r), r.PostForm; {
	case f.Has("remove"):
		action, err = s.RemovePhoto(r.Context(), by, d.ID)
	case f.Has("cover"):
		action, err = s.Cover(r.Context(), by, d.ID, f.Get("cover") == "yes")
	case f.Get("caption") != f.Get("was"): // or it would undo what someone else wrote meanwhile
		action, err = s.Caption(r.Context(), by, d.ID, f.Get("was"), f.Get("caption"))
	}
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, Path(of.ID, of.Title))
}
