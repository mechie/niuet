package amount

import (
	"math"
	"regexp"
	"strconv"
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
var temperature = regexp.MustCompile(`([-−–]?[\d.,]*\d)(?: ?[-–] ?([-−]?[\d.,]*\d))?(?: ?(?:°|º|degrees|graus) ?([CF])| ?([CF]))\b`)

// degree is a temperature's number: its sign, whole part and decimals.
var degree = regexp.MustCompile(`^([-−–]?)(\d{2,3})(?:[.,](\d{1,2}))?$`)

// both is what's between a temperature and the same one in the other scale.
var both = regexp.MustCompile(`^(?: ?[(/=,] ?| or | o )$`)

// Temperatures splits text at the temperatures in it. Joining the Texts
// gives text back. One given in both scales is plain.
func Temperatures(text string) []Part {
	var out []Part
	// last is the latest temperature, in the scale was, and as °F.
	at, last, was, wasF := 0, -1, "", 0.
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
		start := m[0]
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		word := unicode.IsLetter(before) || unicode.IsDigit(before) || before == '_'
		low := degree.FindStringSubmatch(group(1))
		if low != nil && low[1] != "" && word {
			// A dash after a word, "oven-180 °C", is no minus.
			start += len(low[1])
			low[1], word = "", false
		}
		scale := group(3)
		short := scale == ""
		if short {
			scale = group(4)
		}
		if low == nil || word || short && len(low[2]) < 3 {
			continue
		}
		other := degrees(low, scale)
		if group(2) != "" {
			high := degree.FindStringSubmatch(group(2))
			if high == nil {
				continue
			}
			if h := degrees(high, scale); h != other {
				other += "–" + h
			}
		}
		inF := fahrenheit(low, scale)
		// What a recipe gives in both scales is rounded to oven marks.
		if last >= 0 && scale != was && math.Abs(inF-wasF) <= 25 && both.MatchString(text[at:start]) {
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
