package export

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db/dbtest"
)

// Once it can't write, it doesn't read on.
func TestRowsStop(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r, w := io.Pipe()
	r.Close()
	p := printer{w: w}
	p.rows(ctx, dbtest.Migrated(t), `WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n) SELECT i FROM n`)
	if p.err != io.ErrClosedPipe || ctx.Err() != nil {
		t.Errorf("%v, %v", p.err, ctx.Err())
	}
}
