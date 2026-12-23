package amount

import (
	"regexp"
	"slices"
)

var (
	timeRE = regexp.MustCompile(`(?i)` + number + `(?:(?: ?[-–—] ?| (?:to|or|a|o) )` + number + `)?[ -]?(?:(h|hrs?|hours?|hor(?:a|es|as))|(min(?:s|ut[eo]?s?)?)|s|secs?|seconds?|seg(?:ons?|undos?))\b`)
	// Times that have no number.
	saidRE = regexp.MustCompile(`(?i)\b(?:(half an hour|mitja hora|media hora)|(an? hour|una hora)|(?:a|un) min[u]t[eo]?)\b`)
	halfRE = regexp.MustCompile(`^(?i: and a half| i mitja| i mig| y medi[ao])\b`)
	joinRE = regexp.MustCompile(`^(?i: | and | i | y |, )?$`)
)

// longest is the longest time worth a timer, in seconds.
const longest = 4 * 3600

// Times are the times in a step, in seconds, to set timers by: the
// shorter end of a range, when to look first. Those over a few hours are
// left out.
func Times(text string) []int {
	type found struct{ at, end, seconds, unit int }
	var all []found
	add := func(f found) {
		if m := halfRE.FindStringIndex(text[f.end:]); m != nil && f.unit > 1 {
			f.seconds += f.unit / 2
			f.end += m[1]
		}
		all = append(all, f)
	}
	for _, m := range timeRE.FindAllStringSubmatchIndex(text, -1) {
		group := make([]string, 1+groups)
		for i := range group {
			if m[2*i] >= 0 {
				group[i] = text[m[2*i]:m[2*i+1]]
			}
		}
		unit := 1
		switch {
		case m[2*(1+2*groups)] >= 0:
			unit = 3600
		case m[2*(2+2*groups)] >= 0:
			unit = 60
		}
		add(found{m[0], m[1], int(value(group, "")*float64(unit) + .5), unit})
	}
	for _, m := range saidRE.FindAllStringSubmatchIndex(text, -1) {
		f := found{m[0], m[1], 60, 60}
		if m[2] >= 0 {
			f.seconds, f.unit = 1800, 3600
		} else if m[4] >= 0 {
			f.seconds, f.unit = 3600, 3600
		}
		add(f)
	}
	slices.SortStableFunc(all, func(a, b found) int { return a.at - b.at })
	// "1 h 20 min" is one time.
	var whole []found
	for _, f := range all {
		if n := len(whole); n > 0 && f.seconds < whole[n-1].unit && f.unit < whole[n-1].unit && joinRE.MatchString(text[whole[n-1].end:f.at]) {
			f.at, f.seconds = whole[n-1].at, f.seconds+whole[n-1].seconds
			whole[n-1] = f
			continue
		}
		whole = append(whole, f)
	}
	var out []int
	for _, f := range whole {
		if f.seconds > 0 && f.seconds <= longest && !slices.Contains(out, f.seconds) {
			out = append(out, f.seconds)
		}
	}
	return out
}
