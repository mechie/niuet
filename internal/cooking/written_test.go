package cooking

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/i18n"
)

func printer(t *testing.T, lang string) *i18n.Printer {
	t.Helper()
	b, err := i18n.Merge(Messages)
	if err != nil {
		t.Fatal(err)
	}
	return b.For(lang)
}

// tricky has what a line of text can't tell apart, or would read as
// something else.
var tricky = Content{
	Yield: Yield{Low: 4, High: 6, Unit: "big ones"}, Active: 20, Total: 65,
	Ingredients: []Ingredient{
		{Name: "water", Amount: amount.Amount{Low: 1.5, Unit: "cup"}, Fixed: true, WhyFixed: "the cooker (a small one) needs it"},
		{Name: "salt", Amount: amount.Parse("to taste"), Note: "flaky"},
		{Name: "lentils", Amount: amount.Parse("300 g"), Note: "rinsed"},
		{Section: "Sauce", Name: "red, ripe tomatoes", Amount: amount.Parse("2-3")},
		{Section: "Sauce", Name: "oil", Fixed: true},
		{Section: "Sauce", Name: "- 1 odd one:", Optional: true},
		{Section: "On top", Name: "water", Amount: amount.Parse("1 tbsp"), Optional: true, Fixed: true, WhyFixed: "it's only for the pan"},
		{Name: "bread"},
	},
	Steps: []string{"1. Soak.\nOvernight.", "Boil at 180 °C.", "2) Rest."},
	Tips:  "Better\n\ntomorrow.",
}

// Opening the form and saving it changes nothing, and a change to one
// line changes only that.
func TestWrittenBack(t *testing.T) {
	t.Parallel()
	for _, lang := range i18n.Locales() {
		p := printer(t, lang)
		was := Recipe{Details: Details{Title: "Stew", Status: Keeper, Source: "Gran", Tags: []Tag{{"meal", "Dinner"}, {"other", "slow"}}}, Version: Version{Content: tricky}}
		got := was
		w := write(p, was)
		if err := w.read(p, &got); err != nil || !reflect.DeepEqual(got, was) {
			t.Errorf("%s: read back\n%+v, %v\nwant\n%+v\nfrom %+v", lang, got, err, was, w)
		}

		w.Ingredients = strings.Replace(w.Ingredients, "300 g", "250 g", 1)
		w.Steps = strings.Replace(w.Steps, "Boil", "Simmer", 1)
		w.Tags = "slow, New, Dinner"
		if err := w.read(p, &got); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(got.Tags); got != "[{other slow} { New} {meal Dinner}]" {
			t.Errorf("tags are %s", got)
		}
		c := Compare(tricky, got.Version.Content)
		if len(c.Ingredients) != 1 || c.Ingredients[0].To.Amount.Low != 250 || c.Ingredients[0].To.Note != "rinsed" ||
			!reflect.DeepEqual(c.Steps, []StepChange{{"Boil at 180 °C.", "Simmer at 180 °C."}}) || c.Yield || c.Time || c.Tips {
			t.Errorf("%s: changed %+v", lang, c)
		}
	}
}

func TestWriteIngredients(t *testing.T) {
	t.Parallel()
	const want = `1½ cups water (always this much: the cooker (a small one) needs it)
salt, to taste, flaky
300 g lentils, rinsed

Sauce:
2-3 red, ripe tomatoes
oil (always this much)
- 1 odd one: (optional)

On top:
1 tbsp water (optional) (always this much: it's only for the pan)

:
bread`
	p := printer(t, "en")
	if got := writeIngredients(p, tricky.Ingredients); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := writeIngredients(p, []Ingredient{{Section: "Sauce", Name: "oil"}}); got != "Sauce:\noil" {
		t.Errorf("starting with a group: %q", got)
	}
	if got := writeYield(p, Yield{Low: 1.5}); got != "1½" {
		t.Errorf("a yield of %q", got)
	}
}

