// Package words matches what someone types against what is stored:
// without accents or capitals, and forgiving about plurals.
package words

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// Of splits text into its words, lowercased and without accents.
// Apostrophes part words ("l'all" has "all") and the Catalan "l·l" is one
// letter.
func Of(texts ...string) []string {
	var out []string
	for _, s := range texts {
		s = strings.ReplaceAll(norm.NFD.String(lower(s)), "·", "")
		s = strings.Map(func(r rune) rune {
			if unicode.IsMark(r) {
				return -1
			}
			return r
		}, s)
		out = append(out, strings.FieldsFunc(s, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r) // ½ too
		})...)
	}
	return out
}

// lower is s in the one form all its capitalizations have, which isn't
// always lower case: a Greek word's last σ is another letter there.
func lower(s string) string { return cases.Fold().String(s) }

// Line is s on one line, and Text s with its lines kept, both without
// space around them. The Text of a Text is the same: a carriage return
// stays only where no line ends after it.
func Line(s string) string { return strings.Join(strings.Fields(s), " ") }

func Text(s string) string { return strings.TrimSpace(newline.ReplaceAllString(s, "\n")) }

var newline = regexp.MustCompile(`\r+\n`)

// Fold is s as its words, for telling whether two texts are the same but
// for accents, capitals and punctuation.
func Fold(s string) string { return strings.Join(Of(s), " ") }

// Key is what two names that count as one share: their words, or for one
// without any ("🍋") the name itself in lower case and without extra spaces.
func Key(name string) string {
	if k := Fold(name); k != "" {
		return k
	}
	return strings.Join(strings.Fields(lower(name)), " ")
}

// Typed reports whether every word of query names one of in or starts it,
// as while someone is still typing.
func Typed(query string, in []string) bool {
	return all(query, in, func(q, w string) bool { return strings.HasPrefix(w, q) || same(q, w) })
}

// Named reports whether every word of query is one of in, singular or
// plural: "egg" names "eggs", not "eggplant".
func Named(query string, in []string) bool { return all(query, in, same) }

func all(query string, in []string, match func(q, w string) bool) bool {
	for _, q := range Of(query) {
		if !slices.ContainsFunc(in, func(w string) bool { return match(q, w) }) {
			return false
		}
	}
	return true
}

func same(q, w string) bool {
	ws := singulars(w)
	return slices.ContainsFunc(singulars(q), func(q string) bool { return slices.Contains(ws, q) })
}

// endings are how English and Catalan plurals end, and what the singular
// may have there.
var endings = []struct{ plural, singular string }{
	{"s", ""},      // onions
	{"es", ""},     // tomatoes
	{"ies", "y"},   // berries
	{"es", "a"},    // cebes
	{"gues", "ga"}, // pastanagues
	{"ques", "ca"}, // mosques
	{"ges", "ja"},  // taronges, typos:ignore-line
	{"ns", ""},     // llimons
	{"os", ""},     // peixos
	{"ves", "f"},   // leaves
}

// Singulars is a word and what it may be the plural of: two words are the
// same but for number if they share one.
func Singulars(w string) []string { return singulars(w) }

func singulars(w string) []string {
	out := []string{w}
	if len(w) < 4 && w != "ous" || strings.HasSuffix(w, "ss") {
		return out
	}
	for _, e := range endings {
		if stem, ok := strings.CutSuffix(w, e.plural); ok {
			out = append(out, stem+e.singular)
		}
	}
	return out
}
