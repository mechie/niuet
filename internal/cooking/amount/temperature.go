package amount

import (
	"math"
	"regexp"
	"strconv"
)

// A Part is a piece of a text: plain, or a temperature with what it is in
// the other scale.
type Part struct {
	Text  string
	Other string // "": plain
}

// temperature is a number or a range in °C or °F. The degree sign can be
// missing after three digits: "350F".
var temperature = regexp.MustCompile(`\b(\d{2,3})(?: ?([-–]) ?(\d{2,3}))?(?: ?(?:°|º|degrees|graus) ?([CF])| ?([CF]))\b`)

// Temperatures splits text at the temperatures in it. Joining the Texts
// gives text back.
func Temperatures(text string) []Part {
	var out []Part
	at := 0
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
		scale := group(4)
		if scale == "" {
			if scale = group(5); len(group(1)) < 3 {
				continue
			}
		}
		other := degrees(group(1), scale)
		if high := group(3); high != "" {
			if h := degrees(high, scale); h != other {
				other += "–" + h
			}
		}
		plain(m[0])
		to := " °C"
		if scale == "C" {
			to = " °F"
		}
		out = append(out, Part{Text: text[m[0]:m[1]], Other: other + to})
		at = m[1]
	}
	plain(len(text))
	return out
}

// degrees converts a temperature. An oven's is rounded to where its dial
// has marks; one below, as for meat or sugar, only to a whole degree.
func degrees(s, scale string) string {
	v, _ := strconv.ParseFloat(s, 64) // two or three digits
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
