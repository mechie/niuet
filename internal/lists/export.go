package lists

import (
	"context"
	"strings"

	"github.com/mechie/niuet/internal/house"
)

// Export writes every list in one file, to read without the app.
func Export(ctx context.Context, h *house.House, file func(name, text string) error) error {
	s := &Store{House: h}
	every, err := lists(ctx, h.DB, `ORDER BY l.archived, l.id`)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Lists\n")
	for _, l := range every {
		b.WriteString("\n## " + l.Name)
		if l.Archived {
			b.WriteString(" (archived)")
		}
		b.WriteString("\n\n")
		_, all, err := s.List(ctx, l.ID)
		if err != nil {
			return err
		}
		for _, i := range all {
			box := "- [ ] "
			if i.Ticked {
				box = "- [x] "
			}
			b.WriteString(box + i.Text + "\n")
		}
	}
	return file("lists.md", b.String())
}
