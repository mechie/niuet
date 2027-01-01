package cooking

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

func TestRead(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"onions": "", "water": "", "": "", "🍋": "",
		"Prawns": "crustaceans", "gambes": "crustaceans",
		"Peanut butter": "peanuts", "mantega de cacauet": "peanuts", "butter": "milk",
		"coconut milk": "", "llet de coco": "", "coconut milk and cream": "milk",
		"soy sauce": "soy gluten", "sauce, soy": "soy",
		"egg noodles": "gluten egg", "rice noodles": "", "fideus d'arròs": "",
		"ous": "egg", "eggplant": "", "nutmeg": "", "nou moscada": "", "fruits secs": "nuts",
		"llet d'ametlla": "nuts", "oat milk": "gluten", "wine vinegar": "sulphites",
		"butternut squash, butter beans": "", "stock cube": "celery gluten",
		"mol·luscs": "molluscs", "meat": "beef pork poultry lamb", "chicken stock": "poultry celery",
		"gluten-free flour": "", "dairy free butter": "", "bread without milk": "gluten", "pa sense gluten": "",
		"vegan sausage": "", "vegetarian sausage with egg": "egg", "milk (vegan)": "",
		"butter (or vegan butter)": "milk", "mantega o mantega vegana": "milk", "butter / vegan butter": "milk", "beef or vegan mince": "beef",
		"flour (gluten-free if needed)": "gluten", "farina (sense gluten si cal)": "gluten", "flour, not gluten-free": "gluten", "milk, butter or cream": "milk",
		"milk and vegan cream": "milk", "vegan cream and milk": "milk", "milk chocolate with dairy-free cream": "milk", "llet i nata vegana": "milk",
		"beef, vegan mince": "beef", "butter, vegan": "", "gluten-free flour, or rice flour": "", "xocolata amb llet": "milk", "vegan sausage + bacon": "pork",
		"milk, without cream": "milk", "milk, cream-free": "milk", "milk without cream": "milk", "llet, sense nata": "milk", "without cream": "", "mince, no pork": "beef",
		"non-vegan butter": "milk", "mantega no vegana": "milk", "butter, non-vegan": "milk", "mantega, no és vegana": "milk", "non-vegetarian sausage": "pork",
		"flour, non-gluten-free": "gluten", "non-dairy cream": "", "cream, non-dairy": "", "bread, no milk": "gluten", "vegan butter, no nuts": "",
		"swordfish": "fish", "scampi": "crustaceans", "gouda": "milk", "stilton": "milk", "wholewheat": "gluten", "rice vermicelli": "", "burger buns": "gluten",
		"vegan mince plus beef": "beef", "carn vegana més xai": "lamb", "butter instead of vegan butter": "milk", "mantega en lloc de mantega vegana": "milk", "butter rather than vegan butter": "milk",
		"butter (isn't vegan)": "milk", "butter, mostly vegan": "milk", "vegà però amb nata": "milk",
		"butter, milk free": "", "mantega sense lactis": "", "sausage, meat-free": "", "cream (dairy free)": "", "bread (vegan butter)": "gluten",
		"milk free": "", "free milk": "milk", "without": "", "no": "", "tuna steak": "fish",
	} {
		if got := strings.Join(read(name), " "); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	for _, m := range meanings {
		for _, code := range strings.Fields(strings.TrimPrefix(m.icons, notIn)) {
			if !slices.Contains(Icons, code) {
				t.Errorf("%s isn't an icon", code)
			}
		}
	}
	for name := range strings.SplitSeq(kinds, ", ") {
		if got := read(name + ", " + name + "-free"); len(read(name)) == 0 || len(got) != 0 {
			t.Errorf("%s: %q without it", name, got)
		}
	}
	for _, name := range slices.Concat(Icons, Drawings) {
		if iconArt[name] == "" {
			t.Errorf("%s has no drawing", name)
		}
	}
}

