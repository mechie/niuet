package words

import (
	"strings"
	"testing"
	"time"
)

func TestMarkdown(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":                                  "",
		"200 g flour, 1/2 egg (big)":        "200 g flour, 1/2 egg (big)",
		"Bake ~30 min at < 200 °C & >":      "Bake ~30 min at < 200 °C & >",
		"salt <optional>, a</b>":            `salt \<optional>, a\</b>`,
		"<!-- no --> <?x a <3 <":            `\<!-- no --> \<?x a <3 <`,
		"salt &amp; &#38; &#x26; R&D;":      `salt \&amp; \&#38; \&#x26; R\&D;`,
		"&; & &#; a&b":                      "&; & &#; a&b",
		"*hot* `x` [a](b)":                  "\\*hot\\* \\`x\\` \\[a\\](b)",
		`a\b`:                               `a\\b`,
		"_very_ snake_case":                 `\_very\_ snake_case`,
		"~~no~~ ~a~":                        `~\~no\~\~ ~a\~`,
		"# one\n> two\n==\n---\n- a":        "\\# one\n\\> two\n\\==\n\\---\n- a",
		"a\n > b\n  # c\n\t--\n   = d":      "a\n \\> b\n  \\# c\n\t\\--\n   \\= d",
		"- > a\n 1. # b\n2) + --\n+a > b":   "- \\> a\n 1. \\# b\n2) + \\--\n+a > b",
		"No #1 -- a = b\n-5 °C":             "No #1 -- a = b\n-5 °C",
		"Budget #":                          `Budget \#`,
		"Budget ## ":                        `Budget \## `,
		"C# # is #1, C#":                    "C# # is #1, C#",
		"See https://a.example/_x_*[1], *h": `See https://a.example/_x_*\[1\], \*h`,
		"http://a.example/?b=&lt;c&#38;":    "http://a.example/?b=&amp;lt;c&amp;#38;",
		"http://a.example<b> xhttp://_":     `http://a.example\<b> xhttp://\_`,
		"hot é_à":                           "hot é_à",
	} {
		if got := Markdown(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestMarkdownLabel(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`http://a.example/_x_[1]\`: `http://a.example/\_x\_\[1\]\\`,
		"*From* http://a.example/": `\*From\* http://a.example/`,
	} {
		if got := MarkdownLabel(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// TestMarkdownLong writes texts that would take minutes if each mark
// looked at all that follows.
func TestMarkdownLong(t *testing.T) {
	t.Parallel()
	start := time.Now()
	for _, s := range []string{"& ", "h ", "&a", "http ", "# ", "&#1 ", "- ", " ", "1"} {
		s = strings.Repeat(s, 100_000)
		if got := Markdown(s); len(got) < len(s) {
			t.Errorf("%.4q… lost some", s)
		}
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Error("took", took)
	}
}
