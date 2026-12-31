package lists

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// Export writes every list in one file, to read without the app.
func Export(ctx context.Context, h *house.House, file func(name, text string) error) error {
	s := &Store{House: h}
	every, err := house.Read(ctx, h, func(tx *sql.Tx) ([]List, error) { return lists(ctx, tx, `ORDER BY l.archived, l.id`) })
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Lists\n")
	for _, l := range every {
		b.WriteString("\n## " + words.Markdown(l.Name))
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
			b.WriteString(box + words.Markdown(i.plain()) + "\n")
		}
	}
	return file("lists.md", b.String())
}
