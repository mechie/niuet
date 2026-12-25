package db

import (
	"strings"
	"testing"
)

func TestEveryTableHasAuditDecision(t *testing.T) {
	db, _ := migrated(t)
	tables, err := queryStrings(t.Context(), db, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`)
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, table := range tables {
		known[table] = true
		if audited[table] == unaudited[table] {
			t.Errorf("table %s: list it in exactly one of audited and unaudited", table)
		}
		triggers := scalar[int](t, db, `SELECT count(*) FROM sqlite_schema WHERE type = 'trigger' AND tbl_name = ? AND name GLOB ?`, table, auditPrefix+"*")
		if want := map[bool]int{true: 3}[audited[table]]; triggers != want {
			t.Errorf("table %s has %d audit triggers, want %d", table, triggers, want)
		}
		if !audited[table] {
			continue
		}
		if pk := scalar[string](t, db, `SELECT group_concat(name || ' ' || type) FROM pragma_table_info(?) WHERE pk > 0`, table); pk != "id INTEGER" {
			t.Errorf("table %s: its key is %s, not id INTEGER", table, pk)
		}
		// Without AUTOINCREMENT, the next row takes the ID of a deleted last
		// one, which then can't come back.
		if !strings.Contains(strings.Join(strings.Fields(scalar[string](t, db, `SELECT sql FROM sqlite_schema WHERE type = 'table' AND name = ?`, table)), " "), "id INTEGER PRIMARY KEY AUTOINCREMENT") {
			t.Errorf("table %s: its id isn't INTEGER PRIMARY KEY AUTOINCREMENT", table)
		}
		// A cascade would let one person's undo take what someone else
		// added since.
		if n := scalar[int](t, db, `SELECT count(*) FROM pragma_foreign_key_list(?) WHERE on_delete <> 'NO ACTION'`, table); n != 0 {
			t.Errorf("table %s: a foreign key acts on its own when the row it points to goes", table)
		}
	}
	for _, list := range []map[string]bool{audited, unaudited} {
		for table := range list {
			if !known[table] {
				t.Errorf("%s is listed but doesn't exist", table)
			}
		}
	}
}

func TestAudit(t *testing.T) {
	db, _ := migrated(t, `CREATE TABLE "a'b" (id INTEGER PRIMARY KEY, "x""y" TEXT, twice INTEGER AS (id * 2)) STRICT`)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := Audit(t.Context(), tx, "a'b"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Exec(`INSERT INTO "a'b" (id) VALUES (1)`); err == nil || !strings.Contains(err.Error(), "write outside an action") {
		t.Errorf("a write outside an action: %v", err)
	}

	mustExec(t, db, `INSERT INTO actions (id, kind, subject, at) VALUES (7, 'k', 's', '2026-01-01T00:00:00Z')`)
	mustExec(t, db, `INSERT INTO current_action VALUES (7)`)
	mustExec(t, db, `INSERT INTO "a'b" VALUES (4, 'one')`)
	mustExec(t, db, `UPDATE "a'b" SET "x""y" = 'one'`) // no change, no row
	mustExec(t, db, `UPDATE "a'b" SET "x""y" = NULL`)
	mustExec(t, db, `DELETE FROM "a'b"`)
	got, err := queryStrings(t.Context(), db, `SELECT concat_ws('|', action_id, table_name, row_id, op, coalesce(before, '-'), coalesce(after, '-')) FROM change_log ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`7|a'b|4|insert|-|{"id":4,"x\"y":"one"}`,
		`7|a'b|4|update|{"id":4,"x\"y":"one"}|{"id":4,"x\"y":null}`,
		`7|a'b|4|delete|{"id":4,"x\"y":null}|-`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("logged\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A migration may write audited tables freely, and the triggers come back
// after it for the columns it leaves.
func TestMigrationsRunUnaudited(t *testing.T) {
	db, _ := migrated(t, `CREATE TABLE things (id INTEGER PRIMARY KEY, name TEXT) STRICT`)
	audited["things"] = true
	t.Cleanup(func() { delete(audited, "things") })
	for _, m := range []string{`SELECT 1`, `ALTER TABLE things ADD COLUMN colour TEXT; INSERT INTO things VALUES (1, 'cup', 'red')`} {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err := dropAuditTriggers(t.Context(), tx); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(m); err != nil {
			t.Fatalf("%s: %v", m, err)
		}
		if err := createAuditTriggers(t.Context(), tx); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	if n := scalar[int](t, db, `SELECT count(*) FROM change_log`); n != 0 {
		t.Errorf("a migration's write was logged")
	}
	if n := scalar[int](t, db, `SELECT count(*) FROM sqlite_schema WHERE type = 'trigger' AND tbl_name = 'things' AND sql LIKE '%colour%'`); n != 3 {
		t.Errorf("%d triggers know the new column, want 3", n)
	}
}
