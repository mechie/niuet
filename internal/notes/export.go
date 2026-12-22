package notes

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mechie/niuet/internal/export"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// Export writes each note as it is now, to read without the app.
func Export(ctx context.Context, h *house.House, file func(name, text string) error) error {
	every, err := house.Read(ctx, h, func(tx *sql.Tx) ([]Note, error) { return load(ctx, tx, `WHERE `+newest+`ORDER BY n.id`) })
	if err != nil {
		return err
	}
	for _, n := range every {
		root := ".."
		name := export.FileName(n.ID, n.Title)
		if n.Archived {
			root, name = "../..", "archived/"+name
		}
		parts := []string{"# " + words.Markdown(n.Title)}
		if n.Text != "" {
			parts = append(parts, n.Text)
		}
		for _, p := range n.Photos {
			parts = append(parts, p.Markdown(root, p.Caption))
		}
		if err := file("notes/"+name+".md", strings.Join(parts, "\n\n")+"\n"); err != nil {
			return err
		}
	}
	return nil
}
