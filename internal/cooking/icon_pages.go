package cooking

import (
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web"
)

const iconsURL = "/cooking/icons"

func (s *pages) iconRoutes(mux web.Router) {
	mux.HandleFunc("GET /cooking/r/{recipe}/contains", s.contains)
	mux.HandleFunc("POST /cooking/r/{recipe}/contains", s.containsSave)
	mux.HandleFunc("GET /cooking/icons", s.icons)
	mux.HandleFunc("POST /cooking/icons", s.iconsShow)
	mux.HandleFunc("GET /cooking/icons/own", s.icon)
	mux.HandleFunc("POST /cooking/icons/own", s.iconSave)
	mux.HandleFunc("POST /cooking/icons/own/remove", s.iconRemove)
}

// Art is what an icon is drawn as.
func (i Icon) Art() string {
	if i.Own() {
		return i.Drawing
	}
	return i.Code
}

func iconName(p *i18n.Printer, i Icon) string {
	if i.Own() {
		return i.Name
	}
	return p.T("cooking.icon." + i.Code)
}

// An iconChoice is an icon to pick, or not.
type iconChoice struct {
	Icon
	Label string
	On    bool
}

// An iconRow is an icon on a recipe.
type iconRow struct {
	Contained
	Label string
	Of    []string // the names of who never eats something it could be
	Never []string // that they don't, in words
}

func iconRows(p *i18n.Printer, c Contents) []iconRow {
	var out []iconRow
	for _, i := range c.Has {
		row := iconRow{Contained: i, Label: iconName(p, i.Icon)}
		if strings.EqualFold(row.From, row.Label) {
			row.From = "" // "Milk milk"
		}
		for _, t := range i.Never {
			if t.User == 0 {
				row.Never = append(row.Never, p.T("cooking.never_here", t.Subject))
				continue
			}
			row.Never = append(row.Never, p.T("cooking.never_eats", t.Who, t.Subject))
			if !slices.Contains(row.Of, t.Who) {
				row.Of = append(row.Of, t.Who)
			}
		}
		out = append(out, row)
	}
	return out
}

// vegetarianFilter picks meat and fish, or puts them back, codes being
// what's left out then.
type vegetarianFilter struct {
	filter
	Ticks string // the codes it's about, for app.js
	codes []string
}

func vegetarian(p *i18n.Printer, left []string) vegetarianFilter {
	f := vegetarianFilter{filter: filter{Label: p.T("cooking.vegetarian"), On: true}, Ticks: strings.Join(notVegetarian, " ")}
	var more []string
	for _, code := range notVegetarian { // hidden ones too
		if !slices.Contains(left, code) {
			f.On, more = false, append(more, code)
		}
	}
	if f.On {
		f.codes = slices.DeleteFunc(slices.Clone(left), func(code string) bool { return slices.Contains(notVegetarian, code) })
	} else {
		f.codes = append(slices.Clone(left), more...)
	}
	return f
}

// containsPage is where a person checks what's in a recipe.
type containsPage struct {
	URL     string
	Version int
	Rows    []iconRow
	More    []iconChoice // the other icons
}

func (s *pages) contains(w http.ResponseWriter, r *http.Request) {
	p := s.Printer(r)
	version, _ := strconv.Atoi(r.URL.Query().Get("version"))
	rec, err := s.Recipe(r.Context(), recipeID(r), max(version, 0))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	own, hidden, err := s.OwnIcons(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	at := Path(rec.ID, rec.Title)
	d := containsPage{URL: at + "/contains", Version: rec.Version.Number, Rows: iconRows(p, rec.Contents)}
	for _, i := range (iconSet{own: own, hidden: hidden}).shown() {
		if !slices.ContainsFunc(d.Rows, func(row iconRow) bool { return row.Code == i.Code }) {
			d.More = append(d.More, iconChoice{Icon: i, Label: iconName(p, i)})
		}
	}
	s.Render(w, r, http.StatusOK, "cooking/contains", &web.Page{
		Title: p.T("cooking.in_it"), Tab: home, Back: &web.Link{URL: versionURL(at, rec), Label: rec.Title}, Data: d,
	})
}

// versionURL is a recipe's page, on the version it was read as.
func versionURL(at string, rec Recipe) string {
	if rec.Version.Number == rec.Current {
		return at
	}
	return address(at, url.Values{"version": {strconv.Itoa(rec.Version.Number)}})
}

func (s *pages) containsSave(w http.ResponseWriter, r *http.Request) {
	version, _ := strconv.Atoi(r.PostForm.Get("version"))
	if version < 1 {
		s.NotFound(w, r)
		return
	}
	action, err := s.Check(r.Context(), s.By(r), recipeID(r), version, r.PostForm["shown"], r.PostForm["icon"])
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	rec, err := s.Recipe(r.Context(), recipeID(r), version)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, versionURL(Path(rec.ID, rec.Title), rec))
}

