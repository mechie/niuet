package house

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ncruces/go-sqlite3"

	"github.com/mechie/niuet/internal/db"
)

// UndoKind is the kind of an action that undoes another; its subject is
// the other's.
const UndoKind = "undo"

// Undo reverses everything the action id wrote, as an action of its own,
// and returns that one's ID: undoing it brings the change back. It
// refuses, changing nothing, with ErrChanged when any of the rows has
// changed since or something now depends on one of them, and with
// ErrUndone when the action is already undone. An assistant can undo only
// what was done through its own connection: another's is ErrNotFound.
func (h *House) Undo(ctx context.Context, by By, id int64) (int64, error) {
	return h.Do(ctx, by, UndoKind, "", func(a *Act) error {
		old, err := scanAction(a.QueryRowContext(ctx, actionQuery+`WHERE a.id = ?`, id))
		if err != nil {
			return err
		}
		if by.Grant != 0 && old.By.Grant != by.Grant {
			return ErrNotFound
		}
		if old.UndoneBy != 0 {
			return ErrUndone
		}
		a.Subject(old.Subject)
		changes, err := changesOf(ctx, a.Tx, id)
		if err != nil {
			return err
		}
		// Rows that point at each other come and go in any order: their
		// foreign keys are checked at the end.
		if _, err := a.ExecContext(ctx, `PRAGMA defer_foreign_keys = 1`); err != nil {
			return err
		}
		for _, c := range slices.Backward(changes) {
			if err := c.reverse(ctx, a.Tx); err != nil {
				return err
			}
		}
		// Whatever breaks a rule now didn't when the action was done, so
		// something else has changed since: a title taken, a recipe with
		// cooks on it.
		if err := brokenKeys(ctx, a.Tx); err != nil {
			return err
		}
		if _, err := a.ExecContext(ctx, `UPDATE actions SET undoes = ? WHERE id = ?`, id, a.ID); err != nil {
			return err
		}
		if _, err := a.ExecContext(ctx, `UPDATE actions SET undone_by = ? WHERE id = ?`, a.ID, id); err != nil {
			return err
		}
		// Undoing an undo: what it had undone stands again.
		_, err = a.ExecContext(ctx, `UPDATE actions SET undone_by = NULL WHERE id = ?`, old.Undoes)
		return err
	})
}

func brokenKeys(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return ErrChanged
	}
	return rows.Err()
}

// A change is a change_log row.
type change struct {
	table         string
	row           int64
	before, after sql.NullString // JSON objects; null before an insert and after a delete
}

func changesOf(ctx context.Context, tx *sql.Tx, action int64) ([]change, error) {
	rows, err := tx.QueryContext(ctx, `SELECT table_name, row_id, before, after FROM change_log WHERE action_id = ? ORDER BY id`, action)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []change
	for rows.Next() {
		var c change
		if err := rows.Scan(&c.table, &c.row, &c.before, &c.after); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// reverse puts the row back as it was before c, provided it is still as c
// left it.
func (c change) reverse(ctx context.Context, tx *sql.Tx) error {
	table := db.QuoteIdent(c.table)
	now, err := db.Columns(ctx, tx, c.table)
	if err != nil {
		return err
	}
	if c.after.Valid {
		cols, err := logged(c.after.String, now)
		if err != nil {
			return err
		}
		same := make([]string, len(cols))
		for i, col := range cols {
			same[i] = db.QuoteIdent(col) + " IS " + value(col)
		}
		var ok bool
		if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE id = ?2 AND %s)`, table, strings.Join(same, " AND ")), // #nosec G201 -- names from the schema, quoted
			c.after.String, c.row).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrChanged
		}
	}
	if !c.before.Valid {
		_, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE id = ?`, c.row) // #nosec G202 -- a name from the log, quoted
		return refused(err)
	}
	cols, err := logged(c.before.String, now)
	if err != nil {
		return err
	}
	names, values := make([]string, len(cols)), make([]string, len(cols))
	for i, col := range cols {
		names[i], values[i] = db.QuoteIdent(col), value(col)
	}
	q := fmt.Sprintf(`UPDATE %s SET (%s) = (SELECT %s) WHERE id = ?2`, table, strings.Join(names, ", "), strings.Join(values, ", ")) // #nosec G201 -- as above
	args := []any{c.before.String, c.row}
	if !c.after.Valid {
		q = fmt.Sprintf(`INSERT INTO %s (%s) SELECT %s`, table, strings.Join(names, ", "), strings.Join(values, ", ")) // #nosec G201 -- as above
		args = args[:1]
	}
	_, err = tx.ExecContext(ctx, q, args...)
	return refused(err)
}

// value reads col from the row logged as the statement's first argument.
func value(col string) string {
	return `json_extract(?1, '$.` + strings.ReplaceAll(db.QuoteIdent(col), "'", "''") + `')`
}

// logged returns the columns a logged row holds, in the table's order. One
// the table no longer has can't be put back: the row counts as changed.
// One added since keeps its value, or its default in a row brought back.
func logged(row string, now []string) ([]string, error) {
	var was map[string]json.RawMessage
	if err := json.Unmarshal([]byte(row), &was); err != nil {
		return nil, err
	}
	var out []string
	for _, col := range now {
		if _, ok := was[col]; ok {
			out = append(out, col)
		}
	}
	if len(out) < len(was) {
		return nil, ErrChanged
	}
	return out, nil
}

// refused is ErrChanged for a write a constraint refused.
func refused(err error) error {
	if errors.Is(err, sqlite3.CONSTRAINT) {
		return ErrChanged
	}
	return err
}
