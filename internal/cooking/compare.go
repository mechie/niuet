package cooking

import (
	"slices"

	"github.com/mechie/niuet/internal/words"
)

// A Comparison is what differs from one content to another.
type Comparison struct {
	Yield, Time, Tips bool
	Ingredients       []IngredientChange
	Order             bool // of the ingredients both have
	Steps             []StepChange
}

// An IngredientChange is an ingredient that changed: From nil for a new
// one, To nil for one that's gone.
type IngredientChange struct{ From, To *Ingredient }

// Name is the ingredient's, as it is now, or was.
func (c IngredientChange) Name() string {
	if c.To != nil {
		return c.To.Name
	}
	return c.From.Name
}

// A StepChange is a step that changed: From "" for a new one, To "" for
// one that's gone.
type StepChange struct{ From, To string }

// Compare says what changed from was to now, in now's order.
func Compare(was, now Content) Comparison {
	c := Comparison{
		Yield: was.Yield != now.Yield,
		Time:  was.Active != now.Active || was.Total != now.Total,
		Tips:  was.Tips != now.Tips,
	}
	// An ingredient is the same one by its name, first what's just as it
	// was, then in the same group: a recipe can have oil in two, or twice.
	from := make([]int, len(now.Ingredients)) // where each was, or -1
	for i := range from {
		from[i] = -1
	}
	for _, same := range []func(o, g Ingredient) bool{
		func(o, g Ingredient) bool { return o == g },
		func(o, g Ingredient) bool { return o.Section == g.Section },
		func(_, _ Ingredient) bool { return true },
	} {
		for i, g := range now.Ingredients {
			if from[i] < 0 {
				for at, o := range was.Ingredients {
					if words.Key(o.Name) == words.Key(g.Name) && same(o, g) && !slices.Contains(from, at) {
						from[i] = at
						break
					}
				}
			}
		}
	}
	last := -1
	for i, g := range now.Ingredients {
		var old *Ingredient
		if at := from[i]; at >= 0 {
			old = &was.Ingredients[at]
			c.Order = c.Order || at < last
			last = at
		}
		if old == nil || *old != g {
			c.Ingredients = append(c.Ingredients, IngredientChange{From: old, To: &g})
		}
	}
	for i, g := range was.Ingredients {
		if !slices.Contains(from, i) {
			c.Ingredients = append(c.Ingredients, IngredientChange{From: &g})
		}
	}
	c.Steps = compareSteps(was.Steps, now.Steps)
	return c
}

// compareSteps finds the longest run of steps both have, in order, and
// pairs up what was changed between them.
func compareSteps(was, now []string) []StepChange {
	// common[i][j] is how many steps was[i:] and now[j:] share.
	common := make([][]int, len(was)+1)
	for i := range common {
		common[i] = make([]int, len(now)+1)
	}
	for i := len(was) - 1; i >= 0; i-- {
		for j := len(now) - 1; j >= 0; j-- {
			if was[i] == now[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	var out []StepChange
	var gone, added []string
	flush := func() {
		for i := range max(len(gone), len(added)) {
			var c StepChange
			if i < len(gone) {
				c.From = gone[i]
			}
			if i < len(added) {
				c.To = added[i]
			}
			out = append(out, c)
		}
		gone, added = nil, nil
	}
	i, j := 0, 0
	for i < len(was) || j < len(now) {
		switch {
		case i < len(was) && j < len(now) && was[i] == now[j]:
			flush()
			i, j = i+1, j+1
		case j == len(now) || i < len(was) && common[i+1][j] >= common[i][j+1]:
			gone = append(gone, was[i])
			i++
		default:
			added = append(added, now[j])
			j++
		}
	}
	flush()
	return out
}
