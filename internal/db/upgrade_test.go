package db_test

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/demo"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
)

// Upgrade fixtures (testdata/upgrade/vNNNN.sql.gz) are the demo house as
// it was at a schema version: the whole database, as SQL. TestUpgrades
// loads each, migrates it to the newest schema and checks nothing was
// lost: migrations run on houses people live in, which hold rows in
// states a migration from empty never meets.
//
// A change that adds a migration also adds the fixture for it, which
// -update writes (go test ./internal/db -run TestUpgrades -update): the
// next migration then runs on data the newest schema shaped. The data is
// the demo's, all invented.

var update = flag.Bool("update", false, "write the upgrade fixture for the newest schema version")

// upgradeChanges are the changes a later migration makes on purpose to
// what an older fixture holds, with why, keyed by the fixture's version
// and what changes: "vNNNN table.column" (its values, or the column is
// gone), or "vNNNN table" (rows, or the whole table, gone).
var upgradeChanges = map[string]string{}

var fixtureName = regexp.MustCompile(`^v(\d{4})\.sql\.gz$`)

func TestUpgrades(t *testing.T) {
	t.Parallel()
	ms, err := db.LoadMigrations(db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	head := ms[len(ms)-1].Version
	dir := filepath.Join("testdata", "upgrade")
	if *update {
		writeFixture(t, dir, head)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var versions []int
	for _, e := range entries {
		if m := fixtureName.FindStringSubmatch(e.Name()); m != nil {
			v, _ := strconv.Atoi(m[1])
			versions = append(versions, v)
		}
	}
	if !slices.Contains(versions, head) {
		t.Errorf("no upgrade fixture for schema version %d: run go test ./internal/db -run TestUpgrades -update, and commit testdata/upgrade/", head)
	}
	fresh := schema(t, dbtest.Migrated(t))

	for _, v := range versions {
		name := fmt.Sprintf("v%04d", v)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := loadFixture(t, filepath.Join(dir, name+".sql.gz"))
			if got, err := db.SchemaVersion(t.Context(), d); err != nil || got != v {
				t.Fatalf("the fixture's schema version is %d, %v", got, err)
			}
			// As if each table's newest row had been deleted, which is when
			// rebuilding one without its row there shows.
			if _, err := d.ExecContext(t.Context(), `UPDATE `+sequences+` SET seq = seq + 1`); err != nil {
				t.Fatal(err)
			}
			before := contents(t, d)
			if _, err := db.Migrate(t.Context(), d, db.Migrations); err != nil {
				t.Fatalf("migrating: %v", err)
			}

			if got := column(t, d, `PRAGMA integrity_check`); !slices.Equal(got, []string{"ok"}) {
				t.Errorf("integrity_check: %q", got)
			}
			if bad := column(t, d, `SELECT DISTINCT "table" FROM pragma_foreign_key_check`); len(bad) > 0 {
				t.Errorf("foreign keys broken in %v", bad)
			}
			// It's shaped as one migrated from empty.
			got := schema(t, d)
			for _, s := range got {
				if !slices.Contains(fresh, s) {
					t.Errorf("only after upgrading: %s", s)
				}
			}
			for _, s := range fresh {
				if !slices.Contains(got, s) {
					t.Errorf("only when migrated from empty: %s", s)
				}
			}
			for _, lost := range compare(name, before, contents(t, d), upgradeChanges) {
				t.Error(lost)
			}
		})
	}
}

