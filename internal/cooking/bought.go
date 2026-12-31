package cooking

import (
	"context"
	"database/sql"
	"errors"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// outChanges are the changes to whether a thing in the stock is out.
const outChanges = `FROM change_log c JOIN actions x ON x.id = c.action_id
	WHERE c.table_name = 'cooking_stock' AND c.before ->> 'out' IS NOT c.after ->> 'out' `

// Got says that thing, which the kitchen had as out, was bought: it's
// there again. It's web.Stock's.
func Got(ctx context.Context, a *house.Act, thing string) (string, error) {
	var id int64
	var name string
	err := a.QueryRowContext(ctx, `SELECT id, name FROM cooking_stock WHERE folded = ? AND out`, words.Key(thing)).Scan(&id, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !a.Made.IsZero() { // it waited on a phone, and may have run out since
		var since bool
		// What the log has forgotten may have been that.
		if err := a.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 `+outChanges+`AND c.row_id = ?1 AND coalesce(x.made_at, x.at) > ?2)
			OR EXISTS (SELECT 1 FROM actions x WHERE coalesce(x.made_at, x.at) > ?2 AND NOT EXISTS (SELECT 1 FROM change_log WHERE action_id = x.id))`,
			id, db.Time(a.Made)).Scan(&since); err != nil || since {
			return "", err
		}
	}
	_, err = a.ExecContext(ctx, `UPDATE cooking_stock SET out = 0 WHERE id = ?`, id)
	return name, err
}

// NotGot takes back what Got did after the change tick to the log, unless
// someone has said since whether there's any. Got's was the next one: an
// action may tick the same thing twice, and only the first changed it.
func NotGot(ctx context.Context, a *house.Act, thing string, tick int64) (string, error) {
	var name string
	err := a.QueryRowContext(ctx, `WITH got AS (SELECT c.id, c.row_id `+outChanges+`AND c.after ->> 'folded' = ?2
			AND c.id = (SELECT min(id) FROM change_log WHERE id > ?1) AND c.action_id = (SELECT action_id FROM change_log WHERE id = ?1))
		UPDATE cooking_stock SET out = 1 WHERE NOT out AND id = (SELECT row_id FROM got)
		AND (SELECT id FROM got) = (SELECT max(c.id) `+outChanges+`AND c.row_id = cooking_stock.id)
		RETURNING name`, tick, words.Key(thing)).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}
