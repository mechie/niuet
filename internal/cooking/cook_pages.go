package cooking

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
)

func (s *pages) cookRoutes(mux web.Router) {
	mux.HandleFunc("GET /cooking/r/{recipe}/cook", s.cookNew)
	mux.HandleFunc("POST /cooking/r/{recipe}/cook", s.cookLog)
	mux.HandleFunc("GET /cooking/cooks/{cook}", s.cookOpen)
	mux.HandleFunc("POST /cooking/cooks/{cook}", s.cookSave)
	mux.HandleFunc("POST /cooking/cooks/{cook}/delete", s.cookDelete)
}

// cookPage is the form about a cook: one just made, or an old one.
type cookPage struct {
	Recipe   string
	Cook     int64 // 0: a new one
	URL      string
	Log      CookLog
	Was      string // what the form started from, for cookSave; "": a new cook
	Newer    *Cook  // what someone wrote meanwhile, that saving again goes over
	Mine     Score
	Others   []Rating // with their names
	Scores   []Score
	Versions []int // newest first
	People   []house.User
	Fuzzy    bool // the date isn't a whole one, which a date field can't show
}

// Cooked says whether someone is among who cooked.
func (d cookPage) Cooked(user int64) bool { return slices.Contains(d.Log.By, user) }

// Theirs is what someone wrote that the form says otherwise.
func (d cookPage) Theirs() (out []string) {
	for _, t := range [][2]string{{d.Newer.Notes, d.Log.Notes}, {d.Newer.Changes, d.Log.Changes}} {
		if t[0] != "" && t[0] != t[1] {
			out = append(out, t[0])
		}
	}
	return out
}

// faces is what the cat and the dog make of a score.
func faces(s Score) (cat, dog string) {
	switch {
	case s == 0:
		return "fine", "fine"
	case s == 1:
		return "yuck", "yuck"
	case s == 2:
		return "yuck", "sad"
	case s == 3:
		return "sad", "sad"
	case s == 4:
		return "sad", "fine"
	case s <= 6:
		return "fine", "fine"
	case s <= 8:
		return "happy", "fine"
	}
	return "happy", "happy"
}

func catFace(s Score) string { cat, _ := faces(s); return cat }
func dogFace(s Score) string { _, dog := faces(s); return dog }

