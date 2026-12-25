package notes

import (
	"crypto/rand"
	"embed"
	"errors"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/mechie/butaca/kit/markdown"

	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web"
)

// Section is notes, for the app.
func Section() web.Section {
	return web.Section{
		Name:      "notes",
		Templates: templates(),
		Pages: map[string]reflect.Type{
			"notes":    reflect.TypeFor[notesPage](),
			"note":     reflect.TypeFor[notePage](),
			"write":    reflect.TypeFor[writePage](),
			"versions": reflect.TypeFor[versionsPage](),
			"photo":    reflect.TypeFor[photoPage](),
		},
		Funcs: func(*i18n.Printer) template.FuncMap {
			return template.FuncMap{
				"markdown": markdown.Render, "excerpt": func(s string) string { return excerpt(s, 280) }, "noteURL": noteURL,
			}
		},
		Routes:   routes,
		Tabs:     []web.Tab{{Path: home, Label: "notes.title", Icon: "notes"}},
		Messages: Messages,
		Kinds: []string{"note.add", "note.edit", "note.pin", "note.unpin", "note.archive", "note.unarchive", "note.restore", "note.delete",
			"note.photo.add", "note.photo.edit", "note.photo.remove"},
		Export:       Export,
		Tools:        Tools,
		Instructions: instructions,
	}
}

//go:embed templates/*.html
var templateFS embed.FS

func templates() fs.FS {
	sub, _ := fs.Sub(templateFS, "templates")
	return sub
}

const home = "/notes"

func noteURL(id int64) string { return home + "/" + strconv.FormatInt(id, 10) }

var (
	ends = regexp.MustCompile(`<br>|</(p|li|blockquote)>(</(ul|ol|blockquote)>)?`)
	tags = regexp.MustCompile(`<[^>]*>`)
	list = regexp.MustCompile(`<(?:(ul|ol)(?: start="(\d+)")?|/(?:ul|ol)|(li))>`)
)

// plain is what's written in HTML.
func plain(s string) string { return html.UnescapeString(tags.ReplaceAllString(s, "")) }

// bulleted is HTML with "• " or its number at the start of each item.
func bulleted(s string) string {
	var next []int // the number of the next item of each list it's in, -1: a bullet
	return list.ReplaceAllStringFunc(s, func(tag string) string {
		m := list.FindStringSubmatch(tag)
		switch {
		case m[1] == "ul":
			next = append(next, -1)
		case m[1] == "ol":
			start, err := strconv.Atoi(m[2])
			if err != nil {
				start = 1
			}
			next = append(next, start)
		case len(next) == 0:
		case m[3] == "": // it ends
			next = next[:len(next)-1]
		case next[len(next)-1] >= 0:
			next[len(next)-1]++
			return strconv.Itoa(next[len(next)-1]-1) + ". "
		default:
			return "• "
		}
		return ""
	})
}

// excerpt is how a note starts, as plain text: up to n characters of it,
// without what Markdown has it look like.
func excerpt(text string, n int) string {
	out := strings.TrimSpace(plain(ends.ReplaceAllString(bulleted(string(markdown.Render(text))), "\n")))
	if r := []rune(out); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return out
}

type pages struct {
	*web.App
	*Store
	sent web.SentForms
}

func routes(a *web.App, mux web.Router) {
	p := &pages{App: a, Store: &Store{House: a.House}}
	mux.HandleFunc("GET /notes", p.notes)
	mux.HandleFunc("GET /notes/archived", p.notes)
	mux.HandleFunc("GET /notes/new", p.newForm)
	mux.HandleFunc("POST /notes/new", p.newSave)
	mux.HandleFunc("GET /notes/{note}", p.note)
	mux.HandleFunc("POST /notes/{note}", p.set)
	mux.HandleFunc("GET /notes/{note}/edit", p.editForm)
	mux.HandleFunc("POST /notes/{note}/edit", p.editSave)
	mux.HandleFunc("GET /notes/{note}/versions", p.versions)
	mux.HandleFunc("POST /notes/{note}/restore", p.restore)
	mux.HandleFunc("POST /notes/{note}/delete", p.remove)
	mux.HandleFunc("POST /notes/{note}/photos", p.photoAdd)
	mux.HandleFunc("GET /notes/{note}/photos/{photo}", p.photoOpen)
	mux.HandleFunc("POST /notes/{note}/photos/{photo}", p.photoSave)
}

