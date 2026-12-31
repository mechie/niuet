package cooking

import (
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web/webtest"
)

func TestPages(t *testing.T) { webtest.CheckPages(t, webtest.New(t, Section()).App) }

// A browser is Alex's, on an app with recipes, and the store behind it.
type browser struct {
	*webtest.Client
	s *Store
}

func newBrowser(t *testing.T) browser {
	t.Helper()
	c := webtest.New(t, Section())
	for _, login := range []string{webtest.Alex, webtest.Sam} {
		c.As(login).Get("/settings").OK(200) // which makes them someone the house knows
	}
	return browser{c, &Store{House: c.House}}
}

func (b browser) cook(t *testing.T, recipe int64, l CookLog) {
	t.Helper()
	if _, _, err := b.s.LogCook(t.Context(), alex, recipe, l); err != nil {
		t.Fatal(err)
	}
}

func (b browser) edit(t *testing.T, recipe int64, base int, reason string, change func(*Details, *Content)) {
	t.Helper()
	if _, err := b.s.Edit(t.Context(), alex, recipe, base, reason, change); err != nil {
		t.Fatal(err)
	}
}

var (
	listed = regexp.MustCompile(`<span class="name">([^<]*)</span>`)
	muchs  = regexp.MustCompile(`<span class="much">(?:<span data-other="([^"]*)" data-key="(\d+)">)?([^<]*)<`)
)

// titles are the recipes a list shows.
func titles(r *webtest.Response) string {
	var out []string
	for _, m := range listed.FindAllStringSubmatch(r.Body.String(), -1) {
		out = append(out, m[1])
	}
	return strings.Join(out, ", ")
}