// cookForm shows the form for l, which is about cook c and started from
// was, or about a new one of rec; refused is why it wasn't saved.
func (s *pages) cookForm(w http.ResponseWriter, r *http.Request, rec Recipe, c Cook, was, l CookLog, refused error) {
	p, me := s.Printer(r), s.User(r).ID
	people, err := s.House.Users(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d := cookPage{Recipe: rec.Title, Cook: c.ID, URL: cookURL(c.ID), Log: l, People: people}
	d.Fuzzy = l.On != "" && l.On.Precision() != fuzzy.Day
	if c.ID != 0 {
		from, _ := json.Marshal(was) // it always marshals
		d.Was = string(from)
	} else {
		d.URL = fmt.Sprintf("/cooking/r/%d/cook", rec.ID)
	}
	versions, err := s.Versions(r.Context(), rec.ID)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	for _, v := range versions {
		d.Versions = append(d.Versions, v.Number)
	}
	// Said even when there's no choice, or a version saved while the form
	// is open would be the one made.
	if !slices.Contains(d.Versions, d.Log.Version) {
		d.Log.Version = rec.Current
	}
	for n := range Score(10) {
		d.Scores = append(d.Scores, n+1)
	}
	for _, g := range l.Ratings {
		if g.User == me {
			d.Mine = g.Score
		} else {
			d.Others = append(d.Others, g)
		}
	}
	page := &web.Page{
		Title: p.T("cooking.how_was_it"), Tab: home, Data: d,
		Back: &web.Link{URL: Path(rec.ID, rec.Title), Label: rec.Title},
	}
	status := http.StatusOK
	if errors.Is(refused, house.ErrChanged) {
		d.Newer, status, refused = &c, http.StatusConflict, nil
		page.Data = d
	}
	if refused != nil {
		s.FormError(w, r, refused, "cooking/cook", page)
		return
	}
	s.Render(w, r, status, "cooking/cook", page)
}

func cookURL(cook int64) string { return fmt.Sprintf("/cooking/cooks/%d", cook) }

// cookSent reads the form over what others thought of the cook, which
// it doesn't change.
func (s *pages) cookSent(r *http.Request, others []Rating) (CookLog, error) {
	f, me := r.PostForm, s.User(r).ID
	l := CookLog{On: fuzzy.Date(f.Get("on")), Notes: f.Get("notes"), Changes: f.Get("changes")}
	l.Version, _ = strconv.Atoi(f.Get("version"))
	for _, g := range others {
		if g.User != me {
			l.Ratings = append(l.Ratings, g)
		}
	}
	if score, _ := strconv.Atoi(f.Get("rating")); score != 0 {
		l.Ratings = append(l.Ratings, Rating{User: me, Score: Score(score)})
	}
	people, err := s.House.Users(r.Context())
	for _, u := range people {
		if slices.Contains(f["by"], strconv.FormatInt(u.ID, 10)) {
			l.By = append(l.By, u.ID)
		}
	}
	return l, err
}

func (s *pages) cookNew(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Recipe(r.Context(), recipeID(r), 0)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	version, _ := strconv.Atoi(r.URL.Query().Get("version"))
	s.cookForm(w, r, rec, Cook{}, CookLog{}, CookLog{Version: version, On: fuzzy.DayOf(s.Today(r)), By: []int64{s.User(r).ID}}, nil)
}

func (s *pages) cookLog(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Recipe(r.Context(), recipeID(r), 0)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	l, err := s.cookSent(r, nil)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	_, action, err := s.LogCook(r.Context(), s.By(r), rec.ID, l)
	if err != nil {
		s.cookRefused(w, r, rec, Cook{}, CookLog{}, l, err)
		return
	}
	s.toast(w, r, action)
	web.Redirect(w, r, Path(rec.ID, rec.Title))
}

// cookRefused shows the form again if what it says is why it wasn't saved.
func (s *pages) cookRefused(w http.ResponseWriter, r *http.Request, rec Recipe, c Cook, was, l CookLog, err error) {
	if v := (*house.ValidationError)(nil); !errors.As(err, &v) {
		s.Fail(w, r, err)
		return
	}
	s.cookForm(w, r, rec, c, was, l, err)
}

// cookOf is the cook an address names, and its recipe as it is now.
func (s *pages) cookOf(r *http.Request) (c Cook, rec Recipe, err error) {
	id, _ := web.PathID(r, "cook")
	if c, err = s.Cook(r.Context(), id); err != nil {
		return c, rec, err
	}
	rec, err = s.Recipe(r.Context(), c.Recipe, 0)
	return c, rec, err
}

func (s *pages) cookOpen(w http.ResponseWriter, r *http.Request) {
	c, rec, err := s.cookOf(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.cookForm(w, r, rec, c, c.log(), c.log(), nil)
}

func (s *pages) cookSave(w http.ResponseWriter, r *http.Request) {
	c, rec, err := s.cookOf(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	was := c.log()
	if from := (CookLog{}); json.Unmarshal([]byte(r.PostForm.Get("was")), &from) == nil {
		was = from
	}
	l, err := s.cookSent(r, was.Ratings)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	action, err := s.EditCook(r.Context(), s.By(r), c.ID, &was, l)
	if errors.Is(err, house.ErrChanged) {
		// Someone wrote something else there. The form comes back with both,
		// and saving again is over theirs.
		if c, rec, err = s.cookOf(r); err != nil {
			s.Fail(w, r, err)
			return
		}
		if l, err = l.clean(); err != nil {
			s.Fail(w, r, err)
			return
		}
		l, _ = l.over(was, c.log())
		s.cookForm(w, r, rec, c, c.log(), l, house.ErrChanged)
		return
	}
	if err != nil {
		s.cookRefused(w, r, rec, c, was, l, err)
		return
	}
	s.toast(w, r, action)
	web.Redirect(w, r, Path(rec.ID, rec.Title))
}

func (s *pages) cookDelete(w http.ResponseWriter, r *http.Request) {
	c, rec, err := s.cookOf(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	action, err := s.DeleteCook(r.Context(), s.By(r), c.ID)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.toast(w, r, action)
	web.SeeOther(w, r, Path(rec.ID, rec.Title))
}

// madeURL is where to say how a version of a recipe went; 0 is the newest.
func madeURL(recipe string, version int) string {
	u := recipe + "/cook"
	if version > 0 {
		u += "?" + url.Values{"version": {strconv.Itoa(version)}}.Encode()
	}
	return u
}
