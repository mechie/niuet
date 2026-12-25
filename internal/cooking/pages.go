package cooking

import (
	"crypto/rand"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web"
)

//go:embed templates/*.html
var templateFS embed.FS

func templates() fs.FS {
	sub, _ := fs.Sub(templateFS, "templates")
	return sub
}

const home = "/cooking" // the recipes' tab

var pageTypes = map[string]reflect.Type{
	"recipes":  reflect.TypeFor[recipesPage](),
	"cook":     reflect.TypeFor[cookPage](),
	"recipe":   reflect.TypeFor[recipePage](),
	"versions": reflect.TypeFor[versionsPage](),
	"write":    reflect.TypeFor[writePage](),
	"dish":     reflect.TypeFor[dishPage](),
	"note":     reflect.TypeFor[notePage](),
}

func funcs(p *i18n.Printer) template.FuncMap {
	return template.FuncMap{
		"catFace": catFace, "dogFace": dogFace, "half": drawHalf,
		"starLabel": func(s Score) string { return starLabel(p, s) },
		"dish":      func(d Dish, id string) template.HTML { return d.Draw(id) },
		"topping":   drawTopping, "colour": drawColour,
		"vessel":  func(v string) Dish { return Dish{Vessel: v} },
		"food":    func(f string) Dish { return Dish{Vessel: "plate", Food: f, Colour: "gold"} },
		"noteURL": noteURL,
		"stars":   func(s Score) template.HTML { return drawStars(s, starLabel(p, s)) },
		"join":    func(v []string) string { return strings.Join(v, ", ") },
		"minutes": func(n int) string { return minutes(p, n) },
	}
}

func starLabel(p *i18n.Printer, s Score) string {
	if s == 2 {
		return p.T("cooking.star")
	}
	return p.T("cooking.stars", p.Number(s.Stars()))
}

// minutes is a time as people say it: "55 min", "1 h 20 min".
func minutes(p *i18n.Printer, n int) string {
	switch h, m := n/60, n%60; {
	case h == 0:
		return p.T("cooking.min", m)
	case m == 0:
		return p.T("cooking.hours", h)
	default:
		return p.T("cooking.hours", h) + " " + p.T("cooking.min", m)
	}
}

func routes(a *web.App, mux web.Router) {
	p := &pages{App: a, Store: &Store{House: a.House}}
	mux.HandleFunc("GET "+home, p.recipes)
	mux.HandleFunc("GET /cooking/r/{recipe}", p.recipe)
	mux.HandleFunc("GET /cooking/r/{recipe}/versions", p.versions)
	mux.HandleFunc("POST /cooking/r/{recipe}/restore", p.restore)
	p.cookRoutes(mux)
	p.writeRoutes(mux)
}

type pages struct {
	*web.App
	*Store
	sent sentForms
}

// recipeID reads the number a recipe's address starts with: "4-slug".
func recipeID(r *http.Request) int64 {
	n, _, _ := strings.Cut(r.PathValue("recipe"), "-")
	id, _ := strconv.ParseInt(n, 10, 64)
	return id
}

type recipesPage struct {
	Text    string
	Status  Status
	Tag     string
	Filters []filter
	Rows    []recipeRow
	// None is what to say when there are no rows; Any, whether there's
	// a recipe at all.
	None string
	Any  bool
	Drop string // the same search without the tag
}

type filter struct {
	Label, URL string
	On         bool
}

type recipeRow struct {
	Summary
	URL   string
	Stars Score // 0: nobody rated it
}

// within finds a time in a search: "chicken, 15 minutes", "1 h 15 min",
// "1h30", "1.5 hours".
var within = regexp.MustCompile(`(?i)(?:\b(\d{1,2})(?:([.,]\d{1,2})| ?([½¼¾]))?|([½¼¾]))[ -]?h` +
	`(?: ?([0-5]\d)(?:[ -]?min(?:s|ut[eo]?s?)?)?\b|(?:(?:ou)?rs?|or[ae]s?)?\b(?:,? ?(?:(?:and|i|y) )?(\d{1,4})[ -]?min(?:s|ut[eo]?s?)?\b)?)` +
	`|\b(\d{1,4})[ -]?min(?:s|ut[eo]?s?)?\b`)

