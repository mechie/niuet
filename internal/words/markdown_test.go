package words

import "testing"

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
		"No #1 -- a = b\n-5 °C":             "No #1 -- a = b\n-5 °C",
		"See https://a.example/_x_*[1], *h": `See https://a.example/_x_*[1], \*h`,
		"http://a.example/?b=&lt;c&#38;":    "http://a.example/?b=&amp;lt;c&amp;#38;",
		"http://a.example<b> xhttp://_":     `http://a.example\<b> xhttp://\_`,
		"hot é_à":                           "hot é_à",
	} {
		if got := Markdown(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