// TestCompare checks that what TestUpgrades relies on sees each kind of
// loss.
func TestCompare(t *testing.T) {
	t.Parallel()
	old := tables{
		"notes": {{"id": "1", "title": "'a'"}, {"id": "2", "title": "'b'"}},
		"tags":  {{"note_id": "1", "tag": "'x'"}, {"note_id": "1", "tag": "'x'"}},
	}
	tests := []struct {
		name    string
		got     tables
		allowed []string
		want    []string // what each loss starts with
	}{
		{name: "more of everything", got: tables{
			"notes": {{"id": "2", "title": "'b'", "pinned": "0"}, {"id": "1", "title": "'a'", "pinned": "0"}, {"id": "3", "title": "'c'", "pinned": "1"}},
			"tags":  {{"note_id": "1", "tag": "'x'", "at": "1"}, {"note_id": "1", "tag": "'x'", "at": "2"}},
			"new":   {{"id": "1"}},
		}},
		{name: "a table gone", got: tables{"notes": old["notes"]}, want: []string{"tags: "}},
		{name: "a row gone", got: tables{"notes": old["notes"][:1], "tags": old["tags"]}, want: []string{"notes 2: "}},
		{name: "one of two like rows gone", got: tables{"notes": old["notes"], "tags": old["tags"][:1]}, want: []string{"tags: "}},
		{name: "a value changed", got: tables{"notes": {{"id": "1", "title": "'A'"}, old["notes"][1]}, "tags": old["tags"]}, want: []string{"notes 1: title "}},
		{name: "a column gone", got: tables{"notes": {{"id": "1"}, {"id": "2"}}, "tags": old["tags"]}, want: []string{"notes 1: title was 'a', now gone", "notes 2: title "}},
		{name: "a column gone on purpose", got: tables{"notes": {{"id": "1"}, {"id": "2"}}, "tags": {{"note_id": "1"}, {"note_id": "1"}}}, allowed: []string{"v0001 notes.title", "v0001 tags.tag"}},
		{name: "rows gone on purpose", got: tables{"notes": old["notes"][:1]}, allowed: []string{"v0001 notes", "v0001 tags"}},
		{name: "allowed for another version", got: tables{"notes": old["notes"]}, allowed: []string{"v0002 tags"}, want: []string{"tags: "}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			allowed := map[string]string{}
			for _, k := range tt.allowed {
				allowed[k] = "why"
			}
			got := compare("v0001", old, tt.got, allowed)
			if len(got) != len(tt.want) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
			for i := range got {
				if !strings.HasPrefix(got[i], tt.want[i]) {
					t.Errorf("got %q, want %q", got[i], tt.want[i])
				}
			}
		})
	}
}

// tables are every table's rows, each a value (as SQL) by its column.
type tables map[string][]map[string]string

// compare says what old held that got doesn't: a row with an id is looked
// for by it, one without by all its values. Tables, rows and columns that
// are new are fine, as is what allowed names.
func compare(version string, old, got tables, allowed map[string]string) (lost []string) {
	may := func(what string) bool { return allowed[version+" "+what] != "" }
	for _, table := range slices.Sorted(maps.Keys(old)) {
		if _, ok := got[table]; !ok {
			if !may(table) {
				lost = append(lost, table+": the table is gone")
			}
			continue
		}
		differ := func(was, is map[string]string) (cols []string) {
			for _, col := range slices.Sorted(maps.Keys(was)) {
				if is[col] != was[col] && !may(table+"."+col) {
					cols = append(cols, col)
				}
			}
			return cols
		}
		left := slices.Clone(got[table])
		for _, row := range old[table] {
			id, hasID := row["id"]
			i := slices.IndexFunc(left, func(r map[string]string) bool {
				if hasID {
					return r["id"] == id
				}
				return len(differ(row, r)) == 0
			})
			if i < 0 {
				if !may(table) {
					lost = append(lost, strings.TrimSpace(table+" "+id)+fmt.Sprintf(": the row is gone: %v", row))
				}
				continue
			}
			for _, col := range differ(row, left[i]) {
				lost = append(lost, fmt.Sprintf("%s %s: %s was %s, now %s", table, id, col, row[col], cmp.Or(left[i][col], "gone")))
			}
			left = slices.Delete(left, i, i+1)
		}
	}
	return lost
}

