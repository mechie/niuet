package demo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mechie/niuet/internal/words"
)

// Lengthen makes every name, title and text in a house Seed filled long,
// to check that pages hold whatever length people give them (the tour's
// long setup). Each keeps its own text first, so what looks for it still
// finds it, and runs on into words and one that doesn't break.
//
// It's as if they had been written that long: the history doesn't show
// it, so what was done before it can't be undone.
func Lengthen(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var logged int64
	if err := tx.QueryRowContext(ctx, `SELECT max(id) FROM change_log`).Scan(&logged); err != nil {
		return err
	}
	// The audit triggers want an action to write under.
	if _, err := tx.ExecContext(ctx, `INSERT INTO current_action (id) SELECT max(id) FROM actions`); err != nil {
		return err
	}
	for _, c := range longColumns {
		if err := lengthen(ctx, tx, c.table, c.column, c.runes); err != nil {
			return fmt.Errorf("%s.%s: %w", c.table, c.column, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM current_action`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM change_log WHERE id > ?`, logged); err != nil {
		return err
	}
	return tx.Commit()
}

// nameRunes is how long a person's name gets.
const nameRunes = 60

// LongName is what a person of a house that's been through Lengthen is
// called, for the header they sign in with.
func LongName(name string) string { return long(name, nameRunes) }

// longColumns are the texts people write, with how long each gets.
var longColumns = []struct {
	table, column string
	runes         int
}{
	{"users", "display_name", nameRunes},
	{"actions", "subject", 120},
	{"oauth_clients", "name", 60},
	{"cooking_recipes", "title", 120},
	{"cooking_recipes", "source", 160},
	{"cooking_revisions", "yield_unit", 40},
	{"cooking_revisions", "steps", 300}, // each
	{"cooking_revisions", "tips", 400},
	{"cooking_revisions", "reason", 160},
	{"cooking_ingredients", "section", 60},
	{"cooking_ingredients", "name", 80},
	{"cooking_ingredients", "note", 100},
	{"cooking_ingredients", "why_fixed", 100},
	{"cooking_cooks", "changes", 300},
	{"cooking_cooks", "notes", 400},
	{"cooking_recipe_notes", "text", 300},
	{"cooking_tags", "name", 60},
	{"cooking_tastes", "subject", 80},
	{"cooking_tastes", "note", 160},
	{"cooking_guests", "name", nameRunes},
	{"cooking_stock", "name", 80},
	{"cooking_stock", "category", 60},
	{"cooking_stock", "note", 160},
	{"cooking_equipment", "name", 80},
	{"cooking_equipment", "note", 160},
	{"cooking_house_notes", "topic", 80},
	{"cooking_house_notes", "text", 400},
	{"cooking_photos", "caption", 160},
	{"cooking_icons", "name", 60},
	{"cooking_contains", "because", 120},
	{"lists_lists", "name", 80},
	{"lists_items", "text", 160},
	{"notes_versions", "title", 120},
	{"notes_versions", "text", 600},
	{"notes_photos", "caption", 160},
}

// foldedOf are the tables that find a text by its words.Key, which they
// keep in "folded", with the text's column.
var foldedOf = map[string]string{
	"cooking_tastes": "subject", "cooking_guests": "name", "cooking_stock": "name", "cooking_equipment": "name", "cooking_house_notes": "topic", "cooking_icons": "name",
	"lists_lists": "name", "lists_items": "text",
}

func lengthen(ctx context.Context, tx *sql.Tx, table, column string, runes int) error {
	texts, err := readTexts(ctx, tx, table, column)
	if err != nil {
		return err
	}
	for id, s := range texts {
		s = longer(s, runes)
		// #nosec G202 -- table and column come from the list above, never from input
		if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET `+column+` = ? WHERE rowid = ?`, s, id); err != nil {
			return err
		}
		if foldedOf[table] != column {
			continue
		}
		// #nosec G202 -- as above
		if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET folded = ? WHERE rowid = ?`, words.Key(s), id); err != nil {
			return err
		}
	}
	return nil
}

// readTexts returns a column's texts by rowid, all read before lengthen
// writes in the same transaction.
func readTexts(ctx context.Context, tx *sql.Tx, table, column string) (map[int64]string, error) {
	// #nosec G202 -- as in lengthen
	rows, err := tx.QueryContext(ctx, `SELECT rowid, `+column+` FROM `+table+` WHERE `+column+` <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	texts := map[int64]string{}
	for rows.Next() {
		var id int64
		var s string
		if err := rows.Scan(&id, &s); err != nil {
			return nil, err
		}
		texts[id] = s
	}
	return texts, rows.Err()
}

// longer runs s on, or each text of the JSON array it is. A link stays
// as it is, so that it still leads somewhere.
func longer(s string, runes int) string {
	var each []string
	if json.Unmarshal([]byte(s), &each) == nil {
		for i := range each {
			each[i] = long(each[i], runes)
		}
		b, _ := json.Marshal(each)
		return string(b)
	}
	if strings.HasPrefix(s, "https://") {
		return s
	}
	return long(s, runes)
}

// longTail runs on after a text: words, and one too long to break.
const longTail = " with the Extraordinarily Unforgettable Slowroastedcaramelisedbutternutsquash of Many Quiet Evenings and Rainy Sunday Afternoons Spent by the Stove, Far Beyond the Northern Mountains"

// long runs s on to n runes; a longer s stays as it is.
func long(s string, n int) string {
	r := []rune(s)
	if len(r) >= n {
		return s
	}
	for len(r) < n {
		r = append(r, []rune(longTail)...)
	}
	return strings.TrimRight(string(r[:n]), " ,")
}
