package i18n_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/i18n/i18ntest"
)

var words = i18n.Catalog{
	"en": {"seen": "Seen %s", "eggs.one": "%d egg", "eggs.other": "%d eggs", "only": "Only here", "same": "Same as the %s", "full": "100% wool",
		"both": "From the %d, to the %d and of the %d", "order": "%[1]s, the %[2]s"},
	"ca": {"seen": "Vist %s", "eggs.one": "%d ou", "eggs.other": "%d ous", "same": "Igual que el %s", "full": "100% llana", // typos:ignore-line
		"both": "Del %d, al %d i del %d", "order": "El %[2]s, %[1]s", "short": "%[2]s: el %[1]s"},
}

func bundle(t *testing.T) *i18n.Bundle {
	t.Helper()
	b, err := i18n.Merge(words)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMessages(t *testing.T) {
	t.Parallel()
	i18ntest.Check(t, i18n.Messages)
}

func TestPrinter(t *testing.T) {
	t.Parallel()
	b := bundle(t)
	en, ca := b.For("en"), b.For("ca")
	for _, c := range []struct{ got, want string }{
		{en.T("seen", "3 May"), "Seen 3 May"},
		{en.T("nope"), "[nope]"},
		{en.T("full", "x"), "100%!w(string=x)ool"},
		{en.T("full"), "100% wool"},
		{en.N("eggs", 1), "1 egg"},
		{ca.N("eggs", 0), "0 ous"},
		{ca.T("only"), "Only here"},
		{b.For("fr").T("seen", "3 May"), "Seen 3 May"},
		{en.Date("2026"), "2026"},
		{en.Date("2026-03"), "Mar 2026"},
		{en.Date("2026-03-01"), "1 Mar 2026"},
		{en.Date(""), ""},
		{ca.Date("2026-04-02"), "2 d'abr. 2026"},
		{en.Number(62.5), "62.5"},
		{ca.Number(62.5), "62,5"},
		{ca.Number(2), "2"},
		// Catalan elides el, al and del before 1 and 11, whatever an
		// argument puts there.
		{ca.T("same", ca.Date("2026-03-01")), "Igual que l'1 de març 2026"},
		{ca.T("same", ca.Date("2026-03-11")), "Igual que l'11 de març 2026"},
		{ca.T("same", ca.Date("2026-03-21")), "Igual que el 21 de març 2026"},
		{ca.T("same", "1.000"), "Igual que el 1.000"},
		{ca.T("same", "1r"), "Igual que el 1r"},
		{ca.T("both", 1, 11, 2), "De l'1, a l'11 i del 2"},
		{ca.T("order", "la sopa", "1"), "L'1, la sopa"},
		{ca.T("order", "la sopa", "2"), "El 2, la sopa"},
		{ca.T("both", 1, 2), "De l'1, al 2 i del %!d(MISSING)"},
		{ca.T("short", "11", "la sopa"), "la sopa: l'11"},
		{en.T("same", "1"), "Same as the 1"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	if !ca.Has("only") || ca.Has("nope") {
		t.Error("Has")
	}
}

func TestMergeRefusesTwice(t *testing.T) {
	t.Parallel()
	if _, err := i18n.Merge(words, i18n.Catalog{"ca": {"seen": "x"}}); err == nil || err.Error() != "i18n: ca: message seen is in two catalogs" {
		t.Errorf("got %v", err)
	}
	if _, err := i18n.Merge(i18n.Catalog{"en": {"month.1": "x"}}); err == nil {
		t.Error("a catalog replaced a date's message")
	}
}

func TestInt(t *testing.T) {
	t.Parallel()
	b := bundle(t)
	for _, c := range []struct {
		lang string
		n    int
		want string
	}{
		{"en", 0, "0"}, {"en", 999, "999"}, {"en", 1000, "1,000"}, {"en", 1234567, "1,234,567"}, {"en", -12345, "-12,345"},
		{"ca", 999, "999"}, {"ca", 1234, "1234"}, {"ca", 12345, "12.345"}, {"ca", 1234567, "1.234.567"}, {"ca", -1234, "-1234"},
	} {
		if got := b.For(c.lang).Int(c.n); got != c.want {
			t.Errorf("%s Int(%d) = %q, want %q", c.lang, c.n, got, c.want)
		}
	}
	want := map[int]string{32: "-2,147,483,648", 64: "-9,223,372,036,854,775,808"}[strconv.IntSize]
	if got := b.For("en").Int(math.MinInt); got != want {
		t.Errorf("Int(MinInt) = %q, want %q", got, want)
	}
}

func TestParseNumber(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]float64{"62.5": 62.5, "62,5": 62.5, " 3 ": 3} {
		if got, err := i18n.ParseNumber(in); err != nil || got != want {
			t.Errorf("ParseNumber(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := i18n.ParseNumber("lots"); err == nil {
		t.Error("ParseNumber accepted text")
	}
}

func TestMatch(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":                                 "",
		"ca":                               "ca",
		"ca-ES,ca;q=0.9,en;q=0.8":          "ca",
		"es-ES,es;q=0.9,en;q=0.8,ca;q=0.7": "en",
		"en-US;q=0.5, ca;q=0.6":            "ca",
		"fr":                               "",
		"ca, en":                           "ca",
	} {
		if got := i18n.Match(in); got != want {
			t.Errorf("Match(%q) = %q, want %q", in, got, want)
		}
	}
}