// amounts are a recipe page's, each with what it converts to.
func amounts(r *webtest.Response) string {
	var out []string
	for _, m := range muchs.FindAllStringSubmatch(r.Body.String(), -1) {
		s := m[3]
		if m[1] != "" {
			s += " (" + m[1] + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func TestRecipesPage(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	b.Get("/cooking").OK(200).Has("No recipes yet", `<nav id="filters" hidden>`).Lacks(`role="search"`, "Keepers")
	for _, q := range []string{"q=x", "status=keeper", "tag=x"} {
		b.Get("/cooking?" + q).OK(200).Has(`role="search"`)
	}

	add(t, b.s, Details{Title: "Old soup", Status: Archived}, Content{})
	b.Get("/cooking").OK(200).Has("No recipes here", `role="search"`, "Archived")
	b.Get("/cooking?status=archived").OK(200).Has("<span>Archived</span>").Lacks("Not made yet")
	b.Get("/cooking/r/1").OK(200).Has("<span>Archived</span>").Lacks("Not made yet")

	lentils := add(t, b.s, stew, stewText)
	quick := add(t, b.s, Details{Title: "Quick eggs", Status: Keeper, Tags: []Tag{{"meal", "Dinner"}}}, Content{Total: 10, Ingredients: ingredients("2 eggs")})
	b.cook(t, quick, CookLog{Ratings: []Rating{{User: 1, Score: 7}, {User: 2, Score: 8}}})
	add(t, b.s, Details{Title: "5 minute rice"}, Content{Total: 20})
	b.edit(t, quick, 1, "", func(_ *Details, c *Content) { c.Ingredients = ingredients("3 eggs") })

	for path, want := range map[string]string{
		"/cooking":                               "5 minute rice, Quick eggs, Lentil stew",
		"/cooking?q=lentil":                      "Lentil stew",
		"/cooking?q=+EGGS+":                      "Quick eggs",
		"/cooking?q=15+minutes":                  "Quick eggs",
		"/cooking?q=dinner,+90+min":              "Quick eggs, Lentil stew",
		"/cooking?q=5+minute+rice":               "5 minute rice",
		"/cooking?q=9+min":                       "",
		"/cooking?q=10+min":                      "Quick eggs",
		"/cooking?tag=catalan":                   "Lentil stew",
		"/cooking?tag=Dinner&status=keeper":      "Quick eggs",
		"/cooking?status=archived":               "Old soup",
		"/cooking?status=to_retry":               "",
		"/cooking?status=queued&q=eggs&tag=meal": "",
	} {
		if got := titles(b.Get(path).OK(200)); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	b.Get("/cooking?status=nice").OK(404)

	page := b.Get("/cooking").OK(200)
	page.Has(`href="/cooking/r/`+fmt.Sprint(lentils)+`-lentil-stew"`, "Not made yet", "1 h 15 min",
		`aria-label="4 stars"`, "version 1", "10 min", `href="/cooking" aria-current="true">All`, `href="/cooking?status=keeper">Keepers`)

	page = b.Get("/cooking?q=egg&status=keeper&tag=Dinner").OK(200)
	page.Has(`value="egg"`, `name="status" value="keeper"`, `name="tag" value="Dinner"`,
		`href="/cooking?q=egg&amp;status=keeper" aria-label="Stop filtering by Dinner"`,
		`href="/cooking?q=egg&amp;tag=Dinner">All`, `href="/cooking?q=egg&amp;status=keeper&amp;tag=Dinner" aria-current="true"`)

	b.Get("/cooking?q=rhubarb").Has("No recipes with rhubarb", `href="/cooking"`)
	b.Get("/cooking?status=to_retry").Has("No recipes here")

	b.Post("/settings", url.Values{"locale": {"ca"}})
	b.Get("/cooking").OK(200).Has("Receptes", "Sense fer").Lacks("[cooking.")
}

func TestTyped(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]Query{
		"chicken":                    {Text: "chicken"},
		"chicken, 15 minutes":        {Text: "chicken,  ", Within: 15},
		"15-minute stew":             {Text: "  stew", Within: 15},
		"1 minute":                   {Text: " ", Within: 1},
		"20min rice":                 {Text: "  rice", Within: 20},
		ca["cooking.search_example"]: {Text: "Pollastre,  ", Within: 15},
		"5 mints":                    {Text: "5 mints"},
		"stew 1 h 15 min":            {Text: "stew  ", Within: 75},
		"1 hour and 5 minutes":       {Text: " ", Within: 65},
		"2 hores":                    {Text: " ", Within: 120},
		"stew 1.5 hours":             {Text: "stew  ", Within: 90},
		"stew 1,5 h":                 {Text: "stew  ", Within: 90},
		"1½ h stew":                  {Text: "  stew", Within: 90},
		"½ hour":                     {Text: " ", Within: 30},
		"1h30 stew":                  {Text: "  stew", Within: 90},
		"1h30min":                    {Text: " ", Within: 90},
		"1 h 15, stew":               {Text: " , stew", Within: 75},
		"3 hams, 2 min":              {Text: "3 hams,  ", Within: 2},
	} {
		if got := Typed(in); got.Text != want.Text || got.Within != want.Within {
			t.Errorf("%q: %q in %d, want %q in %d", in, got.Text, got.Within, want.Text, want.Within)
		}
	}
}

func TestRecipePage(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	c := stewText
	c.Steps = []string{"Fry the onion.", "Bake at 180 °C."}
	id := add(t, b.s, stew, c)
	at := fmt.Sprintf("/cooking/r/%d", id)

	page := b.Get(at).OK(200)
	page.Has("<title>Lentil stew", "Not made yet", "1 h 15 min, 20 min of it active", "Serves 4–6", "<h3>Sofrito</h3>",
		", chopped", "(optional)", "always this much: the pot needs it", "Better the next day.",
		`<span data-other="350 °F">180 °C</span>`, `href="https://www.example.com/lentils/?utm_source=x&amp;id=3" target="_blank" rel="noreferrer">example.com</a>`,
		`href="/cooking?tag=Dinner"`, "tint-brown")
	page.Lacks("Cooked", "Version 1", "/versions", "Notes")
	if n := strings.Count(page.Body.String(), "<h1"); n != 1 {
		t.Errorf("%d h1s", n)
	}

	b.cook(t, id, CookLog{On: "2026-02-10", By: []int64{1, 2}, Changes: "No salt", Notes: "Good.", Ratings: []Rating{{User: 1, Score: 9}, {User: 2, Score: 2}}})
	if _, err := b.s.AddNote(t.Context(), sam, id, "Try it with rice."); err != nil {
		t.Fatal(err)
	}
	b.Get(at).OK(200).Has("Cooked once", "10 Feb 2026", "That day: No salt", "Good.", "Version 1 · alex and sam",
		`aria-label="4.5 stars"`, `aria-label="1 star"`, `aria-label="3 stars"`, "Try it with rice.")

	b.edit(t, id, 1, "Too thick", func(_ *Details, c *Content) { c.Total = 60 })
	b.Get(at).OK(200).Has(`href="`+at+`-lentil-stew/versions"`, "<strong>Version 2</strong>, not cooked yet", "Too thick")
	b.Get(at+"?version=1").OK(200).Has("The newest is version 2", "1 h 15 min", `href="`+at+`-lentil-stew" data-hook="newest"`).Lacks("Too thick")
	b.cook(t, id, CookLog{})
	// Still the old one's.
	b.Get(at).OK(200).Has(`<h1>Lentil stew</h1>
      <p class="meta"><svg class="stars" viewBox="0 0 120 24" role="img" aria-label="3 stars"`, "</svg><span>version 1</span>")
	b.Get(at + "?version=1").OK(200).Lacks("<span>version 1</span>")
	// Rated together by who cooks it twice, and not with the old one's.
	b.cook(t, id, CookLog{Ratings: []Rating{{User: 1, Score: 2}}})
	b.cook(t, id, CookLog{Ratings: []Rating{{User: 1, Score: 6}}})
	b.Get(at).OK(200).Has("cooked 3 times", "Cooked 4 times", "Some day", `aria-label="2 stars"`)

	little := add(t, b.s, Details{Title: "Pie", Source: "A market"}, Content{Active: 30})
	b.Get(fmt.Sprintf("/cooking/r/%d", little)).OK(200).Has("Nothing is written down yet", "From A market", "30 min").
		Lacks("Ingredients", "<h2>Steps", "Make more", "target=")
	for _, source := range []string{"ftp://example.com/a", "https:example", "http://", "example.com"} {
		id := add(t, b.s, Details{Title: "From " + source, Source: source}, Content{})
		b.Get(fmt.Sprintf("/cooking/r/%d", id)).OK(200).Has("From " + source + "</p>").Lacks("target=")
	}
	fast := add(t, b.s, Details{Title: "Toast"}, Content{Active: 5, Total: 5})
	b.Get(fmt.Sprintf("/cooking/r/%d", fast)).OK(200).Has("5 min").Lacks("of it active")

	for _, path := range []string{"/cooking/r/99", "/cooking/r/x", at + "?version=9", "/cooking/r/99/versions"} {
		b.Get(path).OK(404)
	}
	b.Post("/settings", url.Values{"locale": {"ca"}})
	for _, path := range []string{at, at + "/versions", at + "?version=1"} {
		b.Get(path).OK(200).Lacks("[cooking.", "%!")
	}
}

func TestScaling(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	of := func(title string, y Yield, lines ...string) string {
		return Path(add(t, b.s, Details{Title: title}, Content{Yield: y, Ingredients: ingredients(lines...)}), title)
	}
	lentils := Path(add(t, b.s, stew, stewText), stew.Title)
	loaf := of("Loaf", Yield{Low: 1, Unit: "loaf"}, "500 g flour")
	muffins := of("Muffins", Yield{Low: 120, Unit: "muffins"}, "1200 g flour")
	batter := of("Batter", Yield{Low: 1.5}, "3 eggs")
	nothing := of("Dressing", Yield{}, "2 tbsp oil")

	const fixed = "1⅓ cups (320 ml)" // the water, which stays
	for _, c := range []struct{ path, makes, fewer, more, amounts string }{
		{lentils, "Serves 4–6", "?for=3&amp;version=1", "?for=5&amp;version=1", "300 g (11 oz), " + fixed + ", 1–2, to taste"},
		{lentils + "?for=8", "Serves 8–12", "?for=7&amp;version=1", "?for=9&amp;version=1", "600 g (1⅓ lb), " + fixed + ", 2–4, to taste"},
		{lentils + "?for=5&version=1", "Serves 5–7½", "?version=1", "?for=6&amp;version=1", "375 g (13 oz), " + fixed + ", 1¼–2½, to taste"},
		{lentils + "?for=99", "Serves 99–149", "?for=98&amp;version=1", "-", ""},
		{lentils + "?for=98", "Serves 98–147", "?for=97&amp;version=1", "?for=99&amp;version=1", ""},
		{lentils + "?for=1", "Serves 1–1½", "-", "?for=2&amp;version=1", ""},
		{lentils + "?for=0", "Serves 4–6", "?for=3&amp;version=1", "?for=5&amp;version=1", ""},
		{lentils + "?for=100", "Serves 4–6", "?for=3&amp;version=1", "?for=5&amp;version=1", ""},
		{lentils + "?for=lots", "Serves 4–6", "?for=3&amp;version=1", "?for=5&amp;version=1", ""},
		{muffins, "Makes 120 muffins", "?for=99&amp;version=1", "-", "1200 g (2⅔ lb)"},
		{muffins + "?for=99", "Makes 99 muffins", "?for=98&amp;version=1", "?version=1", ""},
		{loaf, "Makes 1 loaf", "-", "?for=2&amp;version=1", ""},
		{loaf + "?for=2", "Makes 2 loaf", "?version=1", "?for=3&amp;version=1", ""},
		{batter, "Serves 1½", "?for=1&amp;version=1", "?for=2&amp;version=1", "3"},
		{batter + "?for=1", "Serves 1", "-", "?version=1", ""},
		{batter + "?for=2", "Serves 2", "?version=1", "?for=3&amp;version=1", "4"},
		{nothing, "Made ×1", "-", "?for=2&amp;version=1", "2 tbsp (30 ml)"},
		{nothing + "?for=3", "Made ×3", "?for=2&amp;version=1", "?for=4&amp;version=1", "6 tbsp (90 ml)"},
	} {
		page := b.Get(c.path).OK(200).Has(">" + c.makes + "<")
		base, _, _ := strings.Cut(c.path, "?")
		for key, want := range map[string]string{"fewer": c.fewer, "more": c.more} {
			if end := `data-key="` + key; want == "-" {
				page.Lacks(end)
			} else {
				page.Has(`href="` + base + want + `" data-swap="ingredients start send" ` + end)
			}
		}
		if got := amounts(page); c.amounts != "" && got != c.amounts {
			t.Errorf("%s: %s, want %s", c.path, got, c.amounts)
		}
	}
}

func TestVersionsPage(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{Yield: Yield{Low: 6}, Ingredients: ingredients("500 g flour", "2 eggs", "1 tsp salt", "seeds", "10 g yeast", "1 lemon")})
	b.cook(t, id, CookLog{Version: 1, Ratings: []Rating{{User: 1, Score: 6}}})
	b.edit(t, id, 1, "Too dry", func(_ *Details, c *Content) {
		c.Ingredients = ingredients("400 g flour", "1 tsp salt", "2 tbsp milk", "1 tbsp seeds", "10 g yeast", "1 lemon")
		c.Ingredients[0].Section, c.Ingredients[0].Optional = "Dough", true
		c.Ingredients[1].Note = "flaky"
		c.Ingredients[4].Section = "Starter"
		c.Ingredients[5].Optional = true
		c.Yield.Low, c.Total, c.Tips, c.Steps = 8, 90, "Warm.", []string{"Mix.", "Bake."}
	})
	at := Path(id, "Buns")

	page := b.Get(at + "/versions").OK(200)
	text := strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(page.Body.String(), " ")), " ")
	for _, want := range []string{
		"Version 2 Not made yet Too dry 1 Mar 2026 · alex", "flour 500 g 400 g", "eggs 2 (gone)", "salt 1 tsp 1 tsp, flaky",
		"milk 2 tbsp (new)", "seeds some 1 tbsp", "Also changed: 2 steps, How long it takes, How much it makes, The tips, Where flour goes, Where yeast goes, flour: details, lemon: details",
		"Version 1 The first one 1 Mar 2026 · alex · cooked once",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
	page.Has(`aria-label="3 stars"`, `href="`+at+`?version=1"`)
	if n := strings.Count(page.Body.String(), "Use this version"); n != 1 {
		t.Errorf("%d versions to go back to, want 1", n)
	}

	b.edit(t, id, 2, "", func(_ *Details, c *Content) { c.Tips = ""; slices.Reverse(c.Ingredients) })
	b.Get(at + "/versions").OK(200).Has("Also changed: The order of the ingredients, The tips<").Lacks("0 steps")

	b.Post(at+"/restore", url.Values{"version": {"1"}}).To(Path(id, ""))
	b.Get(at).OK(200).Has("Version 4", "Goes back to version 1", "500 g", `data-hook="toast"`)
	b.Get(at+"/versions").OK(200).Has("Goes back to version 1", "Version 4")
	// The newest already is what version 4 says: there's nothing to do.
	b.Post(at+"/restore", url.Values{"version": {"4"}}).To(Path(id, ""))
	b.Get(at).OK(200).Has("Version 4").Lacks(`data-hook="toast"`)
	b.Post(at+"/restore", url.Values{"version": {"9"}}).OK(404)
	b.Post(at+"/restore", url.Values{"version": {"0"}}).OK(404)
	b.Post("/cooking/r/99/restore", url.Values{"version": {"1"}}).OK(404)
}

// Every word has its drawing, and what's drawn is well-formed.
func TestDraw(t *testing.T) {
	t.Parallel()
	draw := func(d Dish) string {
		s := string(d.Draw(`a"b`))
		for dec := xml.NewDecoder(strings.NewReader(s)); ; {
			if _, err := dec.Token(); err == io.EOF {
				return s
			} else if err != nil {
				t.Fatalf("%+v: %v in %s", d, err, s)
			}
		}
	}
	seen := map[string]Dish{}
	different := func(d Dish) {
		s := draw(d)
		if o, ok := seen[s]; ok {
			t.Errorf("%+v looks like %+v", d, o)
		}
		seen[s] = d
	}
	different(Dish{Vessel: "plate"})
	for _, v := range Vessels {
		for _, f := range Foods {
			different(Dish{Vessel: v, Food: f, Colour: "red"})
		}
	}
	for _, c := range Colours[1:] {
		different(Dish{Vessel: "plate", Food: "soup", Colour: c})
	}
	for _, top := range Toppings {
		different(Dish{Vessel: "plate", Food: "soup", Colour: "red", Toppings: []string{top}})
	}
	if draw(Dish{}) != draw(Dish{Vessel: "plate"}) {
		t.Error("a plain dish isn't a plate")
	}
}

var redraw = flag.Bool("redraw", false, "write testdata/drawings.html as things are drawn now")

// Drawings don't change by accident: look at the file in a browser before
// updating it.
func TestDrawings(t *testing.T) {
	t.Parallel()
	const file = "testdata/drawings.html"
	b := strings.Builder{}
	b.WriteString("<!doctype html>\n<style>.dish { width: 160px } .stars { width: 120px; fill: #c4820e } .off { fill: #ddd3c6 }</style>\n")
	for i, d := range []Dish{
		{},
		{Vessel: "glass", Food: "soup", Colour: "pink", Toppings: []string{"berries"}},
		{Vessel: "bowl", Food: "leaves", Colour: "green", Toppings: []string{"tomato", "cheese"}},
		{Vessel: "pan", Food: "noodles", Colour: "brown", Toppings: []string{"chilli", "herbs", "seeds"}},
		{Vessel: "tray", Food: "bake", Colour: "gold"},
	} {
		b.WriteString(string(d.Draw(fmt.Sprint("d", i))) + "\n")
	}
	for s := range Score(11) {
		b.WriteString(string(drawStars(s, fmt.Sprintf(`"%d"`, s))) + "\n")
	}
	for s := Score(1); s <= 2; s++ {
		b.WriteString(string(drawHalf(s)) + "\n")
	}
	if *redraw {
		if err := os.WriteFile(file, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Errorf("not drawn as in %s, but\n%s", file, &b)
	}
}

func TestNames(t *testing.T) {
	b, err := i18n.Merge(Messages)
	if err != nil {
		t.Fatal(err)
	}
	three := []house.User{{Name: "Alex"}, {Name: "Sam"}, {Name: "Kim"}}
	for n, want := range []string{"", "Alex", "Alex and Sam", "Alex, Sam and Kim"} {
		if got := names(b.For("en"), three[:n]); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}

// Each thing that can change in an ingredient is said once, and one with
// nothing else to say has other details.
func TestChanges(t *testing.T) {
	t.Parallel()
	b, err := i18n.Merge(Messages)
	if err != nil {
		t.Fatal(err)
	}
	was := Ingredient{Name: "Flour"}
	for _, tt := range []struct {
		now   Ingredient
		lines int
		want  string
	}{
		{Ingredient{Name: "Flour", Optional: true}, 0, "Flour: details"},
		{Ingredient{Name: "Flour", Fixed: true}, 0, "Flour: details"},
		{Ingredient{Name: "Flour", Note: "sifted"}, 1, ""},
		{Ingredient{Name: "Flour", Note: "sifted", Fixed: true}, 1, "Flour: details"},
		{Ingredient{Name: "Flour", Note: "sifted", WhyFixed: "One bag"}, 1, "Flour: details"},
		{Ingredient{Name: "Flour", Section: "Dough"}, 0, "Where Flour goes"},
		{Ingredient{Name: "Flour", Section: "Dough", Note: "sifted"}, 1, "Where Flour goes"},
		{Ingredient{Name: "flour"}, 0, "flour: details"},
	} {
		lines, others := changes(b.For("en"), Comparison{Ingredients: []IngredientChange{{From: &was, To: &tt.now}}})
		if got := strings.Join(others, ", "); got != tt.want || len(lines) != tt.lines {
			t.Errorf("%+v: %v, %q, want %q", tt.now, lines, got, tt.want)
		}
	}
}
