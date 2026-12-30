package cooking

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
)

func (s *pages) writeRoutes(mux web.Router) {
	mux.HandleFunc("GET /cooking/new", s.writeNew)
	mux.HandleFunc("POST /cooking/new", s.writeAdd)
	mux.HandleFunc("GET /cooking/r/{recipe}/edit", s.writeOpen)
	mux.HandleFunc("POST /cooking/r/{recipe}/edit", s.writeSave)
	mux.HandleFunc("GET /cooking/r/{recipe}/dish", s.dishOpen)
	mux.HandleFunc("POST /cooking/r/{recipe}/dish", s.dishSave)
	mux.HandleFunc("POST /cooking/r/{recipe}/status", s.setStatus)
	mux.HandleFunc("POST /cooking/r/{recipe}/delete", s.recipeDelete)
	mux.HandleFunc("POST /cooking/r/{recipe}/notes", s.noteAdd)
	mux.HandleFunc("GET /cooking/notes/{note}", s.noteOpen)
	mux.HandleFunc("POST /cooking/notes/{note}", s.noteSave)
}

// writePage is the form a recipe is written in.
type writePage struct {
	URL      string
	Lang     string // what the recipe is written in, for FormPrinter
	Base     int    // the version it changes; 0: a new recipe
	Was      string // the details the form started from, for writeSave
	Recipe   written
	Reason   string
	Statuses []Status
	// Why it wasn't saved: recipes it looks like, or the version someone
	// saved in the meantime.
	Like  []web.Link
	Again string // their numbers, which adding it anyway has seen
	Newer *web.Link
}

func (s *pages) writeForm(w http.ResponseWriter, r *http.Request, rec Recipe, d writePage, refused error) {
	p := s.Printer(r)
	page := &web.Page{Title: p.T("cooking.add"), Tab: home, Back: &web.Link{URL: home, Label: p.T("cooking.recipes")}}
	d.URL, d.Lang, d.Statuses = "/cooking/new", s.FormPrinter(r).Lang, Statuses()
	if rec.ID != 0 {
		page.Title = p.T("cooking.edit_recipe")
		page.Back = &web.Link{URL: Path(rec.ID, rec.Title), Label: rec.Title}
		d.URL = fmt.Sprintf("/cooking/r/%d/edit", rec.ID)
	}
	status := http.StatusOK
	var dup *DuplicateError
	switch {
	case refused == nil:
	case errors.As(refused, &dup):
		status = http.StatusConflict
		for _, n := range dup.Like {
			d.Like = append(d.Like, web.Link{URL: Path(n.ID, n.Title), Label: n.Title})
			d.Again = strings.TrimSpace(fmt.Sprint(d.Again, " ", n.ID))
		}
	case errors.Is(refused, house.ErrChanged) && rec.ID != 0:
		status = http.StatusConflict
		d.Base = rec.Current // saving again is over that one
		d.Newer = &web.Link{URL: Path(rec.ID, rec.Title), Label: p.T("cooking.version", rec.Current)}
	default:
		page.Data = d
		s.FormError(w, r, refused, "cooking/write", page)
		return
	}
	page.Data = d
	s.Render(w, r, status, "cooking/write", page)
}

// wasOf is what's kept in the form of the details it starts from. The
// rest of a recipe has versions, which Base is for.
func wasOf(t written) string {
	was, _ := json.Marshal(written{Title: t.Title, Source: t.Source, Tags: t.Tags, Status: t.Status}) // it always marshals
	return string(was)
}

// writeSent reads the form.
func writeSent(r *http.Request) written {
	f := r.PostForm
	return written{
		Title: line(f.Get("title")), Makes: f.Get("makes"), Active: f.Get("active"), Total: f.Get("total"),
		Ingredients: f.Get("ingredients"), Steps: f.Get("steps"), Tips: f.Get("tips"),
		Source: line(f.Get("source")), Tags: tagNames(readTags(f.Get("tags"), nil)), Status: Status(f.Get("status")),
	}
}

func (s *pages) writeNew(w http.ResponseWriter, r *http.Request) {
	s.writeForm(w, r, Recipe{}, writePage{Recipe: written{Status: Queued}}, nil)
}

