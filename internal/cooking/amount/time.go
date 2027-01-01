package amount

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	timeRE = regexp.MustCompile(`(?i)` + number + `(?:(?: ?[-–—] ?| (?:to|or|a|o) )` + number + `)?[ -]?(?:h(\d{1,2})(?: ?m(?:in(?:s|ut[eo]?s?)?)?)?|(h|hrs?|hours?|hor(?:a|es|as))|(min(?:s|ut[eo]?s?)?)|s|secs?|seconds?|seg(?:ons?|undos?))\b`)
	// Times that have no number.
	saidRE = regexp.MustCompile(`(?i)\b(?:(three quarters of an hour|tres quarts d['’]hora|tres cuartos de hora)|(quarter of an hour|quart d['’]hora|cuarto de hora)|` +
		`(half an hour|mitja hora|media hora)|(an? hour|una hora)|(half a min[u]te|mig min[u]t|medio min[u]to)|(?:a|un) min[u]t[eo]?)\b`)
	betweenRE = regexp.MustCompile(`(?i)\b(?:between|entre) ` + number + ` (?:and|i|y) $`)
	halfRE    = regexp.MustCompile(`^(?i:( and a half| i mitja| i mig| y medi[ao])|( and a quarter| i quart| y cuarto)|(?: and three quarters| i tres quarts| y tres cuartos))\b`)
	// bareRE is a time whose last number leaves out what it's of, "1 h 30"
	// and "2 min 30", where nothing else follows that it could be a number
	// of.
	bareRE = regexp.MustCompile(`(?i)(\d ?(?:(hours?|hrs?|h|hor(?:a|es|as))|min(?:s|ut[eo]?s?)?)\.? [0-5]\d)($|[.,;:)](?:\D|$)| (?:to|or|a|o|at|in|on|and|i|y|en|with|until|then) | ?[-–—] ?\d+ ?(?:h|min))`)
	joinRE = regexp.MustCompile(`^(?i: | and (?:an? )?| (?:i|y) (?:un )?|, )?$`)
	// What's between the ends of a range that both have a unit.
	toRE = regexp.MustCompile(`(?i)^(?: ?[-–—] ?| (?:to|or|a|o) )$`)
	// Or, after "between".
	andRE       = regexp.MustCompile(`^(?i: and | i | y )$`)
	betweenAtRE = regexp.MustCompile(`(?i)\b(?:between|entre) $`)
)

// longest is the longest time worth a timer, in seconds.
const longest = 4 * 3600

// A Time is one in a step, to set a timer by.
type Time struct {
	Seconds int
	What    string // is done meanwhile, in the step's words: "Simmer"; "" if it doesn't say
}

// Times are the times in a step: the shorter end of a range, when to look
// first. Those over a few hours are left out.
func Times(text string) []Time {
	text = bareRE.ReplaceAllStringFunc(text, func(s string) string {
		m := bareRE.FindStringSubmatch(s)
		m[1] = strings.Replace(m[1], ".", "", 1) // "1 h. 30"
		if m[2] != "" {
			return m[1] + " min" + m[3]
		}
		return m[1] + " s" + m[3]
	})
	type found struct {
		at, end, seconds, unit int
		ranged                 bool // of two numbers: what follows is the longer one's
	}
	var all []found
	saids := saidRE.FindAllStringSubmatchIndex(text, -1)
	add := func(f found) {
		m := halfRE.FindStringSubmatchIndex(text[f.end:])
		if m != nil && slices.ContainsFunc(saids, func(s []int) bool { return s[0] > f.end && s[0] < f.end+m[1] }) {
			m = nil // "1 minute and half a minute": a time of its own
		}
		if m != nil && f.unit > 1 {
			switch {
			case m[2] >= 0:
				f.seconds += f.unit / 2
			case m[4] >= 0:
				f.seconds += f.unit / 4
			default:
				f.seconds += f.unit * 3 / 4
			}
			f.end += m[1]
		}
		all = append(all, f)
	}
	// said is what a match has as its group i.
	said := func(m []int, i int) string {
		if m[2*i] < 0 {
			return ""
		}
		return text[m[2*i]:m[2*i+1]]
	}
	// Go's \b knows only the letters without accents.
	inWord := func(m []int) bool {
		next, _ := utf8.DecodeRuneInString(text[m[1]:])
		return unicode.IsLetter(next)
	}
	for _, m := range timeRE.FindAllStringSubmatchIndex(text, -1) {
		if inWord(m) {
			continue
		}
		f := found{at: m[0], end: m[1], unit: 1}
		for i := range groups {
			f.ranged = f.ranged || said(m, 1+groups+i) != ""
		}
		minutes := said(m, 1+2*groups) // 1h30
		switch {
		case minutes != "" || said(m, 2+2*groups) != "":
			f.unit = 3600
		case said(m, 3+2*groups) != "":
			f.unit = 60
		}
		group := make([]string, 1+groups)
		for i := range group {
			group[i] = said(m, i)
		}
		much := value(group, "")
		// "Between 5 and" may come right before it.
		if b := betweenRE.FindStringSubmatch(text[max(0, m[0]-40):m[0]]); b != nil {
			f.at, f.ranged, much = m[0]-len(b[0]), true, value(b, "")
		}
		f.seconds = int(much*float64(f.unit) + .5)
		if n, err := strconv.Atoi(minutes); err == nil && !f.ranged {
			f.seconds, f.unit = f.seconds+n*60, 60 // seconds may still follow
		}
		add(f)
	}
	for _, m := range saids {
		if inWord(m) {
			continue
		}
		f := found{at: m[0], end: m[1], seconds: 60, unit: 60}
		for i, is := range [][2]int{{2700, 1}, {900, 1}, {1800, 3600}, {3600, 3600}, {30, 1}} {
			if m[2+2*i] >= 0 {
				f.seconds, f.unit = is[0], is[1]
			}
		}
		add(f)
	}
	slices.SortStableFunc(all, func(a, b found) int { return a.at - b.at })
	// "1 h 20 min" is one time.
	var whole []found
	for _, f := range all {
		if n := len(whole); n > 0 && f.seconds < whole[n-1].unit && f.unit < whole[n-1].unit && joinRE.MatchString(text[whole[n-1].end:f.at]) {
			f.at, f.ranged = whole[n-1].at, whole[n-1].ranged
			if f.seconds += whole[n-1].seconds; f.ranged {
				f.seconds = whole[n-1].seconds
			}
			whole[n-1] = f
			continue
		}
		whole = append(whole, f)
	}
	var out []Time
	from := 0 // the end of the time before
	for i, f := range whole {
		if i > 0 && f.seconds > whole[i-1].seconds {
			last := whole[i-1]
			before := betweenAtRE.FindString(text[max(0, last.at-10):last.at])
			if toRE.MatchString(text[last.end:f.at]) || before != "" && andRE.MatchString(text[last.end:f.at]) {
				from = f.end
				continue // "1 h 30 min - 2 h"
			}
		}
		if f.seconds > 0 && f.seconds <= longest && !slices.ContainsFunc(out, func(t Time) bool { return t.Seconds == f.seconds }) {
			to := len(text)
			if i+1 < len(whole) {
				to = whole[i+1].at
			}
			out = append(out, Time{f.seconds, what(text[from:f.at], text[f.end:to])})
		}
		from = f.end
	}
	return out
}

