package lists

import "testing"

func TestExport(t *testing.T) {
	s := newStore(t)
	market := s.with(t, "Market", "Eggs", "Milk")
	did(t)(s.Tick(t.Context(), sam, market, s.find(t, market, "Eggs"), true))
	party := s.with(t, "Party <us>", "Balloons *big*")
	did(t)(s.Archive(t.Context(), alex, party))
	const want = `# Lists

## Market

- [ ] Milk
- [x] Eggs

## Party \<us> (archived)

- [ ] Balloons \*big\*
`
	written := 0
	if err := Export(t.Context(), s.House, func(name, text string) error {
		written++
		if name != "lists.md" || text != want {
			t.Errorf("%s:\n%s", name, text)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if written != 1 {
		t.Errorf("wrote %d files", written)
	}
}
