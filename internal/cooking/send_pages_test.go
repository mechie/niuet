package cooking

import (
	"encoding/xml"
	"html"
	"regexp"
	"testing"

	"github.com/mechie/niuet/internal/cooking/amount"
)

var writtenOut = regexp.MustCompile(`(?s)<textarea id="sent"[^>]*>(.*?)</textarea>`)

func TestSendPages(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	in := ingredients("150 g arborio rice", "1 shallot")
	in[1].Note = "diced"
	in = append(in, Ingredient{Name: "salt", Amount: amount.Amount{Text: "to taste"}}, Ingredient{Section: "On top", Name: "parmesan", Optional: true})
	id := add(t, b.s, Details{Title: "Mushroom risotto", Source: "Aunt Kim", Dish: Dish{Vessel: "bowl", Food: "soup", Colour: "red"}}, Content{
		Yield: Yield{Low: 2}, Total: 35, Active: 20, Tips: "Stir it often.", Ingredients: in, Steps: []string{"Fry the shallot.", "Add the rice & stock."},
	})
	b.cook(t, id, CookLog{Notes: "Too salty", Ratings: []Rating{{User: 1, Score: 7}}})
	b.edit(t, id, 1, "Drier", func(_ *Details, c *Content) {
		c.Steps = []string{"Boil it."}
		c.Active, c.Total = 15, 0
		c.Yield = Yield{}
	})

	const at = "/cooking/r/1-mushroom-risotto"
	says := func(query, want string) {
		t.Helper()
		m := writtenOut.FindStringSubmatch(b.Get(at + "/send?as=text&" + query).OK(200).Lacks("[cooking.").Body.String())
		if m == nil || html.UnescapeString(m[1]) != want {
			t.Errorf("%s: %q, want %q", query, m, want)
		}
	}
	says("version=1&for=4", `Mushroom risotto
Serves 4, 35 min

- 300 g arborio rice
- 2 shallot, diced
- salt, to taste

On top:
- parmesan (optional)

1. Fry the shallot.
2. Add the rice & stock.

Stir it often.
`)
	// One that doesn't say how much it makes doesn't say how many times over.
	const newest = `Mushroom risotto
15 min

- 300 g arborio rice
- 2 shallot, diced
- salt, to taste

On top:
- parmesan (optional)

1. Boil it.

Stir it often.
`
	says("for=2", newest)
	add(t, b.s, Details{Title: "Toast"}, Content{Yield: Yield{Low: 1, Unit: "slice"}})
	if m := writtenOut.FindStringSubmatch(b.Get("/cooking/r/2/send?as=text").Body.String()); m == nil || m[1] != "Toast\nMakes 1 slice\n" {
		t.Errorf("%q", m)
	}

	b.Get(at + "?version=1&for=4").Has(`href="` + at + `/send?for=4&amp;version=1" id="send"`).Lacks(at + "/edit")
	b.Get(at).Has(`href="`+at+`/send?version=2" id="send"`, at+"/edit")
	b.Get(at+"/send?version=1&for=4").OK(200).
		Has(`<strong class="much">300 g</strong> arborio rice, <strong class="much">2</strong> shallot (diced), salt, to taste<`, `<strong>On top:</strong> parmesan (optional)`, "Serves 4, 35 min",
			`<span>2.</span>`, `src="`+at+`/dish.svg"`, `data-name="mushroom-risotto.png"`,
			`href="`+at+`/send?as=text&amp;for=4&amp;version=1"`, `class="back" href="`+at+`?for=4&amp;version=1"`).
		Lacks("Too salty", "Aunt Kim", "Drier", "[cooking.", `class="stars"`, "<textarea")
	b.Get(at + "/send?version=1&for=4&as=text").Has(`href="` + at + `/send?for=4&amp;version=1"`).Lacks("<article")
	b.Get("/cooking/r/9/send").OK(404)
	b.Get("/cooking/r/9/dish.svg").OK(404)

	svg := b.Get(at+"/dish.svg").OK(200).Has(`xmlns="http://www.w3.org/2000/svg"`, colours["red"][0])
	if ct := svg.Header().Get("Content-Type"); ct != "image/svg+xml" {
		t.Error(ct)
	}
	if err := xml.Unmarshal(svg.Body.Bytes(), new(struct{})); err != nil {
		t.Error(err)
	}
	soup := add(t, b.s, Details{Title: "🍲"}, Content{Steps: []string{"Boil it."}})
	b.Get(Path(soup, "") + "/send").OK(200).Has(`data-name="recipe.png"`)
}
