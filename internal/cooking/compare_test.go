package cooking

import (
	"slices"
	"testing"

	"github.com/mechie/niuet/internal/cooking/amount"
)

func TestCompare(t *testing.T) {
	was := Content{
		Yield: Yield{Low: 4}, Active: 10, Total: 30, Tips: "x",
		Ingredients: []Ingredient{
			{Section: "Base", Name: "Oil", Amount: amount.Parse("1 tbsp")},
			{Name: "Rice", Amount: amount.Parse("1 cup")},
			{Section: "Sauce", Name: "Oil", Amount: amount.Parse("2 tbsp")},
			{Name: "Lime"},
		},
	}
	if c := Compare(was, was); c.Yield || c.Time || c.Tips || c.Order || c.Ingredients != nil || c.Steps != nil {
		t.Errorf("the same: %+v", c)
	}
	fruit := func(names ...string) (c Content) {
		for _, n := range names {
			c.Ingredients = append(c.Ingredients, Ingredient{Name: n})
		}
		return c
	}
	if c := Compare(fruit("🍋", "🌶"), fruit("🌶")); len(c.Ingredients) != 1 || c.Ingredients[0].From.Name != "🍋" || c.Ingredients[0].To != nil {
		t.Errorf("names without letters: %+v", c.Ingredients)
	}
	now := Content{
		Yield: Yield{Low: 4}, Active: 10, Total: 35, Tips: "x",
		Ingredients: []Ingredient{
			{Name: "Lemon"},
			{Section: "Sauce", Name: "Oil", Amount: amount.Parse("2 tbsp")},
			{Section: "Pot", Name: "rice", Amount: amount.Parse("2 cups")},
			{Section: "Base", Name: "Oil", Amount: amount.Parse("3 tbsp")},
		},
	}
	c := Compare(was, now)
	if c.Yield || !c.Time || c.Tips || !c.Order {
		t.Errorf("%+v", c)
	}
	var got []string
	for _, g := range c.Ingredients {
		s := g.Name() + ":"
		if g.From != nil {
			s += " from " + g.From.Amount.Text
		}
		if g.To != nil {
			s += " to " + g.To.Amount.Text
		}
		got = append(got, s)
	}
	if want := []string{"Lemon: to ", "rice: from 1 cup to 2 cups", "Oil: from 1 tbsp to 3 tbsp", "Lime: from "}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	// Only what both have can be in another order.
	now = was
	now.Ingredients = slices.Concat([]Ingredient{{Name: "Salt"}}, was.Ingredients[1:])
	if c := Compare(was, now); c.Order || len(c.Ingredients) != 2 {
		t.Errorf("%+v", c)
	}
	// One of two that's gone is the one in the other group.
	now.Ingredients = slices.Delete(slices.Clone(was.Ingredients), 2, 3)
	if c := Compare(was, now); len(c.Ingredients) != 1 || c.Ingredients[0].To != nil || c.Ingredients[0].From.Section != "Sauce" {
		t.Errorf("%+v", c)
	}
	// Of two in one group, what's as it was isn't taken for the other.
	was.Ingredients = []Ingredient{{Name: "Oil", Amount: amount.Parse("1 tbsp")}, {Name: "Oil", Amount: amount.Parse("2 tbsp")}}
	now.Ingredients = was.Ingredients[1:]
	if c := Compare(was, now); len(c.Ingredients) != 1 || c.Ingredients[0].To != nil || c.Ingredients[0].From.Amount.Low != 1 {
		t.Errorf("one of two oils gone: %+v", c.Ingredients)
	}
	now.Ingredients = []Ingredient{was.Ingredients[1], was.Ingredients[0]}
	if c := Compare(was, now); len(c.Ingredients) != 0 || !c.Order {
		t.Errorf("two oils swapped: %+v", c)
	}
	// Both changed, each is still its own group's.
	was.Ingredients[0].Section, was.Ingredients[1].Section = "Base", "Sauce"
	now.Ingredients = []Ingredient{{Section: "Sauce", Name: "Oil"}, {Section: "Base", Name: "Oil"}}
	if c := Compare(was, now); len(c.Ingredients) != 2 || c.Ingredients[0].From.Section != "Sauce" || c.Ingredients[1].From.Section != "Base" {
		t.Errorf("two oils changed: %+v", c.Ingredients)
	}
	for _, change := range []func(*Content){
		func(c *Content) { c.Yield.High = 6 }, func(c *Content) { c.Active = 5 }, func(c *Content) { c.Tips = "" },
	} {
		now := was
		change(&now)
		if c := Compare(was, now); !c.Yield && !c.Time && !c.Tips {
			t.Errorf("no change seen in %+v", now)
		}
	}
}

func TestCompareSteps(t *testing.T) {
	for name, tc := range map[string]struct {
		was, now []string
		want     []StepChange
	}{
		"same":     {[]string{"a", "b"}, []string{"a", "b"}, nil},
		"changed":  {[]string{"a", "b", "c"}, []string{"a", "B", "c"}, []StepChange{{"b", "B"}}},
		"added":    {[]string{"a", "c"}, []string{"a", "b", "c"}, []StepChange{{"", "b"}}},
		"at ends":  {[]string{"b"}, []string{"a", "b", "c"}, []StepChange{{"", "a"}, {"", "c"}}},
		"removed":  {[]string{"a", "b", "c"}, []string{"b"}, []StepChange{{"a", ""}, {"c", ""}}},
		"two ways": {[]string{"a", "b", "z"}, []string{"c", "z"}, []StepChange{{"a", "c"}, {"b", ""}}},
		"swapped":  {[]string{"a", "b"}, []string{"b", "a"}, []StepChange{{"a", ""}, {"", "a"}}},
		"all new":  {nil, []string{"a"}, []StepChange{{"", "a"}}},
		"none":     {[]string{"a"}, nil, []StepChange{{"a", ""}}},
		"longest":  {[]string{"x", "a", "b", "c"}, []string{"a", "b", "c", "x"}, []StepChange{{"x", ""}, {"", "x"}}},
	} {
		if got := compareSteps(tc.was, tc.now); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
