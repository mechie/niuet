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
		if err := a.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 `+outChanges+`AND c.row_id = ? AND coalesce(x.made_at, x.at) > ?)`,
			id, db.Time(a.Made)).Scan(&since); err != nil || since {
			return "", err
		}
	}
	_, err = a.ExecContext(ctx, `UPDATE cooking_stock SET out = 0 WHERE id = ?`, id)
	return name, err
}

// NotGot takes back what the action got did to thing with Got, unless
// someone has said since whether there's any.
func NotGot(ctx context.Context, a *house.Act, thing string, got int64) (string, error) {
	var name string
	err := a.QueryRowContext(ctx, `UPDATE cooking_stock SET out = 1 WHERE NOT out AND id = (
			SELECT c.row_id `+outChanges+`AND c.action_id = ?1 AND c.after ->> 'folded' = ?2)
		AND ?1 = (SELECT c.action_id `+outChanges+`AND c.row_id = cooking_stock.id ORDER BY c.id DESC LIMIT 1)
		RETURNING name`, got, words.Key(thing)).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}
