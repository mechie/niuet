package cooking

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/web"
)

// stepsPage is a recipe one step at a time, for while it's being cooked.
type stepsPage struct {
	Recipe string // its page, for as many and of the same version
	scaling
	Groups     []ingredientGroup // all of them
	Step, Of   int
	Text       []amount.Part
	Needs      []ingredientRow // what the step uses
	Timers     []int           // in seconds
	Prev, Next string          // Next is where to say how it went, after the last
	Ahead      string          // the pages to have on the phone, for no signal
}

// Dots are the steps, each whether it's been got to.
func (d stepsPage) Dots() []bool {
	out := make([]bool, d.Of)
	for i := range d.Step {
		out[i] = true
	}
	return out
}

func (s *pages) steps(w http.ResponseWriter, r *http.Request) {
	p, v := s.Printer(r), r.URL.Query()
	version, _ := strconv.Atoi(v.Get("version"))
	rec, err := s.Recipe(r.Context(), recipeID(r), max(version, 0))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	step, _ := strconv.Atoi(v.Get("step"))
	d, recipe := stepsPage{Of: len(rec.Version.Steps)}, Path(rec.ID, rec.Title)
	if d.Of == 0 {
		s.NotFound(w, r)
		return
	}
	d.Step = min(max(step, 1), d.Of)
	// The version stays the one it started with, whatever is saved meanwhile.
	at, keep := recipe+"/steps", url.Values{"step": {strconv.Itoa(d.Step)}, "version": {strconv.Itoa(rec.Version.Number)}}
	want, _ := strconv.Atoi(v.Get("for"))
	d.scaling = scale(p, rec.Version.Yield, want, at, keep)
	d.Groups = grouped(p, rec.Version.Ingredients, d.factor)

	to := func(step int) string {
		d.keep.Set("step", strconv.Itoa(step))
		return address(at, d.keep)
	}
	here := to(d.Step)
	d.keep.Del("step")
	start := address(at, d.keep)
	// Only the addresses read ahead open without signal (sw.js), so any
	// other way of writing one leads to it.
	if asked := r.URL.RequestURI(); asked != here && asked != start {
		web.SeeOther(w, r, here)
		return
	}

	text := rec.Version.Steps[d.Step-1]
	d.Text, d.Timers = amount.Temperatures(text), amount.Times(text)
	var all []ingredientRow
	for _, g := range d.Groups {
		all = append(all, g.Items...)
	}
	for _, i := range used(text, rec.Version.Ingredients) {
		d.Needs = append(d.Needs, all[i])
	}
	if d.Step > 1 {
		d.Prev = to(d.Step - 1)
	}
	made := madeURL(recipe, rec.Version.Number)
	if d.Next = made; d.Step < d.Of {
		d.Next = to(d.Step + 1)
	}
	// So that starting again from there is of what's on the phone.
	back := url.Values{}
	if n := d.keep.Get("for"); n != "" {
		back.Set("for", n)
	}
	if rec.Version.Number != rec.Current {
		back.Set("version", strconv.Itoa(rec.Version.Number))
	}
	d.Recipe = address(recipe, back)
	// All it takes to cook it: the recipe, its way in, the steps and the end.
	ahead := []string{d.Recipe}
	for i := range d.Of {
		ahead = append(ahead, to(i+1))
	}
	d.Ahead = strings.Join(append(ahead, start, made), " ")
	s.Render(w, r, http.StatusOK, "cooking/steps", &web.Page{Title: rec.Title, Tab: home, Data: d, Full: true})
}
