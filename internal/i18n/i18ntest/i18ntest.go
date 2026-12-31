// Package i18ntest checks message catalogs in the tests of the packages
// that bring them.
package i18ntest

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/i18n"
)

// Check fails t unless every locale of c has exactly the English IDs,
// plurals come in pairs, and every translation uses each of the English
// message's arguments, with the same verb.
func Check(t *testing.T, c i18n.Catalog) {
	t.Helper()
	for _, p := range Problems(c) {
		t.Error(p)
	}
}

// Problems is what Check reports.
func Problems(c i18n.Catalog) []string {
	var out []string
	problem := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	en := c[i18n.Default]
	for id := range en {
		for _, pair := range [][2]string{{".one", ".other"}, {".other", ".one"}} {
			if base, ok := strings.CutSuffix(id, pair[0]); ok {
				if _, ok := en[base+pair[1]]; !ok {
					problem("%s has no %s", id, pair[1])
				}
			}
		}
	}
	for lang := range c {
		if !i18n.Supported(lang) {
			problem("%s isn't a supported locale", lang)
		}
	}
	for _, lang := range i18n.Locales()[1:] {
		for id := range en {
			if _, ok := c[lang][id]; !ok {
				problem("%s: %s is not translated", lang, id)
			}
		}
		for id, msg := range c[lang] {
			ref, ok := en[id]
			if !ok {
				problem("%s: %s isn't in the English catalog", lang, id)
				continue
			}
			needs, args := verbs(ref)
			if len(args) == 0 {
				continue // printed as is, not as a format
			}
			if got := fmt.Sprintf(msg, args...); strings.Contains(got, "%!") {
				problem("%s: %s: bad format: %q", lang, id, got)
				continue
			}
			uses, _ := verbs(msg)
			for _, n := range needs {
				if !slices.Contains(uses, n) {
					problem("%s: %s doesn't print argument %d with %%%s: %q", lang, id, n.arg, n.verb, msg)
				}
			}
		}
	}
	return out
}

// verb is a flag, a width and a precision, which each language can have
// its own of, an argument's number, and what it's printed as.
var verb = regexp.MustCompile(`%[-+# 0]*\d*(?:\.\d*)?(?:\[(\d+)\])?([a-zA-Z%])`)

// A use is an argument printed with a verb.
type use struct {
	arg  int // from 1
	verb string
}

// verbs is what a format prints, and arguments to try it with.
func verbs(format string) (uses []use, args []any) {
	next := 1
	for _, m := range verb.FindAllStringSubmatch(format, -1) {
		if m[2] == "%" {
			continue
		}
		if m[1] != "" {
			next, _ = strconv.Atoi(m[1])
		}
		uses = append(uses, use{next, m[2]})
		for len(args) < next {
			args = append(args, nil)
		}
		switch m[2] {
		case "d", "b", "o", "O", "x", "X", "c", "U":
			args[next-1] = 1
		case "e", "E", "f", "F", "g", "G":
			args[next-1] = 1.5
		case "t":
			args[next-1] = true
		default:
			args[next-1] = "text"
		}
		next++
	}
	return uses, args
}
