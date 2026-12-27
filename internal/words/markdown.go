package words

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Markdown is plain text written so that Markdown shows the same, with no
// more marks in it than that takes: it's read as it is too. A line that
// starts as an item of a list stays one.
func Markdown(s string) string {
	var b strings.Builder
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }
	before := '\n'
	for s != "" {
		r, n := utf8.DecodeRuneInString(s)
		after, _ := utf8.DecodeRuneInString(s[n:])
		if s[n:] == "" {
			after = '\n'
		}
		if r == 'h' && !word(before) {
			if link := address.FindString(s); link != "" {
				// It's shown as it is, but for what stands for another
				// character. A backslash would be part of the address.
				b.WriteString(entity.ReplaceAllString(link, "&amp;$1"))
				before, _ = utf8.DecodeLastRuneInString(link)
				s = s[len(link):]
				continue
			}
		}
		mark := false
		switch r {
		case '\\', '`', '[', ']', '*':
			mark = true
		case '_':
			mark = !word(before) || !word(after)
		case '~':
			mark = !unicode.IsSpace(before) // where it could close what another opened
		case '<':
			mark = unicode.IsLetter(after) || strings.ContainsRune("/!?", after)
		case '&':
			mark = startsEntity.MatchString(s)
		case '#': // a heading, or the #s one can end in, which aren't shown
			mark = before == '\n' || unicode.IsSpace(before) && strings.TrimLeft(strings.TrimLeft(s, "#"), " \t") == ""
		case '>', '=':
			mark = before == '\n'
		case '-':
			mark = before == '\n' && after == '-' // a line across, or a heading
		}
		if mark {
			b.WriteByte('\\')
		}
		b.WriteString(s[:n])
		before, s = r, s[n:]
	}
	return b.String()
}

var (
	address      = regexp.MustCompile(`^https?://[^\s<]+`)
	startsEntity = regexp.MustCompile(`^` + entity.String())
	entity       = regexp.MustCompile(`&((?:#[0-9]+|#[xX][0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);)`)
)
