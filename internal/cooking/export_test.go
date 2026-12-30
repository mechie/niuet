package cooking

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/photos"
)

func TestExportMarkdownLists(t *testing.T) {
	t.Parallel()
	c := Content{Ingredients: ingredients("200 g lentils", "salt", "pepper"), Steps: slices.Repeat([]string{"Stir.\n\nWait."}, 10)}
	c.Ingredients[0].Section = "Stew"
	c.Ingredients[1].Section = "Stew"
	// Late in the evening it's the next day somewhere.
	late, east := time.Date(2026, 3, 1, 23, 30, 0, 0, time.UTC), time.FixedZone("", 3600)
	got := recipeMarkdown(Recipe{Notes: []Note{{Text: "Good", At: late}}}, []Version{{Content: c, At: late}}, east)
	for _, want := range []string{"- salt\n\nOther:\n\n- pepper\n", "Written 2026-03-02", "- 2026-03-02: Good", "\n9. Stir.\n\n   Wait.\n10. Stir.\n\n    Wait.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%q", want, got)
		}
	}
}

// What people typed reads as they typed it.
func TestExportPlainText(t *testing.T) {
	t.Parallel()
	const typed, written = "a <b> *c*", `a \<b> \*c\*`
	c := Content{Yield: Yield{Low: 1, Unit: typed}, Ingredients: ingredients("1 pinch "+typed, "salt"), Steps: []string{typed}, Tips: typed}
	c.Ingredients[0].Section = typed
	r := Recipe{Details: Details{Title: typed, Source: typed, Tags: []Tag{{Name: typed}}},
		Cooks: []Cook{{Version: 1, Notes: typed}}, Notes: []Note{{Text: typed, Who: typed}}, Photos: []Photo{{Caption: typed}}}
	got := recipeMarkdown(r, []Version{{Content: c, Author: typed, Reason: typed}}, time.UTC)
	k := kitchenMarkdown(Kitchen{Tastes: []Taste{{User: 1, Who: typed, Subject: typed, Strength: "never"}}, Stock: []StockItem{{Tier: "always", Name: typed, Category: typed}},
		Equipment: []Equipment{{Name: typed}}, Notes: []HouseNote{{Topic: typed, Text: typed}}})
	for text, want := range map[string]int{got: 14, k: 7} {
		if n := strings.Count(text, written); n != want || strings.Contains(text, typed) {
			t.Errorf("%d of %d in\n%s", n, want, text)
		}
	}
}

func TestExport(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	c := Content{
		Yield: Yield{Low: 4}, Active: 10, Total: 30,
		Ingredients: ingredients("200 g lentils", "1 onion", "salt"),
		Steps:       []string{"Fry the onion.\nSlowly.", "Add the rest."},
	}
	c.Ingredients[2].Section = "At the end"
	id := add(t, s, Details{Title: "Lentil stew", Source: "Grandma's notebook"}, c)
	if _, err := s.Edit(t.Context(), sam, id, 1, "Too dry", func(_ *Details, c *Content) {
		c.Ingredients, c.Steps, c.Yield, c.Active, c.Total, c.Tips = nil, nil, Yield{}, 0, 0, "Add water."
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(t.Context(), alex, id, 1); err != nil {
		t.Fatal(err)
	}
	cook, _, err := s.LogCook(t.Context(), alex, id, CookLog{Version: 1, On: "2026-02", By: []int64{1}, Notes: "Good.\nMore next time."})
	if err != nil {
		t.Fatal(err)
	}
	one, two := photos.File{Name: "one.jpg", W: 4, H: 3}, photos.File{Name: "two.jpg", W: 4, H: 3}
	if _, err := s.AddPhotos(t.Context(), alex, id, 0, []photos.File{one}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Caption(t.Context(), alex, 1, "", `The [big] pot, https://a.example/\`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddPhotos(t.Context(), alex, id, cook, []photos.File{two}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddNote(t.Context(), sam, id, "Try it\nwith rice"); err != nil {
		t.Fatal(err)
	}
	add(t, s, Details{Title: "Old pie", Status: Archived}, Content{})

	update(t, s,
		SetTaste{Subject: "Liver", Strength: "never", Note: new("ever")},
		SetTaste{User: 2, Subject: "Lime", Strength: "loves"},
		SetTaste{Guest: "Kim [2]", Subject: "Nuts*", Strength: "never"},
		SetGuest{Name: "Jo"},
		SetStock{Name: "Rice", Tier: "always", Category: new("Basics")},
		SetStock{Name: "Miso", Tier: "sometimes", Out: new(true)},
		SetEquipment{Name: "Cooker", Have: new(true)},
		SetEquipment{Name: "Microwave", Have: new(false)},
		SetHouseNote{Topic: "Batches", Text: "Cook for four."},
	)
	got, order := map[string]string{}, ""
	if err := Export(t.Context(), s.House, func(name, text string) error {
		got[name] = text
		order += " " + name
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if order != " kitchen.md recipes/1-lentil-stew.md recipes/2-old-pie.md" {
		t.Error(order)
	}
	for name, want := range map[string]string{
		"recipes/1-lentil-stew.md": `# R1 Lentil stew

- Status: to retry
- Source: Grandma's notebook

![The \[big\] pot, https://a.example/\\](../photos/one.jpg)

## Version 3

Written 2026-03-01, Alex. It goes back to version 1.

- Makes: 4 servings
- Time: 10 min active, 30 min in all

### Ingredients

- 200 g lentils
- 1 onion

At the end:

- salt

### Steps

1. Fry the onion.
   Slowly.
2. Add the rest.

## Version 2

Written 2026-03-01, Sam: Too dry.

### Tips

Add water.

## Version 1

Written 2026-03-01, Alex.

- Makes: 4 servings
- Time: 10 min active, 30 min in all

### Ingredients

- 200 g lentils
- 1 onion

At the end:

- salt

### Steps

1. Fry the onion.
   Slowly.
2. Add the rest.

## Cooks

- 2026-02, version 1, by Alex. Good.
  More next time.

  ![Photo](../photos/two.jpg)

## Notes

- 2026-03-01, Sam: Try it
  with rice
`,
		"recipes/2-old-pie.md": `# R2 Old pie

- Status: archived

## Version 1

Written 2026-03-01, Alex.
`,
		"kitchen.md": `# Kitchen

## Never

- Everyone: Liver (ever)

## Loves

- Sam: Lime

## Guests

- Jo: nothing written down
- Kim \[2\]: never Nuts\*

## Always there

- Basics: Rice

## Sometimes there

- Miso [out]

## Equipment

- There is: Cooker
- There isn't: Microwave

## How this house does things

- Batches: Cook for four.
`,
	} {
		if got[name] != want {
			t.Errorf("%s:\n%s", name, got[name])
		}
	}
}