func (s *pages) writeAdd(w http.ResponseWriter, r *http.Request) {
	t, rec := writeSent(r), Recipe{}
	err := t.read(s.FormPrinter(r), &rec)
	var saved Saved
	if err == nil {
		// Once they've seen every one it looks like, it's added anyway.
		seen := strings.Fields(r.PostForm.Get("again"))
		saved, _, err = s.add(r.Context(), s.By(r), rec.Details, rec.Version.Content, func(n Named) bool {
			return slices.Contains(seen, strconv.FormatInt(n.ID, 10))
		})
	}
	if err != nil {
		s.writeForm(w, r, Recipe{}, writePage{Recipe: t}, err)
		return
	}
	s.toast(w, r, saved.Action)
	web.SeeOther(w, r, Path(saved.Recipe, rec.Title))
}

func (s *pages) writeOpen(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Recipe(r.Context(), recipeID(r), 0)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	t := write(s.Printer(r), rec)
	s.writeForm(w, r, rec, writePage{Base: rec.Current, Was: wasOf(t), Recipe: t}, nil)
}

func (s *pages) writeSave(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Recipe(r.Context(), recipeID(r), 0)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d := writePage{Recipe: writeSent(r), Reason: r.PostForm.Get("reason"), Was: r.PostForm.Get("was")}
	d.Base, _ = strconv.Atoi(r.PostForm.Get("base"))
	p := s.FormPrinter(r)
	was := write(p, rec)
	if json.Unmarshal([]byte(d.Was), &was) != nil {
		d.Was = wasOf(was)
	}
	to := rec
	if err = d.Recipe.read(p, &to); err != nil {
		s.writeForm(w, r, rec, d, err)
		return
	}
	saved, _, _, err := s.edit(r.Context(), s.By(r), rec.ID, d.Base, d.Reason, func(det *Details, c *Content) error {
		*c = to.Version.Content
		return d.Recipe.changed(was, det)
	})
	if errors.Is(err, house.ErrChanged) { // it may have since it was read above
		if rec, err = s.Recipe(r.Context(), rec.ID, 0); err != nil {
			s.Fail(w, r, err)
			return
		}
		err = house.ErrChanged
		now := write(p, rec)
		d.Recipe, d.Was = d.Recipe.over(was, now), wasOf(now)
	}
	if err != nil {
		s.writeForm(w, r, rec, d, err)
		return
	}
	s.toast(w, r, saved.Action)
	if d.Recipe.Title == was.Title {
		to.Title = rec.Title
	}
	web.SeeOther(w, r, Path(rec.ID, to.Title))
}

// change saves a change to a recipe's details, says it did and goes back
// to the recipe.
func (s *pages) change(w http.ResponseWriter, r *http.Request, to func(*Details)) error {
	saved, err := s.Edit(r.Context(), s.By(r), recipeID(r), 0, "", func(d *Details, _ *Content) { to(d) })
	if err != nil {
		return err
	}
	s.toast(w, r, saved.Action)
	web.SeeOther(w, r, Path(saved.Recipe, ""))
	return nil
}

func (s *pages) setStatus(w http.ResponseWriter, r *http.Request) {
	// Taken out of the archive, it's empty.
	if err := s.change(w, r, func(d *Details) { d.Status = Status(r.PostForm.Get("status")) }); err != nil {
		s.Fail(w, r, err)
	}
}

func (s *pages) recipeDelete(w http.ResponseWriter, r *http.Request) {
	action, err := s.Delete(r.Context(), s.By(r), recipeID(r))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.toast(w, r, action)
	web.SeeOther(w, r, home)
}

// dishPage is where a recipe's drawing is put together.
type dishPage struct {
	URL                               string
	Dish                              Dish
	Vessels, Foods, Colours, Toppings []string
	Most                              int
}

// Has says whether a topping is on it.
func (d dishPage) Has(topping string) bool { return slices.Contains(d.Dish.Toppings, topping) }

// Preview is the dish with what isn't picked yet filled in, so that every
// pick shows.
func (d dishPage) Preview() Dish {
	out := d.Dish
	if out.Colour == "" && out.Food != "" {
		out.Colour = "gold"
	}
	if out.Food == "" && out.Colour != "" {
		out.Food = "soup"
	}
	out.Toppings = out.Toppings[:min(len(out.Toppings), MostToppings)]
	return out
}

// dishSent is the dish picked in a form. Its toppings are drawn in order,
// so those of was, which it had, come first and in theirs.
func dishSent(v url.Values, was []string) Dish {
	d := Dish{Vessel: v.Get("vessel"), Food: v.Get("food"), Colour: v.Get("colour")}
	for _, t := range slices.Concat(was, Toppings) {
		if slices.Contains(v["topping"], t) && !slices.Contains(d.Toppings, t) {
			d.Toppings = append(d.Toppings, t)
		}
	}
	return d
}

