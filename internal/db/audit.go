package db

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Every write to an audited table is recorded in change_log, in the same
// transaction and under the action it's part of, by triggers generated
// here from the live schema. The migration runner drops them before each
// migration (so a migration can alter tables freely and its own data
// fixes aren't logged as anyone's edits) and recreates them after it, in
// the same transaction.

// audited lists the tables whose rows people change: their history is
// kept and their changes can be undone. Each has an
// id INTEGER PRIMARY KEY AUTOINCREMENT: undoing a deletion brings a row
// back under its ID, which no other may have taken since.
var audited = map[string]bool{
	"cooking_recipes":      true,
	"cooking_revisions":    true,
	"cooking_ingredients":  true,
	"cooking_cooks":        true,
	"cooking_cook_people":  true,
	"cooking_ratings":      true,
	"cooking_recipe_notes": true,
	"cooking_tags":         true,
	"cooking_tastes":       true,
	"cooking_guests":       true,
	"cooking_stock":        true,
	"cooking_equipment":    true,
	"cooking_house_notes":  true,
	"cooking_photos":       true,
	"cooking_icons":        true,
	"cooking_hidden_icons": true,
	"cooking_contains":     true,
	"lists_lists":          true,
	"lists_items":          true,
	"lists_reminders":      true,
	"notes_notes":          true,
	"notes_versions":       true,
	"notes_photos":         true,
}

// unaudited tables are left out of change_log. A test fails on any table
// in neither list, so each new table gets a decision.
var unaudited = map[string]bool{
	"schema_migrations": true,
	"users":             true, // only personal settings change in it
	"actions":           true, // the log itself
	"current_action":    true,
	"change_log":        true,
	"lists_said":        true, // changes nothing anyone sees
	"lists_received":    true, // nor this
	"lists_walked":      true, // learned from the ticks, and follows their undos
	"lists_told":        true, // what was sent can't be undone
	"push_key":          true, // a secret
	"push_devices":      true, // each person's own, with secrets
	"push_messages":     true, // gone once they're sent
	"version_numbers":   true, // outlives what's undone, on purpose
	"oauth_clients":     true, // credentials (kit/oauth): hashes and their bookkeeping
	"oauth_grants":      true,
	"oauth_codes":       true,
	"oauth_tokens":      true,
}

const auditPrefix = "audit_"

func dropAuditTriggers(ctx context.Context, tx *sql.Tx) error {
	names, err := queryStrings(ctx, tx,
		`SELECT name FROM sqlite_schema WHERE type = 'trigger' AND name GLOB ?`, auditPrefix+"*")
	if err != nil {
		return err
	}
	for _, n := range names {
		if _, err := tx.ExecContext(ctx, `DROP TRIGGER `+QuoteIdent(n)); err != nil {
			return err
		}
	}
	return nil
}

func createAuditTriggers(ctx context.Context, tx *sql.Tx) error {
	tables, err := queryStrings(ctx, tx,
		`SELECT name FROM sqlite_schema WHERE type = 'table' ORDER BY name`)
	if err != nil {
		return err
	}
	for _, t := range tables {
		if !audited[t] {
			continue
		}
		if err := Audit(ctx, tx, t); err != nil {
			return err
		}
	}
	return nil
}

// Audit puts the audit triggers on table. The migration runner calls it
// for every audited table; tests, for tables of their own.
func Audit(ctx context.Context, tx *sql.Tx, table string) error {
	cols, err := Columns(ctx, tx, table)
	if err != nil {
		return err
	}
	for _, stmt := range auditTriggers(table, cols) {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("audit trigger on %s: %w", table, err)
		}
	}
	return nil
}

func auditTriggers(table string, cols []string) []string {
	row := func(x string) string { return RowJSON(x, cols) }
	trigger := func(op, when, id, before, after string) string {
		return fmt.Sprintf(`CREATE TRIGGER %s AFTER %s ON %s %sBEGIN
	SELECT RAISE(ABORT, 'write outside an action') WHERE NOT EXISTS (SELECT 1 FROM current_action);
	INSERT INTO change_log (action_id, table_name, row_id, op, before, after)
		VALUES ((SELECT id FROM current_action), %s, %s, %s, %s, %s);
END`, QuoteIdent(auditPrefix+table+"_"+op), strings.ToUpper(op), QuoteIdent(table), when, quoteString(table), id, quoteString(op), before, after)
	}
	return []string{
		trigger("insert", "", "NEW.id", "NULL", row("NEW")),
		// Saving a row as it was isn't a change.
		trigger("update", "WHEN "+row("OLD")+" IS NOT "+row("NEW")+" ", "NEW.id", row("OLD"), row("NEW")),
		trigger("delete", "", "OLD.id", row("OLD"), "NULL"),
	}
}

// RowJSON is SQL for a row of the table or alias x as a JSON object.
func RowJSON(x string, cols []string) string {
	var args []string
	for _, c := range cols {
		args = append(args, quoteString(c), x+"."+QuoteIdent(c))
	}
	return "json_object(" + strings.Join(args, ", ") + ")"
}

// Audited returns the audited tables, which are those that hold what the
// household wrote.
func Audited() []string { return slices.Sorted(maps.Keys(audited)) }

// A Querier is a *sql.DB, *sql.Tx or *sql.Conn.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Columns returns table's columns, without generated ones, which can't be
// written.
func Columns(ctx context.Context, q Querier, table string) ([]string, error) {
	return queryStrings(ctx, q, `SELECT name FROM pragma_table_info(?) ORDER BY cid`, table)
}

func queryStrings(ctx context.Context, q Querier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// QuoteIdent quotes an SQL identifier.
func QuoteIdent(s string) string  { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func quoteString(s string) string { return `'` + strings.ReplaceAll(s, `'`, `''`) + `'` }
