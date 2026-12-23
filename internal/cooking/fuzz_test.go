package cooking

import (
	"fmt"
	"slices"
	"testing"

	"github.com/mechie/niuet/internal/i18n"
)

// What someone types for a recipe, saved and opened again, saves as the
// same, and what's added to it changes nothing of the rest.
func FuzzWritten(f *testing.F) {
	f.Add("300 g lentils, rinsed (optional)\nSauce:\n- 2 tbsp of oil (always this much: it's for the pan)\n:\nsalt", "1. Fry.\n\n2. Rest.", "4-6 bowls")
	f.Add("sal, al gust", "Fry\nRest", "½")
	b, err := i18n.Merge(Messages)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, ingredients, steps, makes string) {
		for _, lang := range i18n.Locales() {
			p := b.For(lang)
			var r Recipe
			if err := (written{Ingredients: ingredients, Steps: steps, Makes: makes}).read(p, &r); err != nil {
				return
			}
			var err error
			if r.Version.Content, err = r.Version.Content.clean(); err != nil {
				return // it's refused
			}
			again := r
			err = write(p, r).read(p, &again)
			if err != nil || fmt.Sprintf("%+v", again.Version) != fmt.Sprintf("%+v", r.Version) {
				t.Fatalf("%s, %v: read\n%+v\nthen\n%+v\nfrom %+v", lang, err, r.Version, again.Version, write(p, r))
			}
			more := write(p, r)
			more.Ingredients += "\n1 new thing"
			more.Steps += "\n\nA new step."
			if err := more.read(p, &again); err != nil {
				t.Fatalf("%s: with more, %v", lang, err)
			}
			had, has := r.Version, again.Version
			if n := len(has.Ingredients); n != len(had.Ingredients)+1 || !slices.Equal(has.Ingredients[:n-1], had.Ingredients) || has.Ingredients[n-1].Name != "new thing" {
				t.Fatalf("%s: with one more ingredient,\n%+v\nis\n%+v\nfrom %q", lang, had.Ingredients, has.Ingredients, more.Ingredients)
			}
			if n := len(has.Steps); n != len(had.Steps)+1 || !slices.Equal(has.Steps[:n-1], had.Steps) {
				t.Fatalf("%s: with one more step, %q is %q, from %q", lang, had.Steps, has.Steps, more.Steps)
			}
		}
	})
}