// Typed is the Query for what someone types in the search box: words,
// and a time it should take at most.
func Typed(text string) Query {
	q := Query{Text: text}
	m := within.FindStringSubmatchIndex(text)
	if m == nil {
		return q
	}
	group := func(i int) string {
		if m[2*i] < 0 {
			return ""
		}
		return text[m[2*i]:m[2*i+1]]
	}
	hours := amount.Parse(strings.TrimSpace(group(1) + group(2) + group(3) + group(4))).Low
	minutes, _ := strconv.Atoi(group(5) + group(6) + group(7)) // one of them, or none
	q.Within = int(math.Round(hours*60)) + minutes
	q.Text, q.Title = text[:m[0]]+" "+text[m[1]:], text
	return q
}

func (s *pages) recipes(w http.ResponseWriter, r *http.Request) {
	p, v := s.Printer(r), r.URL.Query()
	d := recipesPage{Text: strings.TrimSpace(v.Get("q")), Status: Status(v.Get("status")), Tag: v.Get("tag")}
	q := Typed(d.Text)
	if d.Status != "" {
		if !slices.Contains(Statuses(), d.Status) {
			s.NotFound(w, r)
			return
		}
		q.Status = []Status{d.Status}
	}
	if d.Tag != "" {
		q.Tags = []string{d.Tag}
	}
	found, err := s.Find(r.Context(), q)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	for _, f := range found {
		d.Rows = append(d.Rows, recipeRow{Summary: f, URL: Path(f.ID, f.Title), Stars: rounded(f.Rating)})
	}
	at := func(status Status, tag string) string {
		u := url.Values{}
		for k, val := range map[string]string{"q": d.Text, "status": string(status), "tag": tag} {
			if val != "" {
				u.Set(k, val)
			}
		}
		if len(u) == 0 {
			return home
		}
		return home + "?" + u.Encode()
	}
	for _, status := range append([]Status{""}, Statuses()...) {
		d.Filters = append(d.Filters, filter{Label: p.T("cooking.filter." + string(status)), URL: at(status, d.Tag), On: status == d.Status})
	}
	d.Drop = at(d.Status, "")
	d.Any = len(d.Rows) > 0 || d.Text != "" || d.Status != "" || d.Tag != ""
	if !d.Any { // or they're all archived
		put, err := s.Find(r.Context(), Query{Status: []Status{Archived}})
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		d.Any = len(put) > 0
	}
	switch {
	case !d.Any:
		d.None = p.T("cooking.none_yet")
	case d.Text != "":
		d.None = p.T("cooking.none_with", d.Text)
	default:
		d.None = p.T("cooking.none")
	}
	s.Render(w, r, http.StatusOK, "cooking/recipes", &web.Page{Title: p.T("cooking.recipes"), Tab: home, Data: d})
}

// rounded is an average as stars can show it.
func rounded(stars float64) Score { return Score(math.Round(stars)) }

type recipePage struct {
	Recipe
	URL    string
	Key    string // tells a new note's form from another, for sentForms
	Old    bool   // not the newest version
	Rating Score
	Rated  int // the version Rating is of
	// How much it makes, or how many times over it's made when it doesn't
	// say, with the addresses of less and more; "" at the ends.
	Makes, Fewer, More string
	Groups             []ingredientGroup
	Steps              [][]amount.Part
	Made               string // where to say how it went
	Times              int    // cooks of the version shown
	Unarchived         Status // what it is out of the archive
	Link               string
	LinkName           string // the site it's on
	CookRows           []cookRow
}

type ingredientGroup struct {
	Name  string
	Items []ingredientRow
}

type ingredientRow struct {
	Key           int // its place in the recipe
	Amount, Other string
	Ingredient
}

type cookRow struct {
	Cook
	Who   string
	URL   string
	Rated bool // by who's reading
}

// most is as much of a recipe as the page offers to scale to.
const most = 99

