// Package i18ntest checks message catalogs in the tests of the packages
// that bring them.
package i18ntest

import (
	"fmt"
	"regexp"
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
			args, wants := sampleArgs(ref)
			if len(args) == 0 {
				continue // printed as is, not as a format
			}
			got := fmt.Sprintf(msg, args...)
			if strings.Contains(got, "%!") {
				problem("%s: %s: bad format: %q", lang, id, got)
			}
			for _, w := range wants {
				if !strings.Contains(got, w) {
					problem("%s: %s doesn't use argument %s: %q", lang, id, w, got)
				}
			}
		}
	}
	return out
}

// verb is a flag, a width and a precision, an argument's number, and what
// it's printed as.
var verb = regexp.MustCompile(`%([-+# 0]*\d*(?:\.\d*)?)(?:\[(\d+)\])?([a-zA-Z%])`)

// sampleArgs builds distinct arguments for the English format ref, and
// the text each should produce.
func sampleArgs(ref string) (args []any, wants []string) {
	next := 0
	for _, m := range verb.FindAllStringSubmatch(ref, -1) {
		if m[3] == "%" {
			continue
		}
		i := next
		if m[2] != "" {
			i, _ = strconv.Atoi(m[2])
			i--
		}
		next = i + 1
		for len(args) <= i {
			args = append(args, nil)
			wants = append(wants, "")
		}
		switch m[3] {
		case "d", "b", "o", "O", "x", "X", "c", "U":
			args[i] = 9001 + i
		case "e", "E", "f", "F", "g", "G":
			args[i] = 9001.5 + float64(i)
		case "t":
			args[i] = true
		default:
			args[i] = fmt.Sprintf("<arg%d>", i+1)
		}
		// Without the padding, which each language can have its own of.
		wants[i] = strings.TrimSpace(fmt.Sprintf("%"+m[1]+m[3], args[i]))
	}
	return args, wants
}
