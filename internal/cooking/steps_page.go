package cooking

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/web"
)

// stepsPage is a recipe one step at a time, for while it's being cooked.
type stepsPage struct {
	URL string // the recipe's
	scaling
	Groups     []ingredientGroup // all of them
	Step, Of   int
	Text       []amount.Part
	Needs      []ingredientRow // what the step uses
	Timers     []int           // in seconds
	Prev, Next string          // Next is where to say how it went, after the last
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
	d := stepsPage{URL: Path(rec.ID, rec.Title), Of: len(rec.Version.Steps)}
	if d.Of == 0 {
		s.NotFound(w, r)
		return
	}
	d.Step = min(max(step, 1), d.Of)
	// The version stays the one it started with, whatever is saved meanwhile.
	at, keep := d.URL+"/steps", url.Values{"step": {strconv.Itoa(d.Step)}, "version": {strconv.Itoa(rec.Version.Number)}}
	want, _ := strconv.Atoi(v.Get("for"))
	d.scaling = scale(p, rec.Version.Yield, want, at, keep)
	d.Groups = grouped(p, rec.Version.Ingredients, d.factor)

	text := rec.Version.Steps[d.Step-1]
	d.Text, d.Timers = amount.Temperatures(text), amount.Times(text)
	var all []ingredientRow
	for _, g := range d.Groups {
		all = append(all, g.Items...)
	}
	for _, i := range used(text, rec.Version.Ingredients) {
		d.Needs = append(d.Needs, all[i])
	}
	to := func(step int) string {
		d.keep.Set("step", strconv.Itoa(step))
		return address(at, d.keep)
	}
	if d.Step > 1 {
		d.Prev = to(d.Step - 1)
	}
	if d.Next = madeURL(d.URL, rec.Version.Number); d.Step < d.Of {
		d.Next = to(d.Step + 1)
	}
	s.Render(w, r, http.StatusOK, "cooking/steps", &web.Page{Title: rec.Title, Tab: home, Data: d, Full: true})
}