func TestReadIngredients(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ lang, line, want string }{
		{"en", "300 g lentils, rinsed, twice", "300 g|lentils|rinsed, twice|"},
		{"en", "- 2 tbsp of oil (Optional)", "2 tbsp|oil||optional"},
		{"en", "• ½ onion", "½|onion||"},
		{"en", "☐ 1 (400 g) tin tomatoes", "1|(400 g) tin tomatoes||"},
		{"en", "200 ml water (optional) (always this much: the cooker needs it)", "200 ml|water||optional always the cooker needs it"},
		{"en", "2 cups water (always this much: the cooker (a small one) needs it) (optional)", "2 cups|water||optional always the cooker (a small one) needs it"},
		{"en", "1 onion (big) (optional)", "1|onion (big)||optional"},
		{"en", "1 egg (always this much)", "1|egg||always"},
		{"en", "bread (day-old)", "|bread (day-old)||"},
		{"en", "(optional)", "|||optional"},
		{"en", "optional)", "|optional)||"},
		{"en", "4 cloves", "4|cloves||"},
		{"en", "2-3 ribs, sliced (optional)", "2-3|ribs|sliced|optional"},
		{"en", "2 cloves (whole)", "2|cloves (whole)||"},
		{"en", "2 cloves of garlic", "2 cloves|garlic||"},
		{"en", "300 g", "300 g|||"},
		{"ca", "2 ous (opcional)", "2|ous||optional"},
		{"ca", "1,5 kg de patates, a daus", "1,5 kg|patates|a daus|"},
	} {
		g := readIngredients(printer(t, tt.lang), tt.line, nil)
		if len(g) != 1 {
			t.Fatalf("%s: %+v", tt.line, g)
		}
		var how []string
		if g[0].Optional {
			how = append(how, "optional")
		}
		if g[0].Fixed {
			how = append(how, strings.TrimSpace("always "+g[0].WhyFixed))
		}
		if got := strings.Join([]string{g[0].Amount.Text, g[0].Name, g[0].Note, strings.Join(how, " ")}, "|"); got != tt.want {
			t.Errorf("%s: %s, want %s", tt.line, got, tt.want)
		}
	}

	// Two that read the same are each the one in its group.
	worked := amount.Amount{Low: 1, Unit: "cup"}
	twice := readIngredients(printer(t, "en"), "A:\n1 cup oil\n:\n1 cup oil", []Ingredient{{Name: "oil", Amount: worked}, {Section: "A", Name: "oil", Amount: amount.Parse("1 cup")}})
	if twice[0].Amount.Text != "1 cup" || twice[1].Amount != worked {
		t.Errorf("each in its group: %+v", twice)
	}

	// A line can be both a group and an ingredient of it.
	odd := []Ingredient{{Section: "Sauce", Name: "Sauce:"}, {Section: "Sauce", Name: "oil"}, {Section: "- Top", Name: "egg"}}
	if got := readIngredients(printer(t, "en"), writeIngredients(printer(t, "en"), odd), odd); !reflect.DeepEqual(got, odd) {
		t.Errorf("a line that's both: %+v", got)
	}
	if got := readIngredients(printer(t, "en"), "- Sauce:\n- 2 tomatoes", nil); len(got) != 1 || got[0].Section != "Sauce" || got[0].Name != "tomatoes" {
		t.Errorf("a pasted group: %+v", got)
	}

	// Lines move between groups, twice the same is two, and each old
	// ingredient is used once.
	p := printer(t, "en")
	was := []Ingredient{{Name: "oil", Fixed: true, WhyFixed: "x"}, {Section: "A", Name: "oil"}}
	var got []string
	for _, g := range readIngredients(p, "A:\noil\noil\n\nB :\noil (always this much: x)\n:\noil", was) {
		got = append(got, fmt.Sprint(g.Section, "/", g.Name, g.Fixed))
	}
	if s := strings.Join(got, " "); s != "A/oilfalse A/oilfalse B/oiltrue /oilfalse" {
		t.Errorf("groups: %s", s)
	}
}

// A copy in another group doesn't take what an untouched line is.
func TestReadIngredientsCopied(t *testing.T) {
	was := []Ingredient{{Section: "Sauce", Name: "red, ripe tomatoes"}}
	got := readIngredients(printer(t, "en"), "red, ripe tomatoes\nSauce:\nred, ripe tomatoes", was)
	if want := []Ingredient{{Name: "red", Note: "ripe tomatoes"}, was[0]}; !reflect.DeepEqual(got, want) {
		t.Errorf("copied: %+v", got)
	}
	got = readIngredients(printer(t, "en"), "red, ripe tomatoes\nSauce:\nsalt", was)
	if want := []Ingredient{{Name: "red, ripe tomatoes"}, {Section: "Sauce", Name: "salt"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("moved: %+v", got)
	}
}

func TestReadSteps(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ text, want string }{
		{"Mix.\nBake.", "Mix.|Bake."},
		{" 1. Mix.\r\n2) Bake.\r\n10. Eat 2.\n100. Rest. ", "Mix.|Bake.|Eat 2.|Rest."},
		{"Mix\nwell.\n \n\nBake.", "Mix\nwell.|Bake."},
		{"1.5 l of water in.", "1.5 l of water in."},
		{"3. Kept.\n4. Not.", "3. Kept.|Not."},
	} {
		if got := strings.Join(readSteps(tt.text, []string{"3. Kept.", "x"}), "|"); got != tt.want {
			t.Errorf("%q: %q, want %q", tt.text, got, tt.want)
		}
	}
}

