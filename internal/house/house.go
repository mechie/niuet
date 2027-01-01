// Package house holds what every section of the app shares: the people of
// the household, and the actions they take, with the history and the undo
// that come from recording them.
package house

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mechie/niuet/internal/db"
)

var (
	// ErrNotFound is returned for anything that isn't there.
	ErrNotFound = errors.New("not found")
	// ErrChanged is returned when what a change starts from has changed
	// since: an edit of an older version, or an undo of something someone
	// has built on.
	ErrChanged = errors.New("changed since")
	// ErrUndone is returned when undoing an action that is already undone.
	ErrUndone = errors.New("already undone")
	// ErrForgotten is returned when undoing an action so old that what it
	// changed is no longer kept.
	ErrForgotten = errors.New("too long ago to undo")
)

// A ValidationError refuses what someone entered. Msg is a message ID.
type ValidationError struct {
	Field string // the form field it's about; may be empty
	Msg   string
	Args  []any // the message's
}

func (e *ValidationError) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Msg) }

// Invalid is a ValidationError about a form's field.
func Invalid(field, msg string, args ...any) error {
	return &ValidationError{Field: field, Msg: msg, Args: args}
}

// A House is the household's data.
type House struct {
	DB  *sql.DB
	Now func() time.Time // nil: time.Now

	still *sql.Tx // what Still reads
}

func (h *House) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Today is now, on the server's clock and in its time zone.
func (h *House) Today() time.Time { return h.now() }

// By is who does something, and through what.
type By struct {
	User  int64 // 0: the app itself, for an import
	Grant int64 // the assistant's connection; 0: in the app
}

// An Act is the action under way: the transaction its changes go in.
type Act struct {
	*sql.Tx
	ID int64
	At time.Time
	// Made is when it was done, if that's before it got here, as
	// MadeAgo says.
	Made time.Time
	By   By
	// Kind and Subject are what the history calls it. Do's callback may
	// set them when they're only known once the work is under way.
	Kind, Subject string
	// Keep is set by a callback that wrote something no history has, in a
	// table that isn't audited, and wants it kept though it changed
	// nothing else.
	Keep bool
}

// Do runs do as one action: everything it writes is saved together,
// recorded under kind and subject, and undone together. It returns the
// action's ID, or 0 if do changed nothing, which leaves no action. Audited
// tables can only be written here.
func (h *House) Do(ctx context.Context, by By, kind, subject string, do func(*Act) error) (int64, error) {
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	a := &Act{Tx: tx, At: h.now().UTC(), By: by, Kind: kind, Subject: subject}
	res, err := tx.ExecContext(ctx, `INSERT INTO actions (user_id, grant_id, kind, subject, at) VALUES (nullif(?, 0), nullif(?, 0), ?, ?, ?)`,
		by.User, by.Grant, kind, subject, db.Time(a.At))
	if err != nil {
		return 0, err
	}
	if a.ID, err = res.LastInsertId(); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO current_action (id) VALUES (?)`, a.ID); err != nil {
		return 0, err
	}
	if err := do(a); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM current_action`); err != nil {
		return 0, err
	}
	var changed bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM change_log WHERE action_id = ?)`, a.ID).Scan(&changed); err != nil {
		return 0, err
	}
	if !changed {
		if !a.Keep {
			return 0, nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM actions WHERE id = ?`, a.ID); err != nil {
			return 0, err
		}
		return 0, tx.Commit()
	}
	if a.Kind != kind || a.Subject != subject {
		if _, err := tx.ExecContext(ctx, `UPDATE actions SET kind = ?, subject = ? WHERE id = ?`, a.Kind, a.Subject, a.ID); err != nil {
			return 0, err
		}
	}
	return a.ID, tx.Commit()
}

// MadeAgo says that it was done that long ago, and waited on a phone
// without signal. Triggers see it in what's written after.
func (a *Act) MadeAgo(ctx context.Context, ago time.Duration) error {
	a.Made = a.At.Add(-ago)
	_, err := a.ExecContext(ctx, `UPDATE actions SET made_at = ? WHERE id = ?`, db.Time(a.Made), a.ID)
	return err
}

// Next returns the number for a new version of parent, a row that table's
// column says each version is of: the one after the highest there is or was
// given. One that was undone doesn't leave its number to another, however
// long ago, so an edit that started from it can't pass for one that started
// from the other.
func (a *Act) Next(ctx context.Context, table, column string, parent int64) (int, error) {
	var n int
	err := a.QueryRowContext(ctx, fmt.Sprintf(`INSERT INTO version_numbers (table_name, parent_id, highest)
		VALUES (?1, ?2, coalesce((SELECT max(number) FROM %s WHERE %s = ?2), 0) + 1)
		ON CONFLICT DO UPDATE SET highest = max(highest + 1, excluded.highest) RETURNING highest`, db.QuoteIdent(table), db.QuoteIdent(column)), // #nosec G201 -- names from the code, quoted
		table, parent).Scan(&n)
	return n, err
}

// Read runs read on the data as it is at one moment, for what takes more
// than one query to read: nothing written meanwhile shows in only some of
// them.
func Read[T any](ctx context.Context, h *House, read func(*sql.Tx) (T, error)) (T, error) {
	if h.still != nil {
		return read(h.still)
	}
	tx, err := h.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		var none T
		return none, err
	}
	defer tx.Rollback()
	return read(tx)
}

// Still gives do the house as it is at one moment: every Read of it, one
// after another, sees that.
func Still(ctx context.Context, h *House, do func(*House) error) error {
	_, err := Read(ctx, h, func(tx *sql.Tx) (struct{}, error) {
		return struct{}{}, do(&House{DB: h.DB, Now: h.Now, still: tx})
	})
	return err
}
