package cooking

import (
	"context"
	"database/sql"
	"errors"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// Got says that thing, which the kitchen had as out, was bought as an item
// of a list: it's there again. It's web.Stock's.
func Got(ctx context.Context, a *house.Act, thing string, item int64) (string, error) {
	// What it bought another time stays bought.
	if _, err := a.ExecContext(ctx, `UPDATE cooking_stock SET bought = NULL WHERE bought = ?`, item); err != nil {
		return "", err
	}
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
		if err := a.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM change_log c JOIN actions x ON x.id = c.action_id WHERE c.table_name = 'cooking_stock' AND c.row_id = ?1
				AND c.before ->> 'out' IS NOT c.after ->> 'out' AND coalesce(x.made_at, x.at) > ?2)
			OR EXISTS (SELECT 1 FROM actions x WHERE coalesce(x.made_at, x.at) > ?2 AND NOT EXISTS (SELECT 1 FROM change_log WHERE action_id = x.id))`,
			id, db.Time(a.Made)).Scan(&since); err != nil || since {
			return "", err
		}
	}
	_, err = a.ExecContext(ctx, `UPDATE cooking_stock SET out = 0, bought = ? WHERE id = ?`, item, id)
	return name, err
}

// NotGot takes back what Got did for an item, unless someone has said since
// whether there's any.
func NotGot(ctx context.Context, a *house.Act, item int64) (string, error) {
	var name string
	err := a.QueryRowContext(ctx, `UPDATE cooking_stock SET out = 1, bought = NULL WHERE bought = ? RETURNING name`, item).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}
