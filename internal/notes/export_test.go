package notes

import (
	"maps"
	"testing"
)

func TestExport(t *testing.T) {
	s := newStore(t)
	s.add(t, Details{}, "Plants / ferns", "Every two days.")
	s.add(t, Details{}, "", "Only a text")
	old := s.add(t, Details{}, "Old <one>", "*It* is Markdown.")
	if _, err := s.Edit(t.Context(), sam, old, 1, func(d *Details, _ *Content) { d.Archived = true }); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	if err := Export(t.Context(), s.House, func(name, text string) error { got[name] = text; return nil }); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{
		"notes/1-plants-ferns.md":     "# Plants / ferns\n\nEvery two days.\n",
		"notes/2-only-a-text.md":      "# Only a text\n",
		"notes/archived/3-old-one.md": "# Old \\<one>\n\n*It* is Markdown.\n",
	}; !maps.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
