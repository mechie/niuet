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
		if base, ok := strings.CutSuffix(id, ".one"); ok {
			if _, ok := en[base+".other"]; !ok {
				problem("%s has no .other", id)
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

var verb = regexp.MustCompile(`%(?:\[(\d+)\])?([a-z%])`)

// sampleArgs builds distinct arguments for the English format ref, and
// the text each should produce.
func sampleArgs(ref string) (args []any, wants []string) {
	next := 0
	for _, m := range verb.FindAllStringSubmatch(ref, -1) {
		if m[2] == "%" {
			continue
		}
		i := next
		if m[1] != "" {
			i, _ = strconv.Atoi(m[1])
			i--
		}
		next = i + 1
		for len(args) <= i {
			args = append(args, nil)
			wants = append(wants, "")
		}
		if m[2] == "d" {
			args[i] = 9001 + i
		} else {
			args[i] = fmt.Sprintf("<arg%d>", i+1)
		}
		wants[i] = fmt.Sprint(args[i])
	}
	return args, wants
}