func (s *pages) recipe(w http.ResponseWriter, r *http.Request) {
	p, v, me := s.Printer(r), r.URL.Query(), s.User(r).ID
	version, _ := strconv.Atoi(v.Get("version"))
	rec, err := s.Recipe(r.Context(), recipeID(r), max(version, 0))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d := recipePage{Recipe: rec, URL: Path(rec.ID, rec.Title), Key: rand.Text(), Old: rec.Version.Number != rec.Current}
	stars, of := rating(rec.Cooks)
	d.Rating, d.Rated, d.Made = rounded(stars), of, madeURL(d.URL, version)

	d.Unarchived = Queued
	if len(rec.Cooks) > 0 {
		// The last one that was rated says it.
		last := max(0, slices.IndexFunc(rec.Cooks, func(c Cook) bool { return len(c.Ratings) > 0 }))
		d.Unarchived = earned(rec.Cooks[last].Ratings)
	}

	want, _ := strconv.Atoi(v.Get("for"))
	factor := d.scale(p, want)
	for i, g := range rec.Version.Ingredients {
		if n := len(d.Groups); n == 0 || d.Groups[n-1].Name != g.Section {
			d.Groups = append(d.Groups, ingredientGroup{Name: g.Section})
		}
		much := g.Scaled(factor)
		row := ingredientRow{Key: i, Ingredient: g, Amount: much.Show(p)}
		if much.Converts() {
			row.Other = much.Convert().Show(p)
		}
		items := &d.Groups[len(d.Groups)-1].Items
		*items = append(*items, row)
	}
	for _, step := range rec.Version.Steps {
		d.Steps = append(d.Steps, amount.Temperatures(step))
	}
	if u, err := url.Parse(rec.Source); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		d.Link, d.LinkName = rec.Source, strings.TrimPrefix(u.Hostname(), "www.")
	}
	for _, c := range rec.Cooks {
		if c.Version == rec.Version.Number {
			d.Times++
		}
		d.CookRows = append(d.CookRows, cookRow{
			Cook: c, Who: names(p, c.By), URL: cookURL(c.ID),
			Rated: slices.ContainsFunc(c.Ratings, func(g Rating) bool { return g.User == me }),
		})
	}
	s.Render(w, r, http.StatusOK, "cooking/recipe", &web.Page{
		Title: rec.Title, Tab: home, Back: &web.Link{URL: home, Label: p.T("cooking.recipes")}, Data: d,
	})
}

// scale fills in how much the page is for, want or what the recipe says,
// and returns how many times the recipe that is. Its links stay on the
// version shown, or a new one's ingredients would join this one's steps.
func (d *recipePage) scale(p *i18n.Printer, want int) float64 {
	y := d.Recipe.Version.Yield
	base := y.Low
	if base == 0 {
		base = 1
	}
	now := base
	if want >= 1 && want <= most {
		now = float64(want)
	}
	factor := now / base
	n := amount.Number(p, now)
	if y.High > 0 {
		n += "–" + amount.Number(p, amount.Amount{Low: y.High}.Scale(factor).Low)
	}
	switch {
	case y.Low == 0:
		d.Makes = p.T("cooking.times", n)
	case y.Unit == "":
		d.Makes = p.T("cooking.serves", n)
	default:
		d.Makes = p.T("cooking.makes", n, y.Unit)
	}
	to := func(n float64) string {
		if n != base && (n < 1 || n > most) {
			return ""
		}
		u := url.Values{"version": {strconv.Itoa(d.Recipe.Version.Number)}}
		if n != base {
			u.Set("for", strconv.Itoa(int(n)))
		}
		return d.URL + "?" + u.Encode()
	}
	// In whole numbers, stopping at what the recipe makes on the way.
	fewer, more := min(math.Ceil(now)-1, most), math.Floor(now)+1
	if now > base && base > fewer && base <= most {
		fewer = base
	}
	if now < base && (base < more || more > most) {
		more = base
	}
	d.Fewer, d.More = to(fewer), to(more)
	return factor
}

// rating is the average score of the newest version anyone rated, and
// which that is; 0 when nobody has.
func rating(cooks []Cook) (stars float64, version int) {
	var rs []Rating
	for _, c := range cooks {
		if len(c.Ratings) == 0 || c.Version < version {
			continue
		}
		if c.Version > version {
			rs, version = nil, c.Version
		}
		rs = append(rs, c.Ratings...)
	}
	return average(rs), version
}

// names is who cooked: "Alex and Sam".
func names(p *i18n.Printer, by []house.User) string {
	var b strings.Builder
	for i, u := range by {
		switch {
		case i == 0:
		case i == len(by)-1:
			b.WriteString(" " + p.T("cooking.and") + " ")
		default:
			b.WriteString(", ")
		}
		b.WriteString(u.Name)
	}
	return b.String()
}

type versionsPage struct {
	URL  string
	Rows []versionRow
}

