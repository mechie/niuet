package cooking

import (
	"strings"
	"testing"
)

func TestUsed(t *testing.T) {
	t.Parallel()
	in := []Ingredient{
		{Section: "Base", Name: "onions"}, {Section: "Base", Name: "olive oil"},
		{Section: "Spices", Name: "smoked paprika"}, {Section: "Spices", Name: "black pepper"},
		{Name: "dried black beans"}, {Name: "chopped tomatoes"}, {Name: "tomato paste"}, {Name: "red wine"}, {Name: "red wine vinegar"}, {Name: "&"},
	}
	for step, want := range map[string]string{
		"Fry the onion in the OIL.":         "onions, olive oil",
		"Stir in the spices.":               "smoked paprika, black pepper",
		"Add the beans.":                    "dried black beans",
		"Cook until black.":                 "",
		"Add black pepper.":                 "black pepper",
		"Add the tomatoes.":                 "chopped tomatoes, tomato paste",
		"Add the tomato paste.":             "tomato paste",
		"Pour in the wine.":                 "red wine, red wine vinegar",
		"Pour in the red wine.":             "red wine",
		"Finish with the vinegar & paprika": "smoked paprika, red wine vinegar",
		"":                                  "",
	} {
		var got []string
		for _, i := range used(step, in) {
			got = append(got, in[i].Name)
		}
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("%q uses %q, want %q", step, s, want)
		}
	}
}