// A step with an empty line in it, as an assistant may write, stays one
// while another changes.
func TestReadStepsWhole(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		was        []string
		text, want string
	}{
		{[]string{"Soak.\n\nOvernight.", "Boil."}, "Soak.\n\nOvernight.\n\nBoil.\n\nEat.", "Soak.\n\nOvernight.|Boil.|Eat."},
		{[]string{"Soak.", "Soak.\n\nOvernight.", "Boil."}, "Wash.\n\nSoak.\n\nOvernight.", "Wash.|Soak.\n\nOvernight."},
		{[]string{"Soak.\n\nOver", "Boil."}, "Soak.\n\nOvernight.", "Soak.|Overnight."},
		{[]string{"Soak.\nOvernight."}, "Soak.\nAll night.", "Soak.\nAll night."},
		{[]string{"Soak.\nOvernight.", "Boil."}, "Soak.\nOvernight.", "Soak.\nOvernight."},
		{[]string{"Soak.", "Boil."}, "Soak.\nEat.", "Soak.|Eat."},
		{[]string{"Soak.\nOvernight.", "Boil."}, "Fry.\nEat.", "Fry.|Eat."},
		{[]string{"Soak."}, "", ""},
	} {
		if got := strings.Join(readSteps(tt.text, tt.was), "|"); got != tt.want {
			t.Errorf("%q over %q: %q, want %q", tt.text, tt.was, got, tt.want)
		}
	}
}

// One spelled another way keeps its kind.
func TestReadTags(t *testing.T) {
	t.Parallel()
	r := Recipe{Details: Details{Tags: []Tag{{"meal", "Lunch"}, {"cuisine", "Thai"}}}}
	if err := (written{Tags: "lunch, Thai, new"}).read(printer(t, "en"), &r); err != nil || fmt.Sprint(r.Tags) != "[{meal lunch} {cuisine Thai} { new}]" {
		t.Errorf("%v, %v", r.Tags, err)
	}
	r.Tags = []Tag{{"season", "Tardor càlida"}}
	if err := (written{Tags: "tardor calida"}).read(printer(t, "ca"), &r); err != nil || r.Tags[0].Kind != "season" {
		t.Errorf("%v, %v", r.Tags, err)
	}
	if _, err := (Details{Title: "Pie", Status: Queued, Tags: []Tag{{"meal", "Lunch, late"}}}).clean(); err == nil {
		t.Error("a tag has a comma")
	}
}

// Names that look like groups, or like what else a line can say.
func TestOddIngredientNames(t *testing.T) {
	p := printer(t, "en")
	was := []Ingredient{{Section: "Pan", Name: "oil"}, {Section: "Sauce", Name: "tomato"}, {Section: "Pan", Name: "Sauce:"}}
	if got := readIngredients(p, strings.ReplaceAll(writeIngredients(p, was), "\n", "\r\n"), was); !reflect.DeepEqual(got, was) {
		t.Errorf("untouched: %+v", got)
	}
	was = []Ingredient{{Section: "Sauce", Name: "Sauce:"}, {Section: "Sauce", Name: "oil"}}
	if got, want := readIngredients(p, writeIngredients(p, was)+"\nsalt", was), append(was, Ingredient{Section: "Sauce", Name: "salt"}); !reflect.DeepEqual(got, want) {
		t.Errorf("with one more: %+v", got)
	}
	if got := readIngredients(p, "x optional)", nil); len(got) != 1 || got[0].Optional || got[0].Name != "x optional)" {
		t.Errorf("a parenthesis nothing opens: %+v", got)
	}
}

// A tag that stays keeps the kind it has by now, not the one it had when
// the form was read.
func TestChangedTagKinds(t *testing.T) {
	was := written{Title: "Stew", Tags: "Dinner"}
	sent := written{Title: "Stew", Tags: "dinner, Fast"}
	now := Details{Title: "Bean stew", Tags: []Tag{{"other", "Dinner"}}}
	sent.changed(was, Details{Title: "Stew", Tags: []Tag{{"meal", "dinner"}, {"", "Fast"}}}, &now)
	if want := (Details{Title: "Bean stew", Tags: []Tag{{"other", "dinner"}, {"", "Fast"}}}); !reflect.DeepEqual(now, want) {
		t.Errorf("got %+v, want %+v", now, want)
	}
}
