package notes

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// Export writes each note as it is now, to read without the app.
func Export(ctx context.Context, h *house.House, file func(name, text string) error) error {
	s := &Store{House: h}
	used, err := s.Find(ctx, "", false)
	if err != nil {
		return err
	}
	archived, err := s.Find(ctx, "", true)
	if err != nil {
		return err
	}
	for _, n := range slices.Concat(used, archived) {
		name := strings.Join(append([]string{fmt.Sprint(n.ID)}, words.Of(n.Title)...), "-")
		if n.Archived {
			name = "archived/" + name
		}
		if err := file("notes/"+name+".md", strings.TrimSpace("# "+n.Title+"\n\n"+n.Text)+"\n"); err != nil {
			return err
		}
	}
	return nil
}
