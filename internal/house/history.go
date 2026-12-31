package house

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/mechie/niuet/internal/db"
)

// An Action is one thing someone did, as the history shows it.
type Action struct {
	ID       int64
	By       By
	Who      string // the person's name; "": the app itself
	Through  string // the assistant's or token's name; "": the app
	Kind     string
	Subject  string
	At       time.Time
	Undoes   int64 // the action this one undid
	UndoneBy int64 // the undo in force; 0: not undone
	// Forgotten is whether what it changed is no longer kept (Forget).
	Forgotten bool
}

const actionQuery = `SELECT a.id, coalesce(a.user_id, 0), coalesce(a.grant_id, 0), coalesce(u.display_name, ''), coalesce(c.name, g.name, ''),
		a.kind, a.subject, a.at, coalesce(a.undoes, 0), coalesce(a.undone_by, 0),
		NOT EXISTS (SELECT 1 FROM change_log WHERE action_id = a.id)
	FROM actions a LEFT JOIN users u ON u.id = a.user_id
		LEFT JOIN oauth_grants g ON g.id = a.grant_id LEFT JOIN oauth_clients c ON c.id = g.client_id `

func scanAction(row interface{ Scan(...any) error }) (Action, error) {
	var a Action
	var at string
	err := row.Scan(&a.ID, &a.By.User, &a.By.Grant, &a.Who, &a.Through, &a.Kind, &a.Subject, &at, &a.Undoes, &a.UndoneBy, &a.Forgotten)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	a.At, err = time.Parse(db.TimeLayout, at)
	return a, err
}

// Action returns one action.
func (h *House) Action(ctx context.Context, id int64) (Action, error) {
	return scanAction(h.DB.QueryRowContext(ctx, actionQuery+`WHERE a.id = ?`, id))
}

// History returns up to n actions, newest first, starting below the
// action before (0: from the newest). It leaves out those of the kinds
// without that someone did in the app, not through an assistant.
func (h *House) History(ctx context.Context, before int64, n int, without ...string) ([]Action, error) {
	kinds, err := json.Marshal(append([]string{}, without...))
	if err != nil {
		return nil, err
	}
	return h.actions(ctx, `WHERE (?1 = 0 OR a.id < ?1) AND (a.grant_id IS NOT NULL OR a.kind NOT IN (SELECT value FROM json_each(?3)))
		ORDER BY a.id DESC LIMIT ?2`, before, n, string(kinds))
}

// HistoryOf returns the actions that changed one of table's rows, newest
// first.
func (h *House) HistoryOf(ctx context.Context, table string, row int64) ([]Action, error) {
	return h.actions(ctx, `WHERE a.id IN (SELECT action_id FROM change_log WHERE table_name = ? AND row_id = ?) ORDER BY a.id DESC`, table, row)
}

func (h *House) actions(ctx context.Context, where string, args ...any) ([]Action, error) {
	rows, err := h.DB.QueryContext(ctx, actionQuery+where, args...) // #nosec G202 -- the callers' constants
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Action
	for rows.Next() {
		a, err := scanAction(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
