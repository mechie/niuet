package cooking

import (
	"slices"
	"strings"

	"github.com/mechie/niuet/internal/words"
)

// describe are words that say what an ingredient is like rather than what
// it is: "until dark" isn't about the dark chocolate. They're in every
// language a recipe may be written in.
var describe = words.Of(`and of with the for in to a or cooked raw fresh dried dry frozen canned tinned hot cold warm dark light
	white black red green brown yellow large small big medium ground whole chopped diced sliced grated minced melted rinsed peeled
	instant good extra virgin plain smoked sweet spring finely cup half purpose
	d de del dels l la les el els los las lo un una amb con sense sin al a i y o en per para ben muy molt
	fresc fresca fresco sec seca seco cuit cuita picat picada picado ratllat ratllada rallado gran grans grande grandes petit petita pequeño
	blanc blanca blanco negre negra negro vermell vermella rojo roja verd verda verde groc fosc dolç dolça dulce calent calenta caliente fred freda frío fría`)

// used are the ingredients a step talks about, by their place in in: those
// it names, wholly or by a word only one of them has, and all of a group
// it names. "Add the tomatoes" is about every kind there is.
func used(step string, in []Ingredient) []int {
	said := words.Of(step)
	is := func(word string) bool { return words.Named(word, said) }
	names := make([][]string, len(in)) // what each is called, without what it's like
	for i, g := range in {
		name := words.Of(g.Name)
		names[i] = slices.DeleteFunc(slices.Clone(name), func(w string) bool {
			// All is garlic in Catalan, but not in all-purpose.
			return slices.Contains(describe, w) || strings.Trim(w, "0123456789") == "" || w == "all" && slices.Contains(name, "purpose")
		})
	}
	sure := make([]bool, len(in))
	for i, g := range in {
		sure[i] = words.Fold(g.Name) != "" && words.Named(g.Name, said) || words.Fold(g.Section) != "" && words.Named(g.Section, said)
	}
	having := func(word string) (out []int) {
		for i, name := range names {
			if words.Named(word, name) {
				out = append(out, i)
			}
		}
		return out
	}
	for i, name := range names {
		for _, w := range name {
			if is(w) && len(having(w)) == 1 {
				sure[i] = true
			}
		}
	}
	// A word several have, when nothing else says which.
	shared := make([]bool, len(in))
	for i, name := range names {
		for _, w := range name {
			if is(w) && !slices.ContainsFunc(having(w), func(j int) bool { return sure[j] }) {
				shared[i] = true
			}
		}
	}
	var out []int
	for i := range in {
		if sure[i] || shared[i] {
			out = append(out, i)
		}
	}
	return out
}