// noteID is the note an address names; 0, which is nobody's, for what
// isn't a number.
func noteID(r *http.Request) int64 {
	id, _ := web.PathID(r, "note")
	return id
}

type notesPage struct {
	URL      string
	Text     string
	Archived bool
	Any      bool // there's a note at all
	Notes    []Note
}

func (s *pages) notes(w http.ResponseWriter, r *http.Request) {
	p := s.Printer(r)
	d := notesPage{URL: home, Text: r.URL.Query().Get("q"), Archived: r.URL.Path != home}
	page := &web.Page{Title: p.T("notes.title"), Tab: home}
	if d.Archived {
		d.URL += "/archived"
		page.Title, page.Back = p.T("notes.archived"), &web.Link{URL: home, Label: p.T("notes.title")}
	}
	found, err := s.Find(r.Context(), d.Text, d.Archived)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d.Notes, d.Any = found, len(found) > 0 || d.Text != ""
	page.Data = d
	s.Render(w, r, http.StatusOK, "notes/notes", page)
}

type notePage struct {
	URL  string
	Key  string // tells the form for photos from others, for web.SentForms
	Note Note
	Old  bool // an earlier version
	On   string
}

func (s *pages) note(w http.ResponseWriter, r *http.Request) {
	version, _ := strconv.Atoi(r.URL.Query().Get("version"))
	n, err := s.Note(r.Context(), noteID(r), max(version, 0))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	p := s.Printer(r)
	d := notePage{URL: noteURL(n.ID), Key: rand.Text(), Note: n, Old: n.Number != n.Current, On: s.on(r, n)}
	back := &web.Link{URL: home, Label: p.T("notes.title")}
	if d.Old {
		back = &web.Link{URL: d.URL, Label: n.Title}
	}
	s.Render(w, r, http.StatusOK, "notes/note", &web.Page{Title: n.Title, Tab: home, Back: back, Data: d})
}

// on is the day a version was written, where the reader is.
func (s *pages) on(r *http.Request, n Note) string {
	return s.Printer(r).Date(fuzzy.DayOf(n.At.In(s.Today(r).Location())))
}

type writePage struct {
	URL     string
	Key     string // tells the form from another, for web.SentForms
	Content Content
	Colour  string
	Was     string // the colour when it was opened
	Colours []string
	Base    int  // the version it starts from; 0: a new note
	Newer   bool // someone has saved another since
	Gone    bool // someone has deleted it
}

func (s *pages) newForm(w http.ResponseWriter, r *http.Request) {
	s.write(w, r, Note{}, writePage{}, nil)
}

// write shows the form for n, or a new note, as d has it.
func (s *pages) write(w http.ResponseWriter, r *http.Request, n Note, d writePage, refused error) {
	p := s.Printer(r)
	page := &web.Page{Title: p.T("notes.new"), Tab: home, Back: &web.Link{URL: home, Label: p.T("notes.title")}}
	d.URL, d.Key, d.Colours = home+"/new", rand.Text(), Colours
	if n.ID != 0 {
		d.URL = noteURL(n.ID) + "/edit"
		page.Title, page.Back = p.T("notes.edit"), &web.Link{URL: noteURL(n.ID), Label: n.Title}
	}
	status := http.StatusOK
	if errors.Is(refused, house.ErrChanged) {
		// Saving again is over that one, which is kept.
		d.Base, d.Newer, status, refused = n.Current, true, http.StatusConflict, nil
	}
	if errors.Is(refused, house.ErrNotFound) { // what was written can still be a note
		d.Base, d.Gone, status, refused = 0, true, http.StatusConflict, nil
	}
	page.Data = d
	if refused != nil {
		s.FormError(w, r, refused, "notes/write", page)
		return
	}
	s.Render(w, r, status, "notes/write", page)
}

// written is what a note's form says.
func written(r *http.Request) writePage {
	base, _ := strconv.Atoi(r.PostForm.Get("base"))
	return writePage{Content: Content{r.PostForm.Get("title"), r.PostForm.Get("text")}, Colour: r.PostForm.Get("colour"), Was: r.PostForm.Get("was"), Base: base}
}