// writeFixture fills a demo house at the newest schema and writes it,
// unless that version has a fixture: one that was released is never
// written again.
func writeFixture(t *testing.T, dir string, version int) {
	t.Helper()
	path := filepath.Join(dir, fmt.Sprintf("v%04d.sql.gz", version))
	if _, err := os.Stat(path); err == nil {
		t.Logf("%s exists; delete it to write it again", path)
		return
	}
	d := dbtest.Migrated(t)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	if err := demo.Seed(t.Context(), &house.House{DB: d}, &photos.Files{Dir: t.TempDir()}, "alex@example.com", now); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := io.WriteString(zw, dump(t, d, version)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", path)
}

// sequences is SQLite's table of the last id each table gave, which
// keeps the id of a deleted row from being given again. A migration that
// rebuilds a table has to carry its row over.
const sequences = "sqlite_sequence"

// dump is the database as SQL: tables, their rows, then indexes, views
// and triggers, so the triggers neither refuse nor log the rows as
// they're loaded.
func dump(t *testing.T, d *sql.DB, version int) string {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "-- Niuet upgrade fixture: the demo house at schema version %d (internal/db/upgrade_test.go).\n", version)
	objects := func(where string) {
		for _, s := range column(t, d, `SELECT sql FROM sqlite_schema WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' AND `+where+` ORDER BY rowid`) {
			b.WriteString(s + ";\n")
		}
	}
	objects(`type = 'table'`)
	all := contents(t, d)
	names := slices.DeleteFunc(slices.Sorted(maps.Keys(all)), func(t string) bool { return t == sequences })
	for _, table := range append(names, sequences) {
		if table == sequences { // SQLite has filled it for the rows so far
			b.WriteString("DELETE FROM " + sequences + ";\n")
		}
		for _, row := range all[table] {
			cols := slices.Sorted(maps.Keys(row))
			quoted, values := make([]string, len(cols)), make([]string, len(cols))
			for i, c := range cols {
				quoted[i], values[i] = db.QuoteIdent(c), row[c]
			}
			fmt.Fprintf(&b, "INSERT INTO %s (%s) VALUES (%s);\n", db.QuoteIdent(table), strings.Join(quoted, ", "), strings.Join(values, ", "))
		}
	}
	objects(`type IN ('index', 'view', 'trigger')`)
	return b.String()
}

// loadFixture makes a database from a fixture's SQL.
func loadFixture(t *testing.T, path string) *sql.DB {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	stmts, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "niuet.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	// Foreign keys are off while rows go in table by table, some before
	// the rows they point at. That's the connection's, so it's all on one.
	c, err := d.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, s := range []string{`PRAGMA foreign_keys = OFF`, "BEGIN;\n" + string(stmts) + "COMMIT", `PRAGMA foreign_keys = ON`} {
		if _, err := c.ExecContext(t.Context(), s); err != nil {
			t.Fatalf("loading %s: %v", path, err)
		}
	}
	return d
}

// schema is every table, index, view and trigger, as SQL.
func schema(t *testing.T, d *sql.DB) []string {
	t.Helper()
	return column(t, d, `SELECT type || ' ' || name || ': ' || sql FROM sqlite_schema WHERE sql IS NOT NULL ORDER BY type, name`)
}

func contents(t *testing.T, d *sql.DB) tables {
	t.Helper()
	all := tables{}
	for _, table := range column(t, d, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_stat%'`) {
		cols, err := db.Columns(t.Context(), d, table)
		if err != nil {
			t.Fatal(err)
		}
		quoted := make([]string, len(cols))
		for i, c := range cols {
			quoted[i] = `quote(` + db.QuoteIdent(c) + `)`
		}
		all[table] = []map[string]string{}
		rows, err := d.QueryContext(t.Context(), `SELECT `+strings.Join(quoted, ", ")+` FROM `+db.QuoteIdent(table)+` ORDER BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			values, into := make([]string, len(cols)), make([]any, len(cols))
			for i := range values {
				into[i] = &values[i]
			}
			if err := rows.Scan(into...); err != nil {
				t.Fatal(err)
			}
			row := map[string]string{}
			for i, c := range cols {
				row[c] = values[i]
			}
			all[table] = append(all[table], row)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	return all
}

func column(t *testing.T, d *sql.DB, q string) []string {
	t.Helper()
	rows, err := d.QueryContext(t.Context(), q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
