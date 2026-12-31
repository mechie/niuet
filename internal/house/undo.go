package house

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3"

	"github.com/mechie/niuet/internal/db"
)

// The kind of an action that undoes another is one of these before the
// other's kind, and its subject is the other's. Undoing an undo is a redo.
const (
	undoPrefix = "undo:"
	redoPrefix = "redo:"
)

// Undone returns the kind that kind undid, or brought back with redo; ""
// when kind is neither.
func Undone(kind string) (was string, redo bool) {
	if k, ok := strings.CutPrefix(kind, undoPrefix); ok {
		return k, false
	}
	if k, ok := strings.CutPrefix(kind, redoPrefix); ok {
		return k, true
	}
	return "", false
}

// undoing is the kind of an action that undoes one of kind.
func undoing(kind string) string {
	was, redo := Undone(kind)
	switch {
	case was == "":
		return undoPrefix + kind
	case redo:
		return undoPrefix + was
	}
	return redoPrefix + was
}

// Undo reverses everything the action id wrote, as an action of its own,
// and returns that one's ID: undoing it brings the change back. It
// refuses, changing nothing, with ErrChanged when any of the rows has
// changed since or something now depends on one of them, with ErrUndone
// when the action is already undone, and with ErrForgotten once Forget has
// had it. An assistant can undo only
// what was done through its own connection: another's is ErrNotFound.
func (h *House) Undo(ctx context.Context, by By, id int64) (int64, error) {
	return h.Do(ctx, by, undoPrefix, "", func(a *Act) error {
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
		if old.Forgotten {
			return ErrForgotten
		}
		a.Kind, a.Subject = undoing(old.Kind), old.Subject
		changes, err := changesOf(ctx, a.Tx, id)
		if err != nil {
			return err
		}
		// First, so that triggers on what it changes see it.
		if _, err := a.ExecContext(ctx, `UPDATE actions SET undoes = ? WHERE id = ?`, id, a.ID); err != nil {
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
		if _, err := a.ExecContext(ctx, `UPDATE actions SET undone_by = ? WHERE id = ?`, a.ID, id); err != nil {
			return err
		}
		return stands(ctx, a, old.Undoes)
	})
}

// Latest is now, or when the last action was if that's earlier: what's to
// be let go of for good is counted from it, so that a server that starts
// with its clock ahead doesn't let go of everything.
func (h *House) Latest(ctx context.Context) (time.Time, error) {
	now := h.now()
	var last sql.NullString
	if err := h.DB.QueryRowContext(ctx, `SELECT max(at) FROM actions`).Scan(&last); err != nil || !last.Valid {
		return now, err
	}
	at, err := time.Parse(db.TimeLayout, last.String)
	if err != nil || at.After(now) {
		return now, err
	}
	return at, nil
}

// Forget lets go of what the actions before a time changed, so that what
// was deleted by then is really gone. That they were done stays in the
// history. It returns how many can no longer be undone.
func (h *House) Forget(ctx context.Context, before time.Time) (int, error) {
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	const old = ` FROM change_log WHERE action_id IN (SELECT id FROM actions WHERE at < ?)`
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(DISTINCT action_id)`+old, db.Time(before)).Scan(&n); err != nil || n == 0 {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE`+old, db.Time(before)); err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// stands says what holds down a line of undos once one of them is undone:
// what that one had undone stands again, what this in turn had undone is
// undone by it again, and so on.
func stands(ctx context.Context, a *Act, id int64) error {
	for by := int64(0); id != 0; {
		var undoes int64
		if err := a.QueryRowContext(ctx, `UPDATE actions SET undone_by = nullif(?, 0) WHERE id = ? RETURNING coalesce(undoes, 0)`, by, id).Scan(&undoes); err != nil {
			return err
		}
		if by == 0 {
			by = id
		} else {
			by = 0
		}
		id = undoes
	}
	return nil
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
	id            int64
	table         string
	row           int64
	before, after sql.NullString // JSON objects; null before an insert and after a delete
}

func changesOf(ctx context.Context, tx *sql.Tx, action int64) ([]change, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, table_name, row_id, before, after FROM change_log WHERE action_id = ? ORDER BY id`, action)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []change
	for rows.Next() {
		var c change
		if err := rows.Scan(&c.id, &c.table, &c.row, &c.before, &c.after); err != nil {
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
			// To the letter: a column can take capitals as the same.
			same[i] = db.QuoteIdent(col) + " COLLATE BINARY IS " + value(col)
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
		if err := c.untouched(ctx, tx, now); err != nil {
			return err
		}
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

// untouched refuses to take out a row c added when a column added since,
// which c can't have logged, has been changed: it must be as the first
// change to know of the column found it.
func (c change) untouched(ctx context.Context, tx *sql.Tx, now []string) error {
	cols, err := logged(c.after.String, now)
	if err != nil {
		return err
	}
	for _, col := range now {
		if slices.Contains(cols, col) {
			continue
		}
		var changed bool
		if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT coalesce((SELECT j.value IS NOT t.%s COLLATE BINARY FROM change_log l, json_each(l.before) j, %s t
			WHERE l.table_name = ? AND l.row_id = ? AND l.id > ? AND j.key = ? AND t.id = l.row_id ORDER BY l.id LIMIT 1), 0)`, // #nosec G201 -- names from the schema, quoted
			db.QuoteIdent(col), db.QuoteIdent(c.table)), c.table, c.row, c.id, col).Scan(&changed); err != nil {
			return err
		}
		if changed {
			return ErrChanged
		}
	}
	return nil
}

// value reads col from the row logged as the statement's first argument.
// A path into the JSON can't name a column with a double quote in it.
func value(col string) string {
	return `(SELECT value FROM json_each(?1) WHERE key = '` + strings.ReplaceAll(col, "'", "''") + `')`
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
