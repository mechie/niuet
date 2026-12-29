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

// spacedMinus is a dash before a number that may be its sign or not.
var spacedMinus = regexp.MustCompile(`[-−] $`)

// degree is a temperature's number: its sign, whole part and decimals.
var degree = regexp.MustCompile(`^([-−–]?)(\d{2,3})(?:[.,](\d{1,2}))?$`)

// both is what's between a temperature and the same one in the other scale.
var both = regexp.MustCompile(`^(?: ?[(/=,] ?| or | o )$`)

// Temperatures splits text at the temperatures in it. Joining the Texts
// gives text back. One given in both scales is plain.
func Temperatures(text string) []Part {
	var out []Part
	// last is the latest temperature, in the scale was, and as °F.
	at, last, was, wasF := 0, -1, "", []float64(nil)
	end := -1 // of the one before, if it's a temperature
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
		if rest, ok := strings.CutPrefix(first, ","); ok && start == end {
			start, first = start+1, rest // "180°C,350°F"
		}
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
		if len(low[2]) == 2 && spacedMinus.MatchString(text[:start]) {
			continue // "at - 18 °C" is below zero, but "inside - 63 °C" isn't
		}
		one, inF := degrees(low, scale), []float64{fahrenheit(low, scale)}
		other := strconv.Itoa(one)
		if second != "" {
			high := degree.FindStringSubmatch(second)
			if high == nil {
				continue
			}
			inF = append(inF, fahrenheit(high, scale))
			switch h := degrees(high, scale); {
			case h == one:
			case h > one == (inF[1] > inF[0]):
				other += "–" + strconv.Itoa(h)
			default: // so near that rounding turns them round: "149.9–150 °C"
				other = strconv.Itoa(min(one, h))
			}
		}
		if last >= 0 && scale != was && same(inF, wasF) && both.MatchString(text[at:start]) {
			out[last].Other, last = "", -1
			end = m[1]
			continue
		}
		to := " °C"
		if scale == "C" {
			to = " °F"
		}
		plain(start)
		end = m[1]
		last, was, wasF = len(out), scale, inF
		out = append(out, Part{Text: text[start:m[1]], Other: other + to})
		at = m[1]
	}
	plain(len(text))
	return out
}

// same reports whether two temperatures, or ranges, are one that a recipe
// gives in both scales, rounded to oven marks. One that's no range is the
// lowest of one that is.
func same(a, b []float64) bool {
	near := func(i int) bool { return math.Abs(a[i]-b[i]) <= 25 }
	return near(0) && (len(a) == 1 || len(b) == 1 || near(1))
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
func degrees(n []string, scale string) int {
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
	return int(math.Round(v/step) * step)
}
