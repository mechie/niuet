package amount

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A Part is a piece of a text: plain, or a temperature with what it is in
// the other scale.
type Part struct {
	Text  string
	Other string // "": plain
}

// temperature is a number or a range in °C or °F, with all the digits,
// points and signs of each, so that one that isn't a temperature isn't
// read in part. The degree sign can be missing after three digits: "350F".
var temperature = regexp.MustCompile(`([-−–]?[\d.,]*\d)(?:( ?[-–] ?| (?:to|a|and|i|y) )([-−]?[\d.,]*\d))?(?: ?(?:°|º|degrees|graus) ?([CF])| ?([CF]))\b`)

// ranged is what makes "180 and 200 °C" a range.
var ranged = regexp.MustCompile(`(?i)\b(?:between|entre) $`)

// degree is a temperature's number: its sign, whole part and decimals.
var degree = regexp.MustCompile(`^([-−–]?)(\d{2,3})(?:[.,](\d{1,2}))?$`)

// both is what's between a temperature and the same one in the other scale.
var both = regexp.MustCompile(`^(?: ?[(/=,] ?| or | o )$`)

// Temperatures splits text at the temperatures in it. Joining the Texts
// gives text back. One given in both scales is plain.
func Temperatures(text string) []Part {
	var out []Part
	// last is the latest temperature, in the scale was, and as °F.
	at, last, was, wasF := 0, -1, "", [2]float64{}
	plain := func(to int) {
		if to > at {
			out = append(out, Part{Text: text[at:to]})
		}
	}
	for _, m := range temperature.FindAllStringSubmatchIndex(text, -1) {
		group := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return text[m[2*i]:m[2*i+1]]
		}
		start, first, second := m[0], group(1), group(3)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		word := unicode.IsLetter(before) || unicode.IsDigit(before) || before == '_'
		if bare := strings.TrimLeft(first, "-−–"); word && bare != first {
			// A dash after a word, "oven-180 °C", is no minus.
			start += len(first) - len(bare)
			first, word = bare, false
		}
		if joined := strings.TrimSpace(group(2)); joined != "" && !strings.ContainsAny(joined, "-–") && !wordRange(text[:start], first, joined, second) {
			start, first, second, word = m[6], second, "", false // "step 2 to 180 °C"
		}
		low := degree.FindStringSubmatch(first)
		scale := group(4)
		short := scale == ""
		if short {
			scale = group(5)
		}
		if low == nil || word || short && len(low[2]) < 3 {
			continue
		}
		other, inF := degrees(low, scale), [2]float64{fahrenheit(low, scale)}
		if second != "" {
			high := degree.FindStringSubmatch(second)
			if high == nil {
				continue
			}
			if h := degrees(high, scale); h != other {
				other += "–" + h
			}
			inF[1] = fahrenheit(high, scale)
		}
		if last >= 0 && scale != was && same(inF, wasF) && both.MatchString(text[at:start]) {
			out[last].Other, last = "", -1
			continue
		}
		to := " °C"
		if scale == "C" {
			to = " °F"
		}
		plain(start)
		last, was, wasF = len(out), scale, inF
		out = append(out, Part{Text: text[start:m[1]], Other: other + to})
		at = m[1]
	}
	plain(len(text))
	return out
}

// same reports whether two temperatures, or ranges, are one that a recipe
// gives in both scales, rounded to oven marks. Of one that's no range the
// second is 0, and it's the lowest of one that is.
func same(a, b [2]float64) bool {
	near := func(i int) bool { return math.Abs(a[i]-b[i]) <= 25 }
	return near(0) && (a[1] == 0 || b[1] == 0 || near(1))
}

// wordRange reports whether two numbers joined by a word are a range: "180 to
// 200", or "between 180 and 200", but not "for 20 to 180 °C".
func wordRange(before, low, joined, high string) bool {
	l, h := degree.FindStringSubmatch(low), degree.FindStringSubmatch(high)
	if l == nil || h == nil {
		return false
	}
	if a, b := parsed(l), parsed(h); math.Abs(a-b) > max(math.Abs(a), math.Abs(b))/2 {
		return false
	}
	return joined == "to" || joined == "a" || ranged.MatchString(before)
}

// parsed is a match of degree as a number.
func parsed(n []string) float64 {
	v, _ := strconv.ParseFloat(n[2]+"."+n[3], 64) // only digits
	if n[1] != "" {
		v = -v
	}
	return v
}

func fahrenheit(n []string, scale string) float64 {
	if scale == "C" {
		return parsed(n)*1.8 + 32
	}
	return parsed(n)
}

// degrees converts a temperature, a match of degree. An oven's is rounded
// to where its dial has marks; one below, as for meat or sugar, only to a
// whole degree.
func degrees(n []string, scale string) string {
	v := parsed(n)
	step := 1.
	if scale == "F" {
		if v >= 300 {
			step = 10
		}
		v = (v - 32) / 1.8
	} else {
		if v >= 150 {
			step = 25
		}
		v = v*1.8 + 32
	}
	return strconv.Itoa(int(math.Round(v/step) * step))
}