// What ends a sentence, and what may come around a time in one.
var (
	sentenceRE = regexp.MustCompile(`[.!?…]["”»)]?\s+|[\n;:]`)
	// abbreviationRE is a word whose full stop ends none.
	abbreviationRE = regexp.MustCompile(`(?i)\b(?:approx|aprox|ca)$`) // typos:ignore-line
	leadsToRE      = regexp.MustCompile(`(?i)(?:(?:^|[\s,(–—~≈-]+)(?:for|about|around|another|roughly|approximately|approx\.?|at least|at most|up to|some|after|within|during|over|a further|the|a|an|` +
		`durant|uns|unes|un|una|aproximadament|almenys|com a mínim|com a màxim|fins a|d[’']aquí a|després de|al cap de|ca\.?|` +
		`durante|unos|unas|aproximadamente|aprox\.?|al menos|como mínimo|como máximo|hasta|después de|otros|otras|de))+$`) // typos:ignore-line
	afterRE = regexp.MustCompile(`(?i)^(?:(?:approx|aprox|more|longer|or so|or until|per side|més|más|and|then|or|i|o|y|e|u|després|llavors|luego|después|entonces)\b|[\s,.)–—-])+`) // typos:ignore-line
)

// what is done for a time: the words before it in its sentence, of those
// since the time before. With none, the words after it, up to the next.
func what(before, after string) string {
	if all := sentenceEnds(before); len(all) > 0 {
		before = before[all[len(all)-1][1]:]
	}
	const around = " ,(–—-~≈"
	before = leadsToRE.ReplaceAllString(strings.TrimRight(before, around), "")
	if w := plainly(strings.TrimRight(before, around)); w != "" {
		return w
	}
	if all := sentenceEnds(after); len(all) > 0 {
		after = after[:all[0][0]]
	}
	return plainly(after)
}

// sentenceEnds are where a text's sentences end, and the next begin.
func sentenceEnds(text string) [][]int {
	return slices.DeleteFunc(sentenceRE.FindAllStringIndex(text, -1), func(m []int) bool {
		return text[m[0]] == '.' && abbreviationRE.MatchString(text[max(0, m[0]-len(" approx")):m[0]])
	})
}

// plainly is a part of a sentence as one of its own; "" if there are no
// words in it.
func plainly(part string) string {
	part = afterRE.ReplaceAllString(part, "")
	part = strings.Join(strings.Fields(strings.TrimRight(part, " ,.(–—-")), " ")
	first, n := utf8.DecodeRuneInString(part)
	if strings.IndexFunc(part, unicode.IsLetter) < 0 {
		return ""
	}
	return string(unicode.ToUpper(first)) + part[n:]
}