type versionRow struct {
	Version
	On     string // when it was written
	Newest bool
	Times  int // cooks of it
	Rating Score
	URL    string
	Lines  []changeLine
	Others []string // what else changed
}

// A changeLine is an ingredient that changed: From "" for a new one, To ""
// for one that's gone.
type changeLine struct{ Name, From, To string }

func (s *pages) versions(w http.ResponseWriter, r *http.Request) {
	p, id := s.Printer(r), recipeID(r)
	rec, err := s.Recipe(r.Context(), id, 0)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	all, err := s.Versions(r.Context(), id)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d, loc := versionsPage{URL: Path(id, rec.Title)}, s.Today(r).Location()
	for i, v := range all {
		row := versionRow{Version: v, On: day(p, v.At, loc), Newest: i == 0, URL: fmt.Sprintf("%s?version=%d", d.URL, v.Number)}
		var rs []Rating
		for _, c := range rec.Cooks {
			if c.Version == v.Number {
				row.Times++
				rs = append(rs, c.Ratings...)
			}
		}
		row.Rating = rounded(average(rs))
		// One that went back to another is that one; it needs no list.
		if i+1 < len(all) && v.Restores == 0 {
			row.Lines, row.Others = changes(p, Compare(all[i+1].Content, v.Content))
		}
		d.Rows = append(d.Rows, row)
	}
	s.Render(w, r, http.StatusOK, "cooking/versions", &web.Page{
		Title: p.T("cooking.versions"), Tab: home, Back: &web.Link{URL: d.URL, Label: rec.Title}, Data: d,
	})
}

// changes words a comparison: a line for each ingredient, and what else
// changed.
func changes(p *i18n.Printer, c Comparison) (lines []changeLine, others []string) {
	// How much of it, and what's said about it if that's what changed.
	much := func(g, other *Ingredient) string {
		if g == nil {
			return ""
		}
		s := g.Amount.Show(p)
		if s == "" {
			s = p.T("cooking.some")
		}
		if other != nil && g.Note != other.Note && g.Note != "" {
			s += ", " + g.Note
		}
		return s
	}
	for _, g := range c.Ingredients {
		l := changeLine{Name: g.Name(), From: much(g.From, g.To), To: much(g.To, g.From)}
		if l.From != l.To {
			lines = append(lines, l)
		}
		if g.From == nil || g.To == nil {
			continue
		}
		moved := g.From.Section != g.To.Section
		if moved {
			others = append(others, p.T("cooking.changed.ingredient", l.Name))
		}
		// It's optional now, say.
		if g.From.Optional != g.To.Optional || g.From.Fixed != g.To.Fixed || g.From.WhyFixed != g.To.WhyFixed || l.From == l.To && !moved {
			others = append(others, p.T("cooking.changed.details", l.Name))
		}
	}
	if n := len(c.Steps); n > 0 {
		others = append(others, p.N("cooking.changed.steps", n))
	}
	for id, changed := range map[string]bool{"yield": c.Yield, "time": c.Time, "tips": c.Tips, "order": c.Order} {
		if changed {
			others = append(others, p.T("cooking.changed."+id))
		}
	}
	slices.Sort(others)
	return lines, others
}

func (s *pages) restore(w http.ResponseWriter, r *http.Request) {
	version, _ := strconv.Atoi(r.PostForm.Get("version"))
	if version < 1 {
		s.NotFound(w, r)
		return
	}
	saved, err := s.Restore(r.Context(), s.By(r), recipeID(r), version)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.toast(w, r, saved.Action)
	web.Redirect(w, r, Path(saved.Recipe, ""))
}

// toast says what an action did, with its Undo. Of one undone since, as
// when its form is sent again, it says that instead.
func (s *pages) toast(w http.ResponseWriter, r *http.Request, action int64) {
	if action == 0 { // it changed nothing
		return
	}
	act, err := s.House.Action(r.Context(), action)
	if err == nil && act.UndoneBy != 0 {
		action = act.UndoneBy
		act, err = s.House.Action(r.Context(), action)
	}
	if err == nil {
		s.Toast(w, action, act.Kind, act.Subject)
	}
}

// day is when something was written, where the reader is.
func day(p *i18n.Printer, at time.Time, loc *time.Location) string {
	return p.Date(fuzzy.DayOf(at.In(loc)))
}