// iconsPage is which icons recipes have here.
type iconsPage struct {
	Icons []iconChoice // On: they're shown
	Own   []Icon
}

func (s *pages) icons(w http.ResponseWriter, r *http.Request) {
	p := s.Printer(r)
	own, hidden, err := s.OwnIcons(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d := iconsPage{Own: own}
	for _, code := range Icons {
		i := Icon{Code: code}
		d.Icons = append(d.Icons, iconChoice{Icon: i, Label: iconName(p, i), On: !slices.Contains(hidden, code)})
	}
	s.Render(w, r, http.StatusOK, "cooking/icons", &web.Page{
		Title: p.T("cooking.icons"), Tab: kitchenTab, Back: &web.Link{URL: kitchenURL("tastes"), Label: p.T("cooking.kitchen")}, Data: d,
	})
}

func (s *pages) iconsShow(w http.ResponseWriter, r *http.Request) {
	action, err := s.ShowIcons(r.Context(), s.By(r), r.PostForm["icon"])
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, iconsURL)
}

// iconPage is the form for one of the house's own.
type iconPage struct {
	Key      string // tells the form from another, for web.SentForms
	Icon     Icon   // its Code is "" for a new one
	Words    string // with commas between them
	Drawings []iconChoice
}

func (s *pages) iconForm(w http.ResponseWriter, r *http.Request, i Icon, refused error) {
	p := s.Printer(r)
	d := iconPage{Key: rand.Text(), Icon: i, Words: strings.Join(i.Words, ", ")}
	for _, name := range Drawings {
		d.Drawings = append(d.Drawings, iconChoice{Icon: Icon{Code: name}, Label: p.T("cooking.drawing." + name), On: name == i.Drawing})
	}
	page := &web.Page{Title: p.T("cooking.icon_own"), Tab: kitchenTab, Back: &web.Link{URL: iconsURL, Label: p.T("cooking.icons")}, Data: d}
	if refused != nil {
		s.FormError(w, r, refused, "cooking/icon", page)
		return
	}
	s.Render(w, r, http.StatusOK, "cooking/icon", page)
}

// icon is the form for a new one, or with ?icon= the one there is.
func (s *pages) icon(w http.ResponseWriter, r *http.Request) {
	code, i := r.URL.Query().Get("icon"), Icon{Drawing: Drawings[0]}
	if code != "" {
		own, _, err := s.OwnIcons(r.Context())
		at := slices.IndexFunc(own, func(i Icon) bool { return i.Code == code })
		if err == nil && at < 0 {
			err = house.ErrNotFound
		}
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		i = own[at]
	}
	s.iconForm(w, r, i, nil)
}

func (s *pages) iconSave(w http.ResponseWriter, r *http.Request) {
	f := r.PostForm
	sent := s.sent.Of(r)
	sent.Lock()
	defer sent.Unlock()
	if !sent.Saved {
		i := Icon{Code: f.Get("icon"), Name: f.Get("name"), Drawing: f.Get("drawing"), Words: strings.Split(f.Get("words"), ",")}
		action, err := s.SaveIcon(r.Context(), s.By(r), i)
		if err != nil {
			if v := (*house.ValidationError)(nil); errors.As(err, &v) {
				s.iconForm(w, r, i, err)
				return
			}
			s.Fail(w, r, err)
			return
		}
		sent.Action, sent.Saved = action, true
	}
	s.Did(w, r, sent.Action)
	web.SeeOther(w, r, iconsURL)
}

func (s *pages) iconRemove(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PostForm.Get("icon"), 10, 64)
	action, err := s.RemoveIcon(r.Context(), s.By(r), id)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, iconsURL)
}
