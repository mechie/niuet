package amount

import (
	"regexp"
	"slices"
)

var (
	timeRE = regexp.MustCompile(`(?i)` + number + `(?:(?: ?[-–—] ?| (?:to|or|a|o) )` + number + `)?[ -]?(?:(h|hrs?|hours?|hor(?:a|es|as))|(min(?:s|ut[eo]?s?)?)|s|secs?|seconds?|seg(?:ons?|undos?))\b`)
	// Times that have no number.
	saidRE = regexp.MustCompile(`(?i)\b(?:(half an hour|mitja hora|media hora)|(an? hour|una hora)|(?:a|un) min[u]t[eo]?)\b(?:( and a half| i mitja| y media)\b)?`)
	joinRE = regexp.MustCompile(`^(?i: | and | i | y |, )?$`)
)

// longest is the longest time worth a timer, in seconds.
const longest = 4 * 3600

// Times are the times in a step, in seconds, to set timers by: the
// shorter end of a range, when to look first. Those over a few hours are
// left out.
func Times(text string) []int {
	type found struct{ at, end, seconds int }
	var all []found
	for _, m := range timeRE.FindAllStringSubmatchIndex(text, -1) {
		group := make([]string, 1+groups)
		for i := range group {
			if m[2*i] >= 0 {
				group[i] = text[m[2*i]:m[2*i+1]]
			}
		}
		one := 1.
		switch {
		case m[2*(1+2*groups)] >= 0:
			one = 3600
		case m[2*(2+2*groups)] >= 0:
			one = 60
		}
		f := found{m[0], m[1], int(value(group, "")*one + .5)}
		// "1 h 20 min" is one time.
		if n := len(all); n > 0 && all[n-1].seconds%3600 == 0 && f.seconds < 3600 && joinRE.MatchString(text[all[n-1].end:f.at]) {
			all[n-1].seconds += f.seconds
			all[n-1].end = f.end
			continue
		}
		all = append(all, f)
	}
	for _, m := range saidRE.FindAllStringSubmatchIndex(text, -1) {
		f := found{m[0], m[1], 60}
		if m[2] >= 0 {
			f.seconds = 1800
		} else if m[4] >= 0 {
			f.seconds = 3600
		}
		if m[6] >= 0 {
			f.seconds += f.seconds / 2
		}
		all = append(all, f)
	}
	slices.SortStableFunc(all, func(a, b found) int { return a.at - b.at })
	var out []int
	for _, f := range all {
		if f.seconds > 0 && f.seconds <= longest && !slices.Contains(out, f.seconds) {
			out = append(out, f.seconds)
		}
	}
	return out
}