func (s *pages) newSave(w http.ResponseWriter, r *http.Request) {
	d, sent := written(r), s.sent.Of(r)
	sent.Lock()
	defer sent.Unlock()
	if sent.Saved {
		s.Did(w, r, sent.Action)
		web.SeeOther(w, r, sent.To)
		return
	}
	id, action, err := s.Add(r.Context(), s.By(r), Details{Colour: d.Colour}, d.Content)
	if err != nil {
		s.write(w, r, Note{}, d, err)
		return
	}
	sent.Saved, sent.Action, sent.To = true, action, noteURL(id)
	s.Did(w, r, action)
	web.SeeOther(w, r, sent.To)
}

func (s *pages) editForm(w http.ResponseWriter, r *http.Request) {
	n, err := s.Note(r.Context(), noteID(r), 0)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.write(w, r, n, writePage{Content: n.Content, Colour: n.Colour, Was: n.Colour, Base: n.Number}, nil)
}

func (s *pages) editSave(w http.ResponseWriter, r *http.Request) {
	d := written(r)
	n, err := s.Note(r.Context(), noteID(r), 0)
	if errors.Is(err, house.ErrNotFound) && d.Content != (Content{}) {
		s.write(w, r, Note{}, d, err)
		return
	}
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	action, err := s.Edit(r.Context(), s.By(r), n.ID, d.Base, func(det *Details, c *Content) {
		*c = d.Content
		if d.Colour != d.Was || !r.PostForm.Has("was") {
			det.Colour = d.Colour
		}
	})
	if errors.Is(err, house.ErrChanged) { // maybe since it was read above
		if n, err = s.Note(r.Context(), n.ID, 0); err == nil {
			err = house.ErrChanged
		}
	}
	if errors.Is(err, house.ErrNotFound) {
		n = Note{}
	}
	if err != nil {
		s.write(w, r, n, d, err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, noteURL(n.ID))
}

// did says what an action did and goes to next, or fails.
func (s *pages) did(w http.ResponseWriter, r *http.Request, action int64, err error, next string) {
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, next)
}

// set pins or archives a note, or the other way around.
func (s *pages) set(w http.ResponseWriter, r *http.Request) {
	id, f := noteID(r), r.PostForm
	action, err := s.Edit(r.Context(), s.By(r), id, 0, func(d *Details, _ *Content) {
		if f.Has("pinned") {
			d.Pinned = f.Get("pinned") == "yes"
		}
		if f.Has("archived") {
			d.Archived = f.Get("archived") == "yes"
		}
	})
	next := noteURL(id)
	if f.Get("archived") == "yes" {
		next = home
	}
	s.did(w, r, action, err, next)
}

type versionsPage struct {
	URL  string
	Rows []versionRow // the newest first
}

type versionRow struct {
	Note
	On, URL string
}

func (s *pages) versions(w http.ResponseWriter, r *http.Request) {
	all, err := s.Versions(r.Context(), noteID(r))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d := versionsPage{URL: noteURL(all[0].ID)}
	for _, n := range all {
		d.Rows = append(d.Rows, versionRow{Note: n, On: s.on(r, n), URL: fmt.Sprintf("%s?version=%d", d.URL, n.Number)})
	}
	s.Render(w, r, http.StatusOK, "notes/versions", &web.Page{
		Title: s.Printer(r).T("notes.versions"), Tab: home, Back: &web.Link{URL: d.URL, Label: all[0].Title}, Data: d,
	})
}

func (s *pages) restore(w http.ResponseWriter, r *http.Request) {
	version, _ := strconv.Atoi(r.PostForm.Get("version"))
	if version < 1 {
		s.NotFound(w, r)
		return
	}
	action, err := s.Restore(r.Context(), s.By(r), noteID(r), version)
	s.did(w, r, action, err, noteURL(noteID(r)))
}

func (s *pages) remove(w http.ResponseWriter, r *http.Request) {
	action, err := s.Delete(r.Context(), s.By(r), noteID(r))
	s.did(w, r, action, err, home)
}
