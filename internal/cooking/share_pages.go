package cooking

import (
	"database/sql"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/web"
)

// share is where a phone sends the photos someone shares to the app
// (web.Section.Share). They are kept at once, and the page then asks what
// they're of.
const share = "/cooking/shared"

func (s *pages) shareRoutes(mux web.Router) {
	mux.HandleFunc("GET /cooking/shared", s.sharedOpen)
	mux.HandleFunc("POST "+share, s.shared)
	mux.HandleFunc("POST /cooking/shared/keep", s.sharedKeep)
}

// lately is how many cooks the page offers.
const lately = 5

// sharedPage asks what photos are of: a cook, the latest first, or a
// recipe.
type sharedPage struct {
	Photos []photos.File // none: it asks for some
	Cooks  []sharedCook
	Text   string // what the recipes are searched by
	Rows   []Summary
}

type sharedCook struct {
	Cook
	Of  Summary
	Who string
}

func (s *pages) shared(w http.ResponseWriter, r *http.Request) {
	files, err := s.SavePhotos(r, "photos")
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	q := url.Values{}
	for _, f := range files {
		q.Add("photo", f.Name)
	}
	web.SeeOther(w, r, address(share, q))
}

// waiting are the photos an address or a form names.
func (s *pages) waiting(v url.Values) (out []photos.File, err error) {
	for _, name := range v["photo"] {
		f, err := s.Photos.File(name)
		if errors.Is(err, fs.ErrNotExist) {
			err = house.ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

func (s *pages) sharedOpen(w http.ResponseWriter, r *http.Request) {
	p, v := s.Printer(r), r.URL.Query()
	d := sharedPage{Text: strings.TrimSpace(v.Get("q"))}
	page := &web.Page{Title: p.T("cooking.share"), Tab: home, Back: &web.Link{URL: home, Label: p.T("cooking.recipes")}}
	var err error
	if d.Photos, err = s.waiting(v); err != nil {
		s.Fail(w, r, err)
		return
	}
	if len(d.Photos) == 0 {
		page.Data = d
		s.Render(w, r, http.StatusOK, "cooking/shared", page)
		return
	}
	if d.Rows, err = s.Find(r.Context(), Typed(d.Text)); err != nil {
		s.Fail(w, r, err)
		return
	}
	all, err := s.Find(r.Context(), Query{})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	of := map[int64]Summary{}
	for _, sum := range all {
		of[sum.ID] = sum
	}
	made, err := house.Read(r.Context(), s.House, func(tx *sql.Tx) ([]Cook, error) { return cooks(r.Context(), tx, `true`) })
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	for _, c := range made {
		if sum, ok := of[c.Recipe]; ok && len(d.Cooks) < lately {
			d.Cooks = append(d.Cooks, sharedCook{Cook: c, Of: sum, Who: names(p, c.By)})
		}
	}
	page.Data = d
	s.Render(w, r, http.StatusOK, "cooking/shared", page)
}

// sharedKeep adds the photos to what was picked: "cook:5" or "recipe:2".
func (s *pages) sharedKeep(w http.ResponseWriter, r *http.Request) {
	files, err := s.waiting(r.PostForm)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	what, n, _ := strings.Cut(r.PostForm.Get("to"), ":")
	id, _ := strconv.ParseInt(n, 10, 64)
	var cook int64
	if what == "cook" {
		c, err := s.Cook(r.Context(), id)
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		id, cook = c.Recipe, c.ID
	}
	action, err := s.AddPhotos(r.Context(), s.By(r), id, cook, files)
	if errors.Is(err, errPhotoTaken) { // sent twice
		err = house.ErrChanged
	}
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, Path(id, ""))
}
