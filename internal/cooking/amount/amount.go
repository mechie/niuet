// Package amount reads the amounts recipes give ("1½ cups", "2-3 cloves",
// "to taste"), and scales, converts and shows them.
package amount

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mechie/niuet/internal/words"
)

// An Amount is how much of something. The zero Amount says nothing.
type Amount struct {
	Text string // as written; "" for one that was worked out
	// The number in it; 0 when it has none ("to taste") and Text is all
	// there is.
	Low  float64
	High float64 // the other end of a range; 0: no range
	Unit string  // a key of units; "": a count
}

// most is more than any recipe asks for, and few enough digits to show.
const most = 1e6

// Parse reads text as an amount. What it can't make out, wholly or in
// part, stays as text, which neither scales nor converts.
func Parse(text string) Amount {
	text = strings.Join(strings.Fields(text), " ")
	if a, rest := cut(text, whole); rest == "" {
		a.Text = text
		return a
	}
	return Amount{Text: text}
}

// Cut takes the amount off the start of an ingredient's line: "2 tbsp of
// soy sauce" is 2 tbsp and "soy sauce". A count of nothing else is of its
// own word: "2 ribs" is 2 and "ribs".
func Cut(line string) (a Amount, rest string) {
	line = strings.Join(strings.Fields(line), " ")
	a, rest = cut(line, whole)
	if a.Low == 0 {
		return Amount{}, line
	}
	if more(a.Unit, rest) {
		return Amount{}, line
	}
	if units[a.Unit].system == none && (rest == "" || strings.ContainsRune(",(", rune(rest[0]))) {
		a, rest = CutNumber(line)
	}
	a.Text = strings.TrimSpace(strings.TrimSuffix(line, rest))
	if a.Unit != "" {
		for _, of := range []string{"of ", "de ", "d'", "d’"} {
			if r, ok := strings.CutPrefix(rest, of); ok {
				if u, _ := cutUnit(r); a.Unit == "quart" && u != "" {
					return Amount{}, line // "un quart de litre": a fourth
				}
				return a, r
			}
		}
	}
	return a, rest
}

// more reports whether the amount goes on in rest. A measure can do so
// without a word between, "1 lb 4 oz", but "1 can 400 g tomatoes" is one
// can.
func more(unit, rest string) bool {
	if moreRE.MatchString(rest) {
		return true
	}
	if units[unit].system == none {
		return false
	}
	number := numberRE.FindString(rest)
	after := rest[len(number):]
	u, after := cutUnit(after[len(rangeRE.FindString(after)):]) // "1 lb 2-4 oz"
	return number != "" && units[u].system != none && whole(after)
}

const number = `(?:(\d{1,7})[ -](\d{1,3}) ?[/⁄] ?(\d{1,3})|(\d{1,3}) ?[/⁄] ?(\d{1,3})|(\d{1,7})? ?([½⅓⅔¼¾⅛⅜⅝⅞⅕⅖⅗⅘⅙⅚])|(\d{1,7}(?:[.,]\d{1,6})*))`

// groups is how many of a match's groups number has.
const groups = 8

var (
	numberRE = regexp.MustCompile(`^` + number)
	rangeRE  = regexp.MustCompile(`^(?: ?[-–—] ?| (?:to|or|a|o) )` + number)
	// longRE is a unit of more than a word: "unces líquides", "quart de galó".
	longRE = regexp.MustCompile(`^ ?(\pL+(?: de)? \pL+)`)
	unitRE = regexp.MustCompile(`^ ?((?:fl\.? ?)?[\pL·]+)\.?`)
	// moreRE is an amount that goes on after what was read of it.
	moreRE = regexp.MustCompile(`^(?:\+|(?i:(?:plus|and|més|más|i|y) |[-–—/] ?)` + number + `|(?i:(?:plus|and) an?|(?:més|más|i|y) una?) |(?i:(?:i|y) (?:mitj[aà]?|mig|medi[ao])(?: |$)))`)
	// hyphenRE is the rest of a word that a unit's name starts: "T-bone".
	hyphenRE = regexp.MustCompile(`^-\pL`)
	oneRE    = regexp.MustCompile(`^(?i:an?|una?) `)
)

var vulgar = map[string]float64{
	"½": 1. / 2, "⅓": 1. / 3, "⅔": 2. / 3, "¼": 1. / 4, "¾": 3. / 4, "⅛": 1. / 8, "⅜": 3. / 8, "⅝": 5. / 8, "⅞": 7. / 8,
	"⅕": 1. / 5, "⅖": 2. / 5, "⅗": 3. / 5, "⅘": 4. / 5, "⅙": 1. / 6, "⅚": 5. / 6,
}

