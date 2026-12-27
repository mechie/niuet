package words

import (
	"regexp"
	"strings"
	"unicode"
)

// Markdown is plain text written so that Markdown shows the same, with no
// more marks in it than that takes: it's read as it is too. A line that
// starts as an item of a list stays one.
func Markdown(s string) string {
	var b strings.Builder
	runes := []rune(s)
	at := func(i int) rune {
		if i < 0 || i >= len(runes) {
			return '\n'
		}
		return runes[i]
	}
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }
	for i := 0; i < len(runes); i++ {
		r, before, after := runes[i], at(i-1), at(i+1)
		if r == 'h' && !word(before) {
			if link := address.FindString(string(runes[i:])); link != "" {
				// It's shown as it is, but for what stands for another
				// character. A backslash would be part of the address.
				b.WriteString(entity.ReplaceAllString(link, "&amp;$1"))
				i += len([]rune(link)) - 1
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
			ref := entity.FindStringIndex(string(runes[i:]))
			mark = ref != nil && ref[0] == 0
		case '#', '>', '=':
			mark = before == '\n'
		case '-':
			mark = before == '\n' && after == '-' // a line across, or a heading
		}
		if mark {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

var (
	address = regexp.MustCompile(`^https?://[^\s<]+`)
	entity  = regexp.MustCompile(`&((?:#[0-9]+|#[xX][0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);)`)
)
