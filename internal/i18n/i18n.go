// Package i18n holds the interface's message engine and locale-aware
// formatting. Every text the interface shows goes through a Printer by
// message ID; templates hold no English. The shell and each section bring
// their own Catalog, and Merge joins them.
//
// Messages are fmt formats, so translations can reorder arguments with
// %[n]v. Plurals are two messages, ID.one and ID.other: English and
// Catalan both use "one" for exactly 1.
package i18n

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mechie/niuet/internal/fuzzy"
)

// Default is the locale used when nothing else matches. Every catalog
// translates every message (i18ntest.Check); the fallback to Default only
// matters while a message is being added.
const Default = "en"

// Locales lists the supported locales, default first.
func Locales() []string { return []string{"en", "ca"} }

func Supported(lang string) bool { return slices.Contains(Locales(), lang) }

// A Catalog is messages by locale and ID.
type Catalog map[string]map[string]string

// A Bundle is every message the app has.
type Bundle struct{ msgs Catalog }

// Merge joins catalogs, along with the dates and numbers every one of
// them needs. An ID in two of them is an error: one would hide the other.
func Merge(cs ...Catalog) (*Bundle, error) {
	b := &Bundle{msgs: Catalog{}}
	for _, lang := range Locales() {
		all := maps.Clone(Messages[lang])
		for _, c := range cs {
			for id, m := range c[lang] {
				if _, ok := all[id]; ok {
					return nil, fmt.Errorf("i18n: %s: message %s is in two catalogs", lang, id)
				}
				all[id] = m
			}
		}
		b.msgs[lang] = all
	}
	return b, nil
}

// A Printer renders messages, dates and numbers for one locale.
type Printer struct {
	Lang string
	msgs map[string]string
	en   map[string]string
}

// For returns the Printer for lang, or for Default if lang isn't
// supported.
func (b *Bundle) For(lang string) *Printer {
	if !Supported(lang) {
		lang = Default
	}
	return &Printer{Lang: lang, msgs: b.msgs[lang], en: b.msgs[Default]}
}

func (p *Printer) lookup(id string) (string, bool) {
	if m, ok := p.msgs[id]; ok {
		return m, true
	}
	m, ok := p.en[id]
	return m, ok
}

// T returns message id formatted with args; a message with no verbs
// (a plural form that spells its number out) is returned as it is. A
// missing ID renders as "[id]" so it is easy to spot (and a test fails
// on it).
func (p *Printer) T(id string, args ...any) string {
	m, ok := p.lookup(id)
	if !ok {
		return "[" + id + "]"
	}
	if len(args) == 0 || !strings.Contains(m, "%") {
		return m
	}
	if p.Lang == "ca" {
		m = elide(m, args)
	}
	return fmt.Sprintf(m, args...)
}

// verbs finds a message's verbs and escaped percent signs, as fmt reads
// them; submatch 1 is a verb's explicit argument index, as in %[2]d.
var verbs = regexp.MustCompile(`%(?:%|[-+# 0]*(?:\[(\d+)\])?(?:\*|\d+)?(?:\.(?:\*|\d+)?)?[a-zA-Z])`)

// article finds Catalan's el, al or del ending a message's text just
// before a verb.
var article = regexp.MustCompile(`(?:^|[^\p{L}'])([Ee]l|[Aa]l|[Dd]el) $`)

// oneOrEleven matches an argument that reads as 1 or 11 (u, onze), the
// numbers that take an elided article; not an ordinal (1r, 11a) or a
// thousand (1.000).
var oneOrEleven = regexp.MustCompile(`^(?:1|11)(?:[^\p{L}\d.]|$)`)

var elided = map[string]string{
	"el": "l'", "El": "L'", "al": "a l'", "Al": "A l'", "del": "de l'", "Del": "De l'",
}

