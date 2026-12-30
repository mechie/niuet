package cooking

import (
	"fmt"
	"html"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/web/webtest"
)

func (b browser) recipe(t *testing.T, id int64) Recipe {
	t.Helper()
	r, err := b.s.Recipe(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAddRecipe(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	b.Get("/cooking").OK(200).Has(`href="/cooking/new">Add a recipe`, `href="/cooking/new" aria-label="Add a recipe"`)
	b.Get("/cooking/new").OK(200).Has(`action="/cooking/new"`, `value="queued" checked`).Lacks("[cooking.", `name="base"`, `name="reason"`, `name="again"`)

	form := url.Values{
		"title": {"Lentil stew"}, "makes": {"4-6"}, "total": {" 45 "}, "active": {""}, "ingredients": {"300 g lentils\r\nSauce:\r\n2 tomatoes, ripe"},
		"steps": {"Boil.\r\nEat."}, "tips": {"Rest it."}, "source": {"https://example.com/stew"}, "tags": {"Dinner, , slow"}, "status": {"to_retry"},
	}
	b.Post("/cooking/new", form).To("/cooking/r/1-lentil-stew")
	b.Get("/cooking/r/1").OK(200).Has("Added Lentil stew", "Sauce", "tomatoes", "Serves 4–6")
	r := b.recipe(t, 1)
	if got := fmt.Sprintf("%v %v %+v %d %d %d %q %s", r.Status, r.Tags, r.Version.Yield, r.Version.Total, r.Version.Active, len(r.Version.Ingredients), r.Version.Steps, r.Version.Tips); got != `to_retry [{other Dinner} {other slow}] {Low:4 High:6 Unit:} 45 0 2 ["Boil." "Eat."] Rest it.` {
		t.Errorf("saved %s", got)
	}

	// Another that looks like it takes a second yes.
	form.Set("title", "Stew of lentils")
	form.Set("tips", "<Mine>")
	b.Post("/cooking/new", form).OK(409).Has("looks like one you already have", `href="/cooking/r/1-lentil-stew" target="_blank" rel="noreferrer">Lentil stew`, "&lt;Mine&gt;", `name="again" value="1"`, "Add it anyway", `value="to_retry" checked`)
	form.Set("again", "1")
	// A yes to that one isn't a yes to another.
	form.Set("title", "Pie")
	form.Set("ingredients", "1 apple")
	form.Del("source")
	b.Post("/cooking/new", form).To("/cooking/r/2-pie")
	b.Post("/cooking/new", form).OK(409).Has(`>Pie</a>`, `name="again" value="2"`)
	form.Set("title", "Stew of lentils")
	form.Set("ingredients", "300 g lentils")
	b.Post("/cooking/new", form).To("/cooking/r/3-stew-of-lentils")

	for field, bad := range map[string][2]string{
		"title": {" ", "needs a title"}, "makes": {"some", "How much it makes"}, "total": {"an hour", "in minutes"},
		"active": {"50", "no longer than"}, "ingredients": {"300 g", "needs a name"}, "status": {"", "Pick one"},
	} {
		f := url.Values{}
		for k, v := range form {
			f[k] = v
		}
		f.Set(field, bad[0])
		b.Post("/cooking/new", f).OK(422).Has(bad[1], "&lt;Mine&gt;", `action="/cooking/new"`)
	}
}

func TestEditRecipe(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Stew", Status: Keeper, Dish: Dish{"bowl", "soup", "red", nil}, Tags: []Tag{{"meal", "Dinner"}}}, tricky)
	const at, to = "/cooking/r/1/edit", "/cooking/r/1-stew"
	b.Get(to).OK(200).Has(`href="` + to + `/edit"`)
	b.Get(at).OK(200).Has(`action="`+at+`"`, `name="title" value="Stew"`, `name="makes" value="4–6 big ones"`, `name="total" value="65"`, `name="active" value="20"`,
		"300 g lentils, rinsed\n", "\n\nSauce:\n", "red, ripe tomatoes", `value="Dinner"`, `value="keeper" checked`, `name="base" value="1"`)

	was := b.recipe(t, id)
	form := func(r Recipe) url.Values {
		w := write(printer(t, "en"), r)
		return url.Values{
			"title": {w.Title}, "makes": {w.Makes}, "total": {w.Total}, "active": {w.Active}, "ingredients": {w.Ingredients}, "steps": {w.Steps},
			"tips": {w.Tips}, "source": {w.Source}, "tags": {w.Tags}, "status": {string(w.Status)}, "base": {fmt.Sprint(r.Current)}, "was": {wasOf(w)},
		}
	}
	f := form(was)
	b.Post(at, f).To(to)
	if now := b.recipe(t, id); !reflect.DeepEqual(now, was) {
		t.Errorf("saved as it was, it's now %+v", now)
	}
	b.Get(to).OK(200).Lacks("data-toast")

	f.Set("tips", "Less salt.")
	f.Set("reason", "Too salty")
	f.Set("title", "Bean stew")
	b.Post(at, f).To("/cooking/r/1-bean-stew")
	now := b.recipe(t, id)
	if now.Current != 2 || now.Version.Reason != "Too salty" || now.Version.Tips != "Less salt." || now.Title != "Bean stew" || !reflect.DeepEqual(now.Dish, was.Dish) {
		t.Errorf("saved %+v", now)
	}

	// Sam started from the first version too.
	f.Set("tips", "More salt.")
	f.Set("reason", "Bland")
	b.As(webtest.Sam).Post(at, f).OK(409).Has("This recipe changed while you were writing", `href="/cooking/r/1-bean-stew" target="_blank" rel="noreferrer">Version 2`, "More salt.", `value="Bland"`, `name="base" value="2"`)
	f.Set("base", "2")
	b.As(webtest.Sam).Post(at, f).To("/cooking/r/1-bean-stew")
	// Sent again, as after a lost answer, it's one save.
	b.As(webtest.Sam).Post(at, f).To("/cooking/r/1-bean-stew")
	if now = b.recipe(t, id); now.Current != 3 || now.Version.Tips != "More salt." {
		t.Errorf("then saved %+v", now)
	}

	// Also in words it isn't kept in.
	f.Set("base", "3")
	f.Set("steps", "1. Chop.\n2. Boil.")
	f.Set("ingredients", "- 2 onions")
	b.Post(at, f).To("/cooking/r/1-bean-stew")
	b.Post(at, f).To("/cooking/r/1-bean-stew")
	if now = b.recipe(t, id); now.Current != 4 || len(now.Version.Steps) != 2 {
		t.Errorf("sent again in other words: %+v", now)
	}

	f.Set("base", "4")
	f.Set("total", "10")
	b.Post(at, f).OK(422).Has("in minutes", `name="total" value="10"`, `value="Bland"`, `name="base" value="4"`)
	f.Set("total", "x")
	b.Post(at, f).OK(422).Has("in minutes")
	b.Get(to + "?version=1").OK(200).Lacks("/edit\"")
	b.Get("/cooking/r/9/edit").OK(404)
	b.Post("/cooking/r/9/edit", f).OK(404)
}

// A form is read in the language it was written in, though whoever sends it
// has changed theirs since.
func TestWriteOtherLanguage(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Stew", Status: Queued}, tricky)
	const at = "/cooking/r/1/edit"
	b.Get(at).OK(200).Has(`name="lang" value="en"`)
	was := b.recipe(t, id)
	w := write(printer(t, "en"), was)
	f := url.Values{
		"lang": {"en"}, "title": {w.Title}, "makes": {w.Makes}, "total": {w.Total}, "active": {w.Active}, "ingredients": {w.Ingredients}, "steps": {w.Steps},
		"tips": {w.Tips}, "status": {string(w.Status)}, "base": {"1"}, "was": {wasOf(w)},
	}
	b.Exec(`UPDATE users SET locale = 'ca'`)
	b.Get(at).OK(200).Has(`name="lang" value="ca"`)
	b.Post(at, f).To("/cooking/r/1-stew")
	if now := b.recipe(t, id); !reflect.DeepEqual(now, was) {
		t.Errorf("saved as it was, it's now %+v", now)
	}
	f.Set("total", "x")
	b.Post(at, f).OK(422).Has(`name="lang" value="en"`, "always this much: the cooker")
	f.Set("total", "")
	f.Set("title", "Soup")
	b.Post("/cooking/new", f).To("/cooking/r/2-soup")
	if now := b.recipe(t, 2); !now.Version.Ingredients[0].Fixed {
		t.Errorf("a new one has %+v", now.Version.Ingredients[0])
	}
	f.Set("title", "Broth")
	f.Set("lang", "xx")
	b.Post("/cooking/new", f).To("/cooking/r/3-broth")
}

// Two people with the form open each change what they changed.
func TestEditRecipeTogether(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Stew", Status: Queued, Source: "Gran", Tags: []Tag{{"meal", "Dinner"}}}, Content{Tips: "Hot."})
	const at = "/cooking/r/1/edit"
	first := write(printer(t, "en"), b.recipe(t, id))
	b.Get(at).OK(200).Has(`name="was" value="` + html.EscapeString(wasOf(first)) + `"`)
	form := func(change map[string]string) url.Values {
		f := url.Values{"title": {"Stew"}, "source": {"Gran"}, "tags": {"Dinner"}, "status": {"queued"}, "tips": {"Hot."}, "base": {"1"}, "was": {wasOf(first)}}
		for k, v := range change {
			f.Set(k, v)
		}
		return f
	}
	dish := Dish{"bowl", "soup", "red", []string{"egg"}}
	if _, err := b.s.Edit(t.Context(), sam, id, 0, "", func(d *Details, _ *Content) { d.Dish = dish }); err != nil {
		t.Fatal(err)
	}
	for _, change := range []map[string]string{{"title": "Bean stew"}, {"source": "Sam"}, {"tags": "Lunch"}, {"status": "to_retry"}, {"tips": "Cold."}} {
		b.Post(at, form(change)).To("/cooking/r/1-bean-stew")
	}
	r := b.recipe(t, id)
	if got := fmt.Sprint(r.Title, r.Source, r.Tags, r.Status, r.Version.Tips); got != "Bean stewSam[{other Lunch}]to_retryCold." || !reflect.DeepEqual(r.Dish, dish) {
		t.Errorf("together they saved %s, %+v", got, r.Dish)
	}
	// A save sent again once someone has changed what it did isn't the same
	// one; it is with a tag as others write it.
	f := form(map[string]string{"title": "Pie", "source": "Sam", "tags": "lunch, Dinner", "status": "to_retry", "tips": "Warm.", "base": "2", "was": wasOf(write(printer(t, "en"), r))})
	b.Post(at, f).To("/cooking/r/1-pie")
	b.Post(at, f).To("/cooking/r/1-pie")
	if _, err := b.s.Edit(t.Context(), sam, id, 0, "", func(d *Details, _ *Content) { d.Title = "Cake" }); err != nil {
		t.Fatal(err)
	}
	b.Post(at, f).OK(409)
	if r = b.recipe(t, id); r.Title != "Cake" || r.Current != 3 {
		t.Errorf("sent again, it's %s, version %d", r.Title, r.Current)
	}
	// So is one with a detail someone has changed since, though there's no
	// newer version: it isn't taken back until that has been seen, nor is
	// what they changed besides.
	was := write(printer(t, "en"), r)
	before := func(change map[string]string) url.Values {
		f := url.Values{"title": {was.Title}, "source": {was.Source}, "tags": {was.Tags}, "status": {string(was.Status)}, "tips": {was.Tips}, "base": {"3"}, "was": {wasOf(was)}}
		for k, v := range change {
			f.Set(k, v)
		}
		return f
	}
	theirs := func(d *Details) {
		d.Title, d.Source, d.Tags, d.Status = "Tart", "Kim", []Tag{{"other", "Snack"}, {"diet", "Vegan"}}, Keeper
	}
	if _, err := b.s.Edit(t.Context(), sam, id, 0, "", func(d *Details, _ *Content) { theirs(d) }); err != nil {
		t.Fatal(err)
	}
	now := b.recipe(t, id)
	for name, mine := range map[string][2]string{
		"title": {"Flan", `value="Flan"`}, "source": {"Lou", `value="Lou"`}, "tags": {"Dinner", `value="Dinner"`}, "status": {"queued", `value="queued" checked`},
	} {
		page := b.Post(at, before(map[string]string{name: mine[0]})).OK(409).
			Has("This recipe changed while you were writing", mine[1], `name="was" value="`+html.EscapeString(wasOf(write(printer(t, "en"), now)))+`"`)
		for other, shown := range map[string]string{"title": `value="Tart"`, "source": `value="Kim"`, "tags": `value="Snack, Vegan"`, "status": `value="keeper" checked`} {
			if other != name {
				page.Has(shown)
			}
		}
	}
	if got := b.recipe(t, id); !reflect.DeepEqual(got, now) {
		t.Errorf("refused, it's %+v, not %+v", got, now)
	}
	// The same change as theirs is no change.
	b.Post(at, before(map[string]string{"title": " Tart", "source": "Kim ", "tags": "vegan,, snack, Snack", "status": "keeper"})).To("/cooking/r/1-tart")
	if got := b.recipe(t, id); got.Title != "Tart" || len(got.Tags) != 2 || got.Tags[0].Kind != "diet" {
		t.Errorf("changed as they did, it's %+v", got)
	}
	f = before(map[string]string{"title": "Flan"})
	f.Set("was", wasOf(write(printer(t, "en"), now)))
	f.Set("source", "Kim")
	f.Set("tags", "Snack, Vegan")
	f.Set("status", "keeper")
	b.Post(at, f).To("/cooking/r/1-flan")
	if r = b.recipe(t, id); r.Title != "Flan" || r.Source != "Kim" {
		t.Errorf("seen and saved, it's %+v", r)
	}
	// Spaces are no change: what they changed there stays in the form.
	f = url.Values{"title": {" Flan "}, "source": {"Kim "}, "tags": {strings.ReplaceAll(tagNames(r.Tags), ", ", " ,") + ","}, "status": {"queued"}, "tips": {r.Version.Tips}, "base": {"3"}, "was": {wasOf(write(printer(t, "en"), r))}}
	if _, err := b.s.Edit(t.Context(), sam, id, 0, "", func(d *Details, _ *Content) { theirs(d); d.Tags, d.Status = nil, ToRetry }); err != nil {
		t.Fatal(err)
	}
	b.Post(at, f).OK(409).Has(`name="title" value="Tart"`, `name="source" value="Kim"`, `name="tags" value=""`, `value="queued" checked`)
	r = b.recipe(t, id)
	// Without where it started from, or refused, it's still a form.
	b.Post(at, url.Values{"title": {"Pie"}, "base": {"2"}, "status": {"queued"}, "makes": {"x"}}).OK(422).
		Has(`name="was" value="` + html.EscapeString(wasOf(write(printer(t, "en"), r))) + `"`)
}

func TestRecipeMenu(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	add(t, b.s, Details{Title: "Stew"}, Content{})
	const at = "/cooking/r/1-stew"
	b.Get(at).OK(200).Has(`name="status" value="archived"`)
	b.Post(at+"/status", url.Values{"status": {"archived"}}).To("/cooking/r/1")
	b.Get(at).OK(200).Has("Archived Stew", `name="status" value=""`).Lacks(`value="archived"`)
	// Out of the archive, it's what the last cook that was rated makes of it.
	out := func(want Status) {
		t.Helper()
		b.Post(at+"/status", url.Values{"status": {""}}).To("/cooking/r/1")
		b.Get(at).OK(200).Has("Took Stew out of the archive")
		b.Post(at+"/status", url.Values{"status": {""}}).To("/cooking/r/1") // tapped twice
		if r := b.recipe(t, 1); r.Status != want {
			t.Errorf("out of the archive it's %s, want %s", r.Status, want)
		}
		b.Post(at+"/status", url.Values{"status": {"archived"}}).To("/cooking/r/1")
	}
	out(Queued)
	b.cook(t, 1, CookLog{Ratings: []Rating{{User: alex.User, Score: 3}}})
	out(ToRetry)
	b.cook(t, 1, CookLog{Ratings: []Rating{{User: alex.User, Score: 8}}})
	out(Keeper)
	b.cook(t, 1, CookLog{}) // unrated, it says nothing of the recipe
	out(Keeper)
	b.Post(at+"/status", url.Values{"status": {"lost"}}).OK(422)
	b.Post("/cooking/r/9/status", url.Values{"status": {"keeper"}}).OK(404)

	b.Post(at+"/delete", nil).To("/cooking")
	b.Get("/cooking").OK(200).Has("Deleted Stew", "Undo")
	b.Get(at).OK(404)
	b.Post(at+"/delete", nil).OK(404)
}

func TestDishPage(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	add(t, b.s, Details{Title: "Stew"}, Content{Tips: "Hot."})
	const at = "/cooking/r/1/dish"
	b.Get("/cooking/r/1").Has(`href="/cooking/r/1-stew/dish"`)
	b.Get(at).OK(200).Has(`action="`+at+`"`, "On top, up to 3", `aria-label="Plate"`, `aria-label="Berries"`).Lacks(" checked", "[cooking.")

	// As someone picks, and nothing is saved.
	page := b.Get(at + "?vessel=pan&food=noodles&topping=egg&topping=peas").OK(200)
	page.Has(`value="pan" required aria-label="Pan" checked`, `value="noodles" required aria-label="Noodles" checked`, `aria-label="Egg" checked`,
		string(Dish{"pan", "noodles", "gold", []string{"peas", "egg"}}.Draw("dish")))
	b.Get(at + "?colour=red&topping=carrot&topping=potato&topping=beans&topping=peas").OK(200).
		Has(string(Dish{"", "soup", "red", []string{"carrot", "potato", "beans"}}.Draw("dish")))
	if d := b.recipe(t, 1).Dish; !d.plain() {
		t.Errorf("looking saved %+v", d)
	}

	pick := url.Values{"vessel": {"tray"}, "food": {"bake"}, "colour": {"brown"}, "topping": {"cheese", "herbs", "gravel"}}
	b.Post(at, pick).To("/cooking/r/1")
	b.Get("/cooking/r/1").OK(200).Has("Changed the details of Stew")
	if r := b.recipe(t, 1); !reflect.DeepEqual(r.Dish, Dish{"tray", "bake", "brown", []string{"herbs", "cheese"}}) || r.Current != 1 {
		t.Errorf("saved %+v", r.Dish)
	}
	b.Get(at).OK(200).Has(`aria-label="Bake" checked`, `aria-label="Herbs" checked`, string(Dish{"tray", "bake", "brown", []string{"herbs", "cheese"}}.Draw("dish")))
	pick["topping"] = []string{"cheese", "herbs", "egg", "peas"}
	b.Post(at, pick).OK(422).Has("can&#39;t be drawn", `aria-label="Cheese" checked`, `aria-label="Tray" checked`)
	b.Post(at, url.Values{"vessel": {"tray"}}).OK(422)

	// What it had stays where it's drawn, and what's new comes after.
	add(t, b.s, Details{Title: "Bowl", Dish: Dish{"bowl", "rice", "gold", []string{"peas", "egg", "carrot"}}}, Content{Tips: "Hot."})
	pick = url.Values{"vessel": {"bowl"}, "food": {"rice"}, "colour": {"gold"}, "topping": {"carrot", "herbs", "peas"}}
	after := Dish{"bowl", "rice", "gold", []string{"peas", "carrot", "herbs"}}
	b.Get("/cooking/r/2/dish?" + pick.Encode()).OK(200).Has(string(after.Draw("dish")))
	b.Post("/cooking/r/2/dish", url.Values{"vessel": {"bowl"}, "food": {"rice"}, "colour": {"gold"}, "topping": {"carrot", "peas", "egg"}}).To("/cooking/r/2")
	b.Get("/cooking/r/2").OK(200).Lacks("Changed the details") // saved as it was
	b.Post("/cooking/r/2/dish", pick).To("/cooking/r/2")
	b.Get("/cooking/r/2").OK(200).Has("Changed the details of Bowl")
	if r := b.recipe(t, 2); !reflect.DeepEqual(r.Dish, after) {
		t.Errorf("saved %+v", r.Dish)
	}

	b.Get("/cooking/r/9/dish").OK(404)
	b.Post("/cooking/r/9/dish", pick).OK(404)
}

func TestRecipeNotes(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	add(t, b.s, Details{Title: "Stew"}, Content{})
	const at, note = "/cooking/r/1-stew", "/cooking/notes/1"
	b.Get(at).OK(200).Has(`action="` + at + `/notes"`)
	b.Post(at+"/notes", url.Values{"text": {"<Good> cold"}}).To("/cooking/r/1")
	b.Get(at).OK(200).Has("Added a note to Stew", "&lt;Good&gt; cold", "alex", `href="`+note+`"`)
	b.Post(at+"/notes", url.Values{"text": {" "}}).OK(422)
	b.Get(note).OK(200).Has("&lt;Good&gt; cold", `href="`+at+`"`, `action="`+note+`"`)
	b.Post(note, url.Values{"text": {"Good hot"}}).To(at)
	b.Get(at).OK(200).Has("Changed a note on Stew", "Good hot").Lacks("cold")
	b.Post(note, url.Values{"text": {"Good hot"}, "remove": {"1"}}).To(at)
	b.Get(at).OK(200).Has("Removed a note from Stew").Lacks("Good hot")
	b.Get(note).OK(404)
	b.Post(note, url.Values{"text": {"x"}}).OK(404)

	// Sent twice, it's one note.
	key := regexp.MustCompile(`name="key" value="([^"]+)"`).FindStringSubmatch(b.Get(at).Body.String())
	twice := url.Values{"text": {"More salt"}, "key": {key[1]}}
	b.Post(at+"/notes", twice).To("/cooking/r/1")
	b.Post(at+"/notes", twice).To("/cooking/r/1")
	if n := b.recipe(t, 1).Notes; len(n) != 1 {
		t.Errorf("sent twice: %+v", n)
	}
	b.Get(at).OK(200).Has("Added a note to Stew")

	// Two people with it open don't undo each other.
	const second = "/cooking/notes/2"
	b.Get(second).OK(200).Has(`name="was" value="More salt"`)
	b.Post(second, url.Values{"was": {"More salt"}, "text": {"Less salt"}}).To(at)
	b.Post(second, url.Values{"was": {"More salt"}, "text": {"Less salt"}}).To(at)
	b.As(webtest.Sam).Post(second, url.Values{"was": {"More salt"}, "text": {"No salt"}}).OK(409).
		Has("Someone has changed this", "Note: Less salt", `name="was" value="Less salt"`, ">No salt</textarea>")
	b.Post(second, url.Values{"was": {"More salt"}, "remove": {"1"}}).OK(409).Has(">Less salt</textarea>")
	b.Post(second, url.Values{"was": {"Less salt"}, "text": {"No\r\nsalt"}}).To(at)
	b.Post(second, url.Values{"was": {"No\r\nsalt"}, "remove": {"1"}}).To(at)
}
