package i18ntest

import (
	"slices"
	"testing"

	"github.com/mechie/niuet/internal/i18n"
)

func TestProblems(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		c    i18n.Catalog
		want []string
	}{
		"fine": {i18n.Catalog{
			"en": {"a": "%s and %d", "n.one": "%d egg", "n.other": "%d eggs", "p": "100%"},
			"ca": {"a": "%[2]d i %[1]s", "n.one": "%d ou", "n.other": "%d ous", "p": "100 %"},
		}, nil},
		"untranslated": {i18n.Catalog{"en": {"a": "A"}}, []string{"ca: a is not translated"}},
		"extra":        {i18n.Catalog{"en": {}, "ca": {"a": "A"}}, []string{"ca: a isn't in the English catalog"}},
		"no plural":    {i18n.Catalog{"en": {"a.one": "A"}, "ca": {"a.one": "A"}}, []string{"a.one has no .other"}},
		"wrong verb":   {i18n.Catalog{"en": {"a": "%s"}, "ca": {"a": "%d"}}, []string{`ca: a: bad format: "%!d(string=text)"`}},
		"lost argument": {i18n.Catalog{"en": {"a": "%s %s"}, "ca": {"a": "%[1]s %[1]s"}},
			[]string{`ca: a doesn't print argument 2 with %s: "%[1]s %[1]s"`}},
		"no singular": {i18n.Catalog{"en": {"a.other": "A"}, "ca": {"a.other": "A"}}, []string{"a.other has no .one"}},
		"other verbs": {i18n.Catalog{"en": {"a": "%.1f, %t, %06d, %x"}, "ca": {"a": "%[4]x %5[3]d %[2]t %6.2[1]f"}}, nil},
		"lost number": {i18n.Catalog{"en": {"a": "Count: %02d"}, "ca": {"a": "Total"}},
			[]string{`ca: a: bad format: "Total%!(EXTRA int=1)"`}},
		"lost boolean": {i18n.Catalog{"en": {"a": "%t %t"}, "ca": {"a": "%[1]t %[1]t"}},
			[]string{`ca: a doesn't print argument 2 with %t: "%[1]t %[1]t"`}},
		"other base":     {i18n.Catalog{"en": {"a": "%d"}, "ca": {"a": "%x"}}, []string{`ca: a doesn't print argument 1 with %d: "%x"`}},
		"unknown locale": {i18n.Catalog{"en": {}, "xx": {}}, []string{"xx isn't a supported locale"}},
	} {
		if got := Problems(tc.c); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