func TestOwnIconNames(t *testing.T) {
	t.Parallel()
	i := Icon{Name: "Cinnamon", Words: []string{"garam masala", "🍋"}}
	for name, want := range map[string]bool{
		"a stick of cinnamon": true, "cinnamons": true, "Garam masala, ground": true, "masala": false, "garam": false, "salt": false, "": false,
	} {
		if got := i.names(words.Of(name)); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// in is what a recipe has: "!" is said by a person, and "*" what someone
// never eats.
func in(t *testing.T, s *Store, id int64, version int) string {
	t.Helper()
	r := recipe(t, s, id, version)
	var out []string
	if r.Checked {
		out = append(out, "checked")
	}
	for _, i := range r.Has {
		text := i.Name + map[bool]string{false: i.Code}[i.Own()]
		if i.Sure {
			text += "!"
		}
		for _, n := range i.Never {
			text += "*" + n.Who
		}
		if i.From != "" {
			text += "(" + i.From + ")"
		}
		out = append(out, text)
	}
	return strings.Join(out, " ")
}

func TestContents(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	is := func(id int64, version int, want string) {
		t.Helper()
		if got := in(t, s, id, version); got != want {
			t.Errorf("version %d has\n%s\nwant\n%s", version, got, want)
		}
	}
	did := func(action int64, err error) int64 {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return action
	}
	id := add(t, s, Details{Title: "Pasta"}, Content{Ingredients: append(ingredients("200 g pasta", "1 onion", "100 g feta", "50 g butter", "10 g butter"),
		Ingredient{Name: "Sauce", Note: "with prawns"})})
	is(id, 0, "gluten(pasta) milk(feta, butter) crustaceans(Sauce)")

	// What someone here never eats is first; a guest's isn't said.
	update(t, s, SetTaste{User: 2, Subject: "Shrimp", Strength: "never"}, SetTaste{User: 1, Subject: "Butter", Strength: "avoid"},
		SetTaste{Guest: "Kim", Subject: "Milk", Strength: "never"}, SetTaste{Subject: "Prawns", Strength: "never"})
	is(id, 0, "crustaceans**Sam(Sauce) gluten(pasta) milk(feta, butter)")

	// A person says it has no gluten, and that it has nuts. What the page
	// didn't show is still to check.
	did(s.Check(t.Context(), alex, id, 0, []string{"gluten", "milk"}, []string{"milk", "nuts"}))
	if k := kind(t, s); k != "recipe.check Pasta" {
		t.Error(k)
	}
	is(id, 0, "crustaceans**Sam(Sauce) milk!(feta, butter) nuts!")
	all := did(s.Check(t.Context(), alex, id, 1, []string{"crustaceans", "milk", "nuts"}, []string{"crustaceans", "milk", "nuts"}))
	is(id, 1, "checked crustaceans!**Sam(Sauce) milk!(feta, butter) nuts!")
	if again := did(s.Check(t.Context(), alex, id, 1, []string{"crustaceans", "milk", "nuts"}, []string{"crustaceans", "milk", "nuts"})); again != 0 {
		t.Error("checking it again is an action")
	}
	undo(t, s, all)
	is(id, 1, "crustaceans**Sam(Sauce) milk!(feta, butter) nuts!")
	did(s.Check(t.Context(), alex, id, 1, []string{"crustaceans", "milk", "nuts"}, []string{"crustaceans", "milk", "nuts"}))

	// Another amount and order needs no new check, and another ingredient
	// does. What went with an ingredient goes with it.
	change := func(base int, do func(c *Content)) {
		t.Helper()
		if _, err := s.Edit(t.Context(), alex, id, base, "", func(_ *Details, c *Content) { do(c) }); err != nil {
			t.Fatal(err)
		}
	}
	change(1, func(c *Content) {
		c.Ingredients[0], c.Ingredients[1] = c.Ingredients[1], c.Ingredients[0]
		c.Tips = "Hot."
	})
	is(id, 2, "checked crustaceans!**Sam(Sauce) milk!(feta, butter) nuts!")
	change(2, func(c *Content) { c.Ingredients = append(c.Ingredients[:4:4], Ingredient{Name: "egg"}) })
	is(id, 3, "gluten(pasta) milk(feta, butter) egg(egg) nuts")
	if _, err := s.Restore(t.Context(), alex, id, 1); err != nil {
		t.Fatal(err)
	}
	is(id, 4, "checked crustaceans!**Sam(Sauce) milk!(feta, butter) nuts!")

	// An icon of the house's own is one more to check where its words are.
	did(s.SaveIcon(t.Context(), alex, Icon{Name: " Onion ", Drawing: "vegetable", Words: []string{" ceba", "", "onions?", "Ceba", "onion"}}))
	own, _, err := s.OwnIcons(t.Context())
	if err != nil || len(own) != 1 || own[0].Name != "Onion" || !slices.Equal(own[0].Words, []string{"ceba", "onions?"}) {
		t.Errorf("%+v, %v", own, err)
	}
	is(id, 4, "crustaceans!**Sam(Sauce) milk!(feta, butter) nuts! Onion(onion)")
	code := own[0].Code
	did(s.Check(t.Context(), alex, id, 4, []string{code}, []string{code}))
	is(id, 4, "checked crustaceans!**Sam(Sauce) milk!(feta, butter) nuts! Onion!(onion)")
	did(s.SaveIcon(t.Context(), alex, Icon{Code: code, Name: "Alliums", Drawing: "leaf", Words: []string{"onion"}}))
	if k := kind(t, s); k != "icon.edit Alliums" {
		t.Error(k)
	}
	is(id, 4, "checked crustaceans!**Sam(Sauce) milk!(feta, butter) nuts! Alliums!(onion)")
	gone := did(s.RemoveIcon(t.Context(), alex, 1))
	is(id, 4, "checked crustaceans!**Sam(Sauce) milk!(feta, butter) nuts!")
	undo(t, s, gone)
	is(id, 4, "checked crustaceans!**Sam(Sauce) milk!(feta, butter) nuts! Alliums!(onion)")

	// A hidden one is gone, but if someone never eats it.
	did(s.ShowIcons(t.Context(), alex, []string{"gluten"}))
	is(id, 4, "checked crustaceans!**Sam(Sauce) Alliums!(onion)")
	if _, hidden, err := s.OwnIcons(t.Context()); err != nil || len(hidden) != len(Icons)-1 || slices.Contains(hidden, "gluten") {
		t.Errorf("%v, %v", hidden, err)
	}
	if again := did(s.ShowIcons(t.Context(), alex, []string{"gluten"})); again != 0 {
		t.Error("hiding them again is an action")
	}
	did(s.ShowIcons(t.Context(), alex, Icons))
	is(id, 4, "checked crustaceans!**Sam(Sauce) milk!(feta, butter) nuts! Alliums!(onion)")

	if _, err := s.Delete(t.Context(), alex, id); err != nil {
		t.Fatal(err)
	}
}

// The same words can say something else.
func TestCheckedReading(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	id := add(t, s, Details{Title: "Toast"}, Content{Ingredients: ingredients("butter / vegan butter")})
	if _, err := s.Check(t.Context(), alex, id, 0, []string{"milk"}, []string{"milk"}); err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct{ name, want string }{
		{"Butter  / vegan butter", "checked milk!(butter / vegan butter)"},
		{"butter (vegan butter)", "checked milk!(butter / vegan butter)"},
		{"butter vegan butter", "milk(butter / vegan butter)"},
	} {
		if _, err := s.Edit(t.Context(), alex, id, i+1, "", func(_ *Details, c *Content) { c.Ingredients = []Ingredient{{Name: tc.name}} }); err != nil {
			t.Fatal(err)
		}
		if got := in(t, s, id, 0); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

// A reason is as an assistant writes it, so what it was of is there while
// an ingredient is that it may mean.
func TestCarriedReason(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	saved, _, err := s.add(t.Context(), alex, Details{Title: "Curry", Status: Queued}, Content{Ingredients: ingredients("1 tbsp green curry paste", "1 tin llet de coco", "1 tbsp dried shrimp")}, func(Named) bool { return true },
		[]Suggestion{{"crustaceans", "curry paste, often has shrimp"}, {"celery", "read the packet"}, {"fish", "curry paste"}, {"nuts", "llet de coco"}, {"sesame", "may have shrimp"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Check(t.Context(), alex, saved.Recipe, 1, []string{"crustaceans"}, []string{"crustaceans"}); err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct{ to, want string }{
		{"green curry paste, llet de coco, lime", "nuts(llet de coco) sesame(may have shrimp) fish(curry paste) crustaceans(curry paste, often has shrimp) celery(read the packet)"},
		{"green curry paste, fulla de llorer", "sesame(may have shrimp) fish(curry paste) crustaceans(curry paste, often has shrimp) celery(read the packet)"},
		{"red curry paste, fulla de llorer", "sesame(may have shrimp) fish(curry paste) crustaceans(curry paste, often has shrimp) celery(read the packet)"},
		{"lime", "sesame(may have shrimp) celery(read the packet)"},
	} {
		if _, err := s.Edit(t.Context(), alex, saved.Recipe, i+1, "", func(_ *Details, c *Content) {
			c.Ingredients = nil
			for name := range strings.SplitSeq(tc.to, ", ") {
				c.Ingredients = append(c.Ingredients, Ingredient{Name: name})
			}
		}); err != nil {
			t.Fatal(err)
		}
		if got := in(t, s, saved.Recipe, 0); got != tc.want {
			t.Errorf("with %s it has\n%s\nwant\n%s", tc.to, got, tc.want)
		}
	}
}

func TestIconsRefuse(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	try := func(i Icon) error {
		_, err := s.SaveIcon(t.Context(), alex, i)
		return err
	}
	if err := try(Icon{Name: "Cinnamon", Drawing: "spice"}); err != nil {
		t.Fatal(err)
	}
	refused(t, try(Icon{Name: " ", Drawing: "spice"}), "name", "cooking.error.name")
	refused(t, try(Icon{Name: "Clove", Drawing: "milk"}), "drawing", "error.choice")
	refused(t, try(Icon{Name: "cinnamón", Drawing: "leaf"}), "name", "cooking.error.taken")
	// An assistant calls the ones every house has by these.
	refused(t, try(Icon{Name: "Milk", Drawing: "bottle", Words: []string{"casein"}}), "name", "cooking.error.taken")
	refused(t, try(Icon{Code: "1", Name: "soy", Drawing: "bottle"}), "name", "cooking.error.taken")
	_, remove := s.RemoveIcon(t.Context(), alex, 7)
	_, check := s.Check(t.Context(), alex, 7, 0, nil, nil)
	for _, err := range []error{try(Icon{Code: "7", Name: "Clove", Drawing: "spice"}), try(Icon{Code: "x", Name: "Clove", Drawing: "spice"}), remove, check} {
		if err != house.ErrNotFound {
			t.Error(err)
		}
	}
}

func TestLeaveOut(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	add(t, s, Details{Title: "Salad"}, Content{Ingredients: ingredients("1 lettuce")})
	cheese := add(t, s, Details{Title: "Cheese on toast"}, Content{Ingredients: ingredients("1 slice bread", "20 g cheddar")})
	add(t, s, Details{Title: "Fish pie"}, Content{Ingredients: ingredients("200 g cod", "100 g butter")})
	find := func(want string, codes ...string) {
		t.Helper()
		all, err := s.Find(t.Context(), Query{LeaveOut: codes})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range all {
			got = append(got, r.Title+map[bool]string{true: "!"}[r.Checked])
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("without %v: %s, want %s", codes, strings.Join(got, ", "), want)
		}
	}
	find("Fish pie, Cheese on toast, Salad")
	find("Cheese on toast, Salad", "fish")
	find("Salad", "milk")
	find("Salad", "fish", "gluten")
	if _, err := s.Check(t.Context(), alex, cheese, 0, []string{"milk", "gluten"}, []string{"gluten"}); err != nil {
		t.Fatal(err)
	}
	find("Cheese on toast!, Salad", "milk")
	// An older version's don't count.
	if _, err := s.Edit(t.Context(), alex, cheese, 1, "", func(_ *Details, c *Content) { c.Ingredients[1].Name = "tofu" }); err != nil {
		t.Fatal(err)
	}
	find("Cheese on toast, Salad", "milk")
	find("Fish pie, Salad", "soy")
	// A hidden one that's asked for counts.
	if _, err := s.ShowIcons(t.Context(), alex, nil); err != nil {
		t.Fatal(err)
	}
	find("Cheese on toast, Salad", "fish")
}

func TestIconTools(t *testing.T) {
	a := newAssistant(t)
	if _, err := a.s.SaveIcon(t.Context(), alex, Icon{Name: "Cinnamon", Drawing: "spice", Words: []string{"garam masala"}}); err != nil {
		t.Fatal(err)
	}
	if got := a.call("kitchen_context", `{}`); !strings.Contains(got, "Icons of their own") || !strings.Contains(got, "\n- Cinnamon (garam masala)\n") {
		t.Error(got)
	}
	a.call("add_recipe", `{"title": "Curry", "steps": ["Stir."], "ingredients": [{"name": "garam masala"}, {"name": "stock"}],
		"contains": [{"icon": "gluten", "because": "stock, read the packet"}, {"icon": "cinnamon"}]}`)
	get := func(want string) {
		t.Helper()
		if got := a.call("get_recipe", `{"recipe": 1}`); !strings.Contains(got, "\nIn it: "+want+"\n") {
			t.Errorf("%s\nlacks %s", got, want)
		}
	}
	get("gluten (stock, read the packet)?, celery (stock)?, Cinnamon (garam masala)?. Nobody has checked those with a ?.")
	if _, err := a.s.Check(t.Context(), alex, 1, 0, []string{"gluten", "celery", "1"}, []string{"celery"}); err != nil {
		t.Fatal(err)
	}
	get("celery (stock). A person has checked.")
	// What a person said stands, and anything new is to check.
	if got := a.call("edit_recipe", `{"recipe": 1, "contains": [{"icon": "gluten", "because": "stock"}, {"icon": "celery", "because": "x"}]}`); !strings.HasPrefix(got, unchanged) {
		t.Error(got)
	}
	if got := a.call("edit_recipe", `{"recipe": 1, "contains": [{"icon": "mustard", "because": "the masala"}, {"icon": "lupin"}]}`); !strings.HasPrefix(got, "Changed R1 Curry") {
		t.Error(got)
	}
	get("celery (stock), mustard (the masala)?, lupin?. Nobody has checked those with a ?.")
	a.refuses("edit_recipe", `{"recipe": 1, "contains": [{"icon": "clove"}]}`, "contains cooking.error.icon")
	a.refuses("add_recipe", `{"title": "Tea", "steps": [], "ingredients": [], "contains": [{"icon": "1"}]}`, "contains cooking.error.icon")

	a.call("add_recipe", `{"title": "Salad", "steps": ["Toss."], "ingredients": [{"name": "lettuce"}]}`)
	a.call("add_recipe", `{"title": "Soup", "steps": ["Boil."], "ingredients": [{"name": "leeks"}]}`)
	if _, err := a.s.Check(t.Context(), alex, 2, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := a.call("get_recipe", `{"recipe": 2}`); !strings.Contains(got, "In it: no icons to show. A person has checked.") {
		t.Error(got)
	}
	if got := a.call("get_recipe", `{"recipe": 3}`); strings.Contains(got, "In it") {
		t.Error(got)
	}
	a.says("search_recipes", `{"leave_out": ["celery", "Cinnamon"]}`, "What's in these, a person has checked:\nR2 Salad | queued | never cooked\n"+
		"Not checked by anyone. It goes by their ingredients' names, so say so:\nR3 Soup | queued | never cooked\n")
	a.says("search_recipes", `{}`, "R3 Soup | queued | never cooked\nR2 Salad | queued | never cooked\nR1 Curry | queued | never cooked\n")
	a.refuses("search_recipes", `{"leave_out": ["clove"]}`, "leave_out cooking.error.icon")
}

func TestIconPages(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	add(t, b.s, Details{Title: "Pasta"}, Content{Ingredients: ingredients("200 g pasta", "20 g butter")})
	update(t, b.s, SetTaste{User: 2, Subject: "Milk", Strength: "never"}, SetTaste{User: 1, Subject: "Wheat", Strength: "never"}, SetTaste{User: 1, Subject: "Bread", Strength: "never"},
		SetTaste{Subject: "Lard", Strength: "never"})
	const at = "/cooking/r/1-pasta"
	page := b.Get(at).OK(200)
	page.Has(`<span class="of" aria-hidden="true">S</span>`, `<span class="of" aria-hidden="true">A</span>`, "sam never eats: Milk", "alex never eats: Wheat", "alex never eats: Bread",
		"<strong>Gluten</strong> pasta", `class="never maybe"`, `href="`+at+`/contains?version=1" data-hook="not-checked"`)
	b.Get(at+"/contains?version=1").OK(200).Has(`name="shown" value="milk"`, `name="icon" value="gluten" checked`, `name="icon" value="egg">`, "butter").Lacks(`value="egg" checked`)
	b.Get(at + "/contains?version=2").OK(404)
	b.Get("/cooking/r/2/contains").OK(404)
	b.Post(at+"/contains", url.Values{"version": {"0"}}).OK(404)
	b.Post(at+"/contains", url.Values{"version": {"3"}}).OK(404)
	b.Post(at+"/contains", url.Values{"version": {"1"}, "shown": {"milk", "gluten"}, "icon": {"gluten"}}).To(at)
	b.Get(at).OK(200).Has("<strong>Gluten</strong> pasta", "Checked what", `data-hook="check"`).Lacks("Not checked", "<strong>Milk</strong>", "maybe")
	b.edit(t, 1, 1, "", func(_ *Details, c *Content) { c.Ingredients = ingredients("1 onion", "2 quinces") })
	b.Get(at).OK(200).Has("Not checked").Lacks(`<span class="says"><strong>`)
	b.Get(at + "/contains").OK(200).Has("No icons to show")
	b.Post(at+"/contains", url.Values{"version": {"1"}, "shown": {"gluten"}}).To(at + "?version=1")
	b.Post(at+"/contains", url.Values{"version": {"2"}}).To(at)
	b.Get(at).OK(200).Lacks(`class="contains"`)
	add(t, b.s, Details{Title: "Only a name"}, Content{})
	add(t, b.s, Details{Title: "Junket"}, Content{Ingredients: ingredients("1 l milk")})
	b.Get("/cooking/r/3").OK(200).Has("<strong>Milk</strong><span")
	b.Get("/cooking/r/2").OK(200).Lacks(`class="contains"`)

	// The house's own.
	b.Get("/cooking/kitchen/tastes").OK(200).Has(`href="/cooking/icons"`)
	b.Get("/cooking/kitchen").OK(200).Lacks(`href="/cooking/icons"`)
	b.Get("/cooking/icons/own").OK(200).Has(`value="spice" aria-label="Spice" checked`).Lacks("/remove")
	b.Get("/cooking/icons/own?icon=1").OK(404)
	b.Post("/cooking/icons/own", url.Values{"name": {""}, "drawing": {"leaf"}, "words": {"a,b"}}).OK(422).Has(`value="leaf" aria-label="Leaf" checked`, `value="a, b"`)
	b.Post("/cooking/icons/own", url.Values{"icon": {"5"}, "name": {"Quince"}, "drawing": {"leaf"}}).OK(404)
	form := url.Values{"key": {"k"}, "name": {"Quince"}, "drawing": {"leaf"}, "words": {"membrillo, codony"}}
	b.Post("/cooking/icons/own", form).To("/cooking/icons")
	b.Post("/cooking/icons/own", form).To("/cooking/icons") // sent twice, saved once
	b.Get("/cooking/icons").OK(200).Has(`href="/cooking/icons/own?icon=1"`, "membrillo, codony", `value="milk" checked`)
	b.Get("/cooking/icons/own?icon=1").OK(200).Has(`value="membrillo, codony"`, `value="Quince"`, "/remove")
	b.Get(at).OK(200).Has("<strong>Quince</strong> quinces", "Not checked")
	b.Post("/cooking/icons", url.Values{"icon": {"milk", "fish"}}).To("/cooking/icons")
	b.Get("/cooking/icons").OK(200).Has(`value="milk" checked`, `value="egg">`)
	b.Post("/cooking/icons/own/remove", url.Values{"icon": {"1"}}).To("/cooking/icons")
	b.Post("/cooking/icons/own/remove", url.Values{"icon": {"1"}}).OK(404)
}

func TestWithoutPage(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	add(t, b.s, Details{Title: "Pasta"}, Content{Ingredients: ingredients("200 g pasta")})
	pie := add(t, b.s, Details{Title: "Pie"}, Content{Ingredients: ingredients("200 g cod")})
	add(t, b.s, Details{Title: "Jam"}, Content{Ingredients: ingredients("200 g plums")})
	if _, err := b.s.Check(t.Context(), alex, pie, 0, []string{"fish"}, []string{"fish"}); err != nil {
		t.Fatal(err)
	}
	b.Get("/cooking").OK(200).Has("Nothing left out", "Vegetarian", `data-hook="without">`).Lacks("Not checked yet", "of-group")
	r := b.Get("/cooking?without=gluten&without=nope&status=queued").OK(200).Has("Checked</h2>", "Not checked yet</h2>", `data-hook="without" open>`,
		`value="gluten" aria-label="Gluten" checked`, `<p class="meta">Gluten</p>`, `href="/cooking?without=gluten"`)
	if got := titles(r); got != "Pie, Jam" {
		t.Error(got)
	}
	const veg = "without=gluten&amp;without=fish&amp;without=crustaceans&amp;without=molluscs&amp;without=beef&amp;without=pork&amp;without=poultry&amp;without=lamb"
	r.Has(`href="/cooking?status=queued&amp;` + veg + `" data-ticks="without fish crustaceans molluscs beef pork poultry lamb" data-hook="vegetarian"`)
	r = b.Get("/cooking?" + strings.ReplaceAll(veg, "&amp;", "&")).OK(200).Has(`href="/cooking?without=gluten" aria-current="true" data-ticks=`).Lacks("Checked</h2>")
	if got := titles(r); got != "Jam" {
		t.Error(got)
	}
	// The icons nobody here needs aren't among those to pick, but what they
	// stand for isn't vegetarian for that.
	if _, err := b.s.ShowIcons(t.Context(), alex, []string{"gluten"}); err != nil {
		t.Fatal(err)
	}
	b.Get("/cooking").OK(200).Has(`href="/cooking?without=fish&amp;`).Lacks(`name="without" value="fish"`)
	r = b.Get("/cooking?without=fish").OK(200).Has(`value="fish" aria-label="Fish" checked`, `<p class="meta">Fish</p>`)
	if got := titles(r); got != "Jam, Pasta" {
		t.Error(got)
	}
	if _, err := b.s.Delete(t.Context(), alex, 3); err != nil {
		t.Fatal(err)
	}
	b.Get("/cooking?without=gluten&without=fish").OK(200).Has("No recipes without all of these", "Gluten, Fish")
	b.Get("/cooking?without=gluten&without=fish&q=plum").OK(200).Has("No recipes with plum")
}