// elide gives the message's own el, al and del their elided forms where
// the argument after them reads as 1 or 11: "el %s" with a date on the
// 1st becomes "l'1 de març", "al %s" "a l'11", "del %d %%" "de l'1 %".
// Only the message's text changes, never an argument, so a title such as
// "El 11" is printed as it is. A message whose verbs it can't follow (a
// width or precision from an argument) is left as it is.
func elide(m string, args []any) string {
	var b strings.Builder
	written, text, next := 0, 0, 0
	for _, loc := range verbs.FindAllStringSubmatchIndex(m, -1) {
		// Only the text since the last verb can hold the article, and a
		// verb glued to it ("%del") makes it part of a word.
		spec, before, glued := m[loc[0]:loc[1]], m[text:loc[0]], text > 0
		text = loc[1]
		if spec == "%%" {
			continue
		}
		if strings.Contains(spec, "*") {
			return m
		}
		n := next
		if loc[2] != -1 { // -1: no explicit index
			i, err := strconv.Atoi(m[loc[2]:loc[3]])
			if err != nil {
				return m
			}
			n = i - 1
			spec = m[loc[0]:loc[2]-1] + m[loc[3]+1:loc[1]]
		}
		next = n + 1
		a := article.FindStringSubmatchIndex(before)
		if a == nil || glued && a[2] == 0 || n < 0 || n >= len(args) || !oneOrEleven.MatchString(fmt.Sprintf(spec, args[n])) {
			continue
		}
		at := loc[0] - len(before)
		b.WriteString(m[written : at+a[2]])
		b.WriteString(elided[before[a[2]:a[3]]])
		written = loc[0]
	}
	if written == 0 {
		return m
	}
	b.WriteString(m[written:])
	return b.String()
}

// N returns the plural form of id for n, formatted with n and then args.
func (p *Printer) N(id string, n int, args ...any) string {
	form := ".other"
	if n == 1 {
		form = ".one"
	}
	return p.T(id+form, append([]any{n}, args...)...)
}

// Has reports whether id exists in this locale or the default.
func (p *Printer) Has(id string) bool { _, ok := p.lookup(id); return ok }

// Date renders a fuzzy date at its own precision.
func (p *Printer) Date(d fuzzy.Date) string {
	switch d.Precision() {
	case fuzzy.Year:
		return strconv.Itoa(d.Year())
	case fuzzy.Month:
		return p.T("date.format.month", p.MonthName(d.Month()), d.Year())
	case fuzzy.Day:
		return p.T("date.format.day", p.T(fmt.Sprintf("month.of.%d", d.Month())), d.Year(), d.Day())
	}
	return ""
}

// MonthName returns the short name of month m (1–12).
func (p *Printer) MonthName(m int) string { return p.T(fmt.Sprintf("month.%d", m)) }

// Number renders f with the locale's decimal separator and no trailing
// zeros.
func (p *Printer) Number(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	return strings.Replace(s, ".", p.T("number.decimal"), 1)
}

// Int renders n with the locale's thousands separator: 12,345 in
// English, 12.345 in Catalan, which leaves four digits ungrouped (1234).
func (p *Printer) Int(n int) string {
	s := strconv.Itoa(n)
	sign, s := s[:len(s)-len(strings.TrimPrefix(s, "-"))], strings.TrimPrefix(s, "-")
	if p.Lang != "ca" || len(s) > 4 {
		for i := len(s) - 3; i > 0; i -= 3 {
			s = s[:i] + p.T("number.group") + s[i:]
		}
	}
	return sign + s
}

// ParseNumber reads a number typed with either decimal separator.
func ParseNumber(s string) (float64, error) {
	return strconv.ParseFloat(strings.Replace(strings.TrimSpace(s), ",", ".", 1), 64)
}

// Match picks the best supported locale for an Accept-Language header,
// honouring q-values; "" if none matches.
func Match(acceptLanguage string) string {
	best, bestQ := "", 0.0
	for part := range strings.SplitSeq(acceptLanguage, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				q = f
			}
		}
		base, _, _ := strings.Cut(strings.ToLower(tag), "-")
		if Supported(base) && q > bestQ {
			best, bestQ = base, q
		}
	}
	return best
}
