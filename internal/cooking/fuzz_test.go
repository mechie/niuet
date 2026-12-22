package cooking

import (
	"fmt"
	"testing"

	"github.com/mechie/niuet/internal/i18n"
)

// What someone types for a recipe, saved and opened again, saves as the
// same.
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
		}
	})
}