func (s *pages) dishForm(w http.ResponseWriter, r *http.Request, rec Recipe, d Dish, refused error) {
	page := &web.Page{
		Title: s.Printer(r).T("cooking.change_dish"), Tab: home, Back: &web.Link{URL: Path(rec.ID, rec.Title), Label: rec.Title},
		Data: dishPage{
			URL: fmt.Sprintf("/cooking/r/%d/dish", rec.ID), Dish: d,
			Vessels: Vessels, Foods: Foods, Colours: Colours, Toppings: Toppings, Most: MostToppings,
		},
	}
	if refused != nil {
		s.FormError(w, r, refused, "cooking/dish", page)
		return
	}
	s.Render(w, r, http.StatusOK, "cooking/dish", page)
}

// dishOpen shows the recipe's dish, or the one in the address: what the
// page asks for as someone picks.
func (s *pages) dishOpen(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Recipe(r.Context(), recipeID(r), 0)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d := rec.Dish
	if q := r.URL.Query(); len(q) > 0 {
		d = dishSent(q, d.Toppings)
	}
	s.dishForm(w, r, rec, d, nil)
}

func (s *pages) dishSave(w http.ResponseWriter, r *http.Request) {
	err := s.change(w, r, func(to *Details) { to.Dish = dishSent(r.PostForm, to.Dish.Toppings) })
	if err == nil {
		return
	}
	rec, missing := s.Recipe(r.Context(), recipeID(r), 0)
	if missing != nil {
		s.Fail(w, r, missing)
		return
	}
	s.dishForm(w, r, rec, dishSent(r.PostForm, rec.Dish.Toppings), err)
}

func (s *pages) noteAdd(w http.ResponseWriter, r *http.Request) {
	sent := s.sent.of(r)
	sent.Lock()
	defer sent.Unlock()
	if !sent.saved {
		action, err := s.AddNote(r.Context(), s.By(r), recipeID(r), r.PostForm.Get("text"))
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		sent.saved, sent.action = true, action
	}
	s.toast(w, r, sent.action)
	web.SeeOther(w, r, Path(recipeID(r), ""))
}

// notePage is a comment on a recipe, to change it.
type notePage struct {
	URL, Was, Text string // Was: what the form started from
	Newer          bool   // someone changed it meanwhile, to Was
}

// noteOf is the comment an address names, and where its recipe is.
func (s *pages) noteOf(r *http.Request) (n Note, of web.Link, err error) {
	id, _ := web.PathID(r, "note")
	n, rec, err := s.Note(r.Context(), id)
	return n, web.Link{URL: Path(rec.ID, rec.Title), Label: rec.Title}, err
}

func (s *pages) noteForm(w http.ResponseWriter, r *http.Request, status int, of web.Link, d notePage) {
	s.Render(w, r, status, "cooking/note", &web.Page{
		Title: s.Printer(r).T("cooking.edit_note"), Tab: home, Back: &of, Data: d,
	})
}

func (s *pages) noteOpen(w http.ResponseWriter, r *http.Request) {
	n, of, err := s.noteOf(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.noteForm(w, r, http.StatusOK, of, notePage{URL: noteURL(n.ID), Was: n.Text, Text: n.Text})
}

func noteURL(note int64) string { return fmt.Sprintf("/cooking/notes/%d", note) }

// noteSave changes a comment, or removes it when it's left empty.
func (s *pages) noteSave(w http.ResponseWriter, r *http.Request) {
	n, of, err := s.noteOf(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	to := r.PostForm.Get("text")
	if r.PostForm.Has("remove") {
		to = ""
	}
	was := n.Text
	if r.PostForm.Has("was") {
		was = text(r.PostForm.Get("was"))
	}
	action, err := s.EditNote(r.Context(), s.By(r), n.ID, was, to)
	if errors.Is(err, house.ErrChanged) {
		if n, of, err = s.noteOf(r); err == nil {
			if to == "" { // to remove, not one to write
				to = n.Text
			}
			s.noteForm(w, r, http.StatusConflict, of, notePage{URL: noteURL(n.ID), Was: n.Text, Text: to, Newer: true})
			return
		}
	}
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.toast(w, r, action)
	web.SeeOther(w, r, of.URL)
}
