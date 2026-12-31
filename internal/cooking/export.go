package cooking

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mechie/niuet/internal/export"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// md is a text as people typed it, for a Markdown file.
func md(s string) string { return words.Markdown(s) }

// Export writes the kitchen, and each recipe with all its versions, to
// read without the app.
func Export(ctx context.Context, h *house.House, file func(name, text string) error) error {
	s := &Store{House: h}
	k, err := s.Kitchen(ctx)
	if err != nil {
		return err
	}
	if err := file("kitchen.md", kitchenMarkdown(k)); err != nil {
		return err
	}
	all, err := s.Find(ctx, Query{Status: Statuses()})
	if err != nil {
		return err
	}
	slices.SortFunc(all, func(a, b Summary) int { return int(a.ID - b.ID) })
	zone := s.House.Today().Location()
	for _, sum := range all {
		r, err := s.Recipe(ctx, sum.ID, 0)
		if err != nil {
			return err
		}
		versions, err := s.Versions(ctx, sum.ID)
		if err != nil {
			return err
		}
		if err := file("recipes/"+export.FileName(r.ID, r.Title)+".md", recipeMarkdown(r, versions, zone)); err != nil {
			return err
		}
	}
	return nil
}

func kitchenMarkdown(k Kitchen) string {
	var b strings.Builder
	b.WriteString("# Kitchen\n")
	part := func(title string, by *groups) {
		if len(by.order) > 0 {
			b.WriteString("\n## " + title + "\n\n")
			by.write(&b)
		}
	}
	for _, s := range []struct{ strength, title string }{
		{"never", "Never"}, {"avoid", "Avoid"}, {"loves", "Loves"},
	} {
		by := newGroups()
		for _, t := range k.Tastes {
			if t.Strength == s.strength {
				by.add(md(who(t)), md(noted(t.Subject, t.Note)))
			}
		}
		part(s.title, by)
	}
	part("Guests", guestGroups(k.Guests, md))
	for _, tier := range Tiers {
		by := newGroups()
		for _, i := range k.Stock {
			if i.Tier != tier {
				continue
			}
			name := md(noted(i.Name, i.Note))
			if i.Out {
				name += " [out]"
			}
			by.add(md(i.Category), name)
		}
		part(strings.ToUpper(tier[:1])+tier[1:]+" there", by)
	}
	by := newGroups()
	for _, e := range k.Equipment {
		have := "There is"
		if !e.Have {
			have = "There isn't"
		}
		by.add(have, md(noted(e.Name, e.Note)))
	}
	part("Equipment", by)
	by = newGroups()
	for _, i := range k.Icons {
		by.add("", md(noted(i.Name, strings.Join(i.Words, ", "))))
	}
	part("Icons of ours for recipes", by)
	by = newGroups()
	for _, n := range k.Notes {
		by.add(md(n.Topic), indent(md(n.Text), 2))
	}
	part("How this house does things", by)
	return b.String()
}

// recipeMarkdown is a recipe with its versions, and days as they are in
// zone.
func recipeMarkdown(r Recipe, versions []Version, zone *time.Location) string {
	day := func(at time.Time) string { return at.In(zone).Format("2006-01-02") }
	var b strings.Builder
	fmt.Fprintf(&b, "# R%d %s\n\n- Status: %s\n", r.ID, md(r.Title), statusText(r.Status))
	if r.Source != "" {
		fmt.Fprintf(&b, "- Source: %s\n", md(r.Source))
	}
	if len(r.Tags) > 0 {
		fmt.Fprintf(&b, "- Tags: %s\n", md(tagNames(r.Tags)))
	}
	if s := r.Contents.text(); s != "" {
		fmt.Fprintf(&b, "- In it: %s\n", md(s))
	}
	shots(&b, "", r.Photos)
	for _, v := range versions {
		fmt.Fprintf(&b, "\n## Version %d\n\nWritten %s%s", v.Number, day(v.At), md(comma(v.Author)))
		if v.Reason != "" {
			fmt.Fprintf(&b, ": %s", md(v.Reason))
		}
		if v.Restores > 0 {
			fmt.Fprintf(&b, ". It goes back to version %d", v.Restores)
		}
		b.WriteString(".\n")
		facts := "\n"
		if y := yieldText(v.Yield); y != "" {
			facts += "- Makes: " + md(y) + "\n"
		}
		if t := timeText(v.Content); t != "" {
			facts += "- Time: " + t + "\n"
		}
		if facts != "\n" {
			b.WriteString(facts)
		}
		section := "\x00"
		for i, g := range v.Ingredients {
			if i == 0 {
				b.WriteString("\n### Ingredients\n")
			}
			if g.Section != section {
				if section = g.Section; section != "" {
					fmt.Fprintf(&b, "\n%s:\n", md(section))
				} else if i > 0 { // or it reads as one of the group before
					b.WriteString("\nOther:\n")
				}
				b.WriteString("\n")
			}
			b.WriteString("- " + md(ingredientText(g)) + "\n")
		}
		for i, s := range v.Steps {
			if i == 0 {
				b.WriteString("\n### Steps\n\n")
			}
			mark := fmt.Sprintf("%d. ", i+1)
			b.WriteString(mark + indent(md(s), len(mark)) + "\n")
		}
		if v.Tips != "" {
			b.WriteString("\n### Tips\n\n" + md(v.Tips) + "\n")
		}
	}
	for i, c := range r.Cooks {
		if i == 0 {
			b.WriteString("\n## Cooks\n\n")
		}
		b.WriteString("- " + indent(md(cookText(c)), 2) + "\n")
		shots(&b, "  ", c.Photos)
	}
	for i, n := range r.Notes {
		if i == 0 {
			b.WriteString("\n## Notes\n\n")
		}
		fmt.Fprintf(&b, "- %s%s: %s\n", day(n.At), md(comma(n.Who)), indent(md(n.Text), 2))
	}
	return b.String()
}

// indent keeps every line of a text in its item of a list, whose mark is
// so wide.
func indent(s string, by int) string {
	margin := strings.Repeat(" ", by)
	return strings.ReplaceAll(strings.ReplaceAll(s, "\n", "\n"+margin), "\n"+margin+"\n", "\n\n")
}

func shots(b *strings.Builder, margin string, ps []Photo) {
	for _, p := range ps {
		fmt.Fprintf(b, "\n%s%s\n", margin, p.Markdown("..", p.Caption))
	}
}