// cut is Cut without the words between the amount and what it's of. With
// no number at the start, it returns the zero Amount and all of s. ends says
// whether a unit does where the rest starts.
func cut(s string, ends func(rest string) bool) (Amount, string) {
	if m := oneRE.FindString(s); m != "" {
		// "a pinch", but not "a chicken".
		if unit, rest := cutUnit(s[len(m)-1:]); unit != "" && ends(rest) {
			return Amount{Low: 1, Unit: unit}, strings.TrimSpace(rest)
		}
		return Amount{}, s
	}
	first := numberRE.FindStringSubmatch(s)
	if first == nil {
		return Amount{}, s
	}
	rest := s[len(first[0]):]
	second := rangeRE.FindStringSubmatch(rest)
	if second != nil {
		rest = rest[len(second[0]):]
	}
	unit, after := cutUnit(rest)
	if unit != "" && !ends(after) { // "1 kg-2 kg", "2 cups/480 ml", "2 T-bones"
		return Amount{}, s
	}
	a := Amount{Low: value(first, unit), Unit: unit}
	if second != nil {
		a.High = value(second, unit)
		if a.High <= a.Low {
			return Amount{}, s
		}
	}
	// A number running into something else ("3x", "7up", "1/0") isn't one.
	if a.Low <= 0 || max(a.Low, a.High) > most || unit == "" && rest != "" && rest[0] != ' ' {
		return Amount{}, s
	}
	return a, strings.TrimSpace(after)
}

// whole ends a unit where its word does.
func whole(rest string) bool {
	return rest == "" || strings.ContainsRune(" ,;:()", rune(rest[0]))
}

// value is the number a match of number holds; 0 for one that isn't.
func value(m []string, unit string) float64 {
	m = m[len(m)-groups:]
	n := func(i int) float64 {
		f, _ := strconv.ParseFloat(m[i], 64) // "": 0
		return f
	}
	var v float64
	switch {
	case m[2] != "":
		v = n(0) + n(1)/n(2)
	case m[4] != "":
		v = n(3) / n(4)
	case m[6] != "":
		v = n(5) + vulgar[m[6]]
	default:
		v = decimal(m[7], unit)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// decimal reads a number with either decimal separator. Three digits
// after one are thousands in the units that come in thousands, "1.000 g",
// and decimals in the others, "1.125 kg".
func decimal(s, unit string) float64 {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == ',' })
	thousands := (len(parts) > 2 || unit == "g" || unit == "ml" || unit == "mg") && parts[0] != "0" &&
		!slices.ContainsFunc(parts[1:], func(p string) bool { return len(p) != 3 })
	if len(parts) > 1 && !thousands {
		if len(parts) > 2 {
			return 0
		}
		s = parts[0] + "." + parts[1]
	} else {
		s = strings.Join(parts, "")
	}
	v, _ := strconv.ParseFloat(s, 64) // only digits and a point
	return v
}

// cutUnit takes a unit off the start of s, which may have a space before
// it.
func cutUnit(s string) (unit, rest string) {
	if m := longRE.FindStringSubmatch(s); m != nil {
		if code, ok := named[words.Fold(m[1])]; ok {
			return code, s[len(m[0]):]
		}
	}
	m := unitRE.FindStringSubmatch(s)
	if m == nil {
		return "", s
	}
	rest = s[len(m[0]):]
	if m[1] == "T" { // the one capital that matters: t is a teaspoon
		return "tbsp", rest
	}
	if code, ok := named[words.Fold(m[1])]; ok {
		return code, rest
	}
	return "", s
}

// Known reports whether a's unit is one the app has.
func (a Amount) Known() bool {
	_, ok := units[a.Unit]
	return ok
}

// Scale is a for factor times as much, rounded to what someone can
// measure.
func (a Amount) Scale(factor float64) Amount {
	if a.Low == 0 || factor == 1 {
		return a
	}
	round := units[a.Unit].scaled
	low := max(a.Low*factor, math.SmallestNonzeroFloat64) // not nothing, however little
	return between(round(low), round(a.High*factor), a.Unit)
}

// between is a range, or one number when rounding left no range.
func between(low, high float64, unit string) Amount {
	if high <= low {
		high = 0
	}
	return Amount{Low: low, High: high, Unit: unit}
}

// CutNumber is Cut for a number of things that aren't measured: "12
// muffins" is 12 and "muffins", and so are "2 pots" and "a pot", and "2
// T-bone steaks", where the T is no tablespoon.
func CutNumber(s string) (Amount, string) {
	s = strings.Join(strings.Fields(s), " ")
	a, rest := cut(s, func(rest string) bool { return whole(rest) || hyphenRE.MatchString(rest) })
	if a.Unit != "" {
		// The unit's word, or what's between the number and the rest.
		m := oneRE.FindString(s)
		if m == "" {
			m = numberRE.FindString(s)
			m += rangeRE.FindString(s[len(m):])
		}
		a.Unit, rest = "", strings.TrimSpace(s[len(m):])
	}
	return a, rest
}
