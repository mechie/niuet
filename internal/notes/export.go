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
		name := export.FileName(n.ID, n.Title)
		if n.Archived {
			name = "archived/" + name
		}
		if err := file("notes/"+name+".md", strings.TrimSpace("# "+words.Markdown(n.Title)+"\n\n"+n.Text)+"\n"); err != nil {
			return err
		}
	}
	return nil
}
