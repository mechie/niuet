package house

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/db/dbtest"
)

var t0 = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// newHouse is a house with two people, Alex (1) and Sam (2), an
// assistant's connection for each (1 and 2), and two tables of its own:
// shelves, and the jars on them.
func newHouse(t *testing.T) *House {
	t.Helper()
	d := dbtest.Migrated(t)
	h := &House{DB: d, Now: func() time.Time { return t0 }}
	for _, login := range []string{"alex@example.com", "sam@example.com"} {
		if _, err := h.EnsureUser(t.Context(), login, ""); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, d, `CREATE TABLE shelves (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE) STRICT;
		CREATE TABLE jars (id INTEGER PRIMARY KEY AUTOINCREMENT, shelf INTEGER NOT NULL REFERENCES shelves(id), label TEXT COLLATE NOCASE, litres REAL) STRICT;
		INSERT INTO oauth_clients VALUES ('c', 'Claude', '[]', '2026-01-01T00:00:00Z');
		INSERT INTO oauth_grants (id, user_id, client_id, name, token_tail, scope, resource, created_at, expires_at) VALUES
			(1, 1, 'c', NULL, NULL, 's', 'r', '2026-01-01T00:00:00Z', '9999-12-31T23:59:59Z'),
			(2, 2, NULL, 'Laptop', 'abcd', 's', 'r', '2026-01-01T00:00:00Z', '9999-12-31T23:59:59Z')`)
	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"shelves", "jars"} {
		if err := db.Audit(t.Context(), tx, table); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return h
}

func exec(t *testing.T, d *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := d.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// do runs the statements as one action of Alex's.
func do(t *testing.T, h *House, stmts ...string) int64 {
	t.Helper()
	return doBy(t, h, By{User: 1}, stmts...)
}

func doBy(t *testing.T, h *House, by By, stmts ...string) int64 {
	t.Helper()
	id, err := h.Do(t.Context(), by, "tidy", "the shelves", func(a *Act) error {
		for _, q := range stmts {
			if _, err := a.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// state is both tables' rows, in one line.
func state(t *testing.T, h *House) string {
	t.Helper()
	rows, err := h.DB.Query(`SELECT 'shelf ' || id || ' ' || name FROM shelves
		UNION ALL SELECT concat_ws(' ', 'jar', id, 'on', shelf, coalesce(label, 'NULL'), typeof(litres), litres) FROM jars ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, ", ")
}

func TestEnsureUser(t *testing.T) {
	h := &House{DB: dbtest.Migrated(t)}
	ctx := t.Context()
	for _, tc := range []struct{ login, name, want string }{
		{"alex@example.com", "", "1 alex"},
		{"alex@example.com", "Alex Example", "1 Alex Example"},
		{"Alex@Example.com", "", "1 Alex Example"}, // no name keeps the one known
		{"alex@example.com", " Alex ", "1 Alex"},
		{"sam@example.com", "Sam", "2 Sam"},
	} {
		u, err := h.EnsureUser(ctx, tc.login, tc.name)
		if got := fmt.Sprint(u.ID, " ", u.Name); err != nil || got != tc.want {
			t.Errorf("%s %q: %s, %v; want %s", tc.login, tc.name, got, err, tc.want)
		}
	}
	us, err := h.Users(ctx)
	if err != nil || len(us) != 2 || us[0].Login != "alex@example.com" || us[1].Name != "Sam" {
		t.Errorf("users %+v, %v", us, err)
	}
}

func TestSettings(t *testing.T) {
	h := newHouse(t)
	ctx := t.Context()
	if err := errors.Join(h.SetLocale(ctx, 1, "ca"), h.SetTheme(ctx, 1, "dark")); err != nil {
		t.Fatal(err)
	}
	var v *ValidationError
	if err := h.SetTheme(ctx, 1, "sepia"); !errors.As(err, &v) || v.Field != "theme" {
		t.Errorf("sepia: %v", err)
	}
	us, _ := h.Users(ctx)
	if us[0].Locale != "ca" || us[0].Theme != "dark" || us[1].Locale != "" || us[1].Theme != "" {
		t.Errorf("%+v", us)
	}
	if err := errors.Join(h.SetLocale(ctx, 1, ""), h.SetTheme(ctx, 1, "")); err != nil {
		t.Fatal(err)
	}
	if u, _ := h.EnsureUser(ctx, "alex@example.com", ""); u.Locale != "" || u.Theme != "" {
		t.Errorf("back to the device's: %+v", u)
	}
}

func TestDo(t *testing.T) {
	h := newHouse(t)
	ctx := t.Context()

	id, err := h.Do(ctx, By{User: 2, Grant: 2}, "shelf.add", "", func(a *Act) error {
		if a.By.User != 2 || !a.At.Equal(t0) {
			t.Errorf("act %+v", a)
		}
		a.Subject = "Spices"
		_, err := a.Exec(`INSERT INTO shelves (name) VALUES ('Spices')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.Action(ctx, id)
	want := Action{ID: id, By: By{User: 2, Grant: 2}, Who: "sam", Through: "Laptop", Kind: "shelf.add", Subject: "Spices", At: t0}
	if err != nil || got != want {
		t.Errorf("action %+v, %v\nwant %+v", got, err, want)
	}

	// Nothing changed: no action.
	if id := do(t, h, `UPDATE shelves SET name = 'Spices'`); id != 0 {
		t.Errorf("an action that changed nothing got ID %d", id)
	}
	// Refused halfway: nothing kept.
	boom := errors.New("boom")
	if _, err := h.Do(ctx, By{User: 1}, "k", "s", func(a *Act) error {
		a.Exec(`INSERT INTO shelves (name) VALUES ('Oils')`)
		return boom
	}); err != boom {
		t.Errorf("got %v", err)
	}
	if s := state(t, h); s != "shelf 1 Spices" {
		t.Errorf("state %s", s)
	}
	if as, err := h.History(ctx, 0, 10); err != nil || len(as) != 1 {
		t.Errorf("history %+v, %v", as, err)
	}
	// The app's own actions name nobody.
	id, err = h.Do(ctx, By{}, "import", "s", func(a *Act) error {
		_, err := a.Exec(`INSERT INTO shelves (name) VALUES ('Oils')`)
		return err
	})
	if a, aerr := h.Action(ctx, id); err != nil || aerr != nil || a.Who != "" || a.By != (By{}) {
		t.Errorf("%+v, %v, %v", a, err, aerr)
	}
	if _, err := h.Action(ctx, 99); err != ErrNotFound {
		t.Errorf("a missing action: %v", err)
	}
}

// The kind can turn out to be another one once the work is done.
func TestDoChangesKind(t *testing.T) {
	h := newHouse(t)
	id, err := h.Do(t.Context(), By{User: 1}, "shelf.add", "Spices", func(a *Act) error {
		a.Kind = "shelf.restore"
		_, err := a.Exec(`INSERT INTO shelves (name) VALUES ('Spices')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if a, err := h.Action(t.Context(), id); err != nil || a.Kind != "shelf.restore" || a.Subject != "Spices" {
		t.Errorf("%+v, %v", a, err)
	}
}

func TestHistory(t *testing.T) {
	h := newHouse(t)
	ctx := t.Context()
	a := do(t, h, `INSERT INTO shelves (name) VALUES ('Spices')`)
	b := doBy(t, h, By{User: 1, Grant: 1}, `INSERT INTO shelves (name) VALUES ('Oils')`)
	c := do(t, h, `UPDATE shelves SET name = 'Herbs' WHERE id = 1`)
	ids := func(as []Action, err error) string {
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, a := range as {
			out = append(out, a.ID)
		}
		return fmt.Sprint(out)
	}
	if got, want := ids(h.History(ctx, 0, 2)), fmt.Sprint([]int64{c, b}); got != want {
		t.Errorf("first page %s, want %s", got, want)
	}
	if got, want := ids(h.History(ctx, b, 2)), fmt.Sprint([]int64{a}); got != want {
		t.Errorf("second page %s, want %s", got, want)
	}
	if got, want := ids(h.HistoryOf(ctx, "shelves", 1)), fmt.Sprint([]int64{c, a}); got != want {
		t.Errorf("the shelf's %s, want %s", got, want)
	}
	if got, _ := h.Action(ctx, b); got.Who != "alex" || got.Through != "Claude" {
		t.Errorf("through an assistant: %+v", got)
	}
}

func TestUndo(t *testing.T) {
	h := newHouse(t)
	ctx := t.Context()
	do(t, h, `INSERT INTO shelves (name) VALUES ('Spices'), ('Oils')`,
		`INSERT INTO jars VALUES (1, 1, 'Paprika', 0.5), (2, 1, NULL, 2.0)`)
	before := state(t, h)
	// Everything an action can do to a row, some to the same one, and a
	// row deleted before the one it points at.
	id := do(t, h,
		`UPDATE jars SET litres = 1.0, label = 'Hot paprika' WHERE id = 1`,
		`UPDATE jars SET label = NULL WHERE id = 1`,
		`DELETE FROM jars WHERE id = 2`,
		`DELETE FROM shelves WHERE name = 'Oils'`,
		`INSERT INTO shelves (name) VALUES ('Teas')`,
		`INSERT INTO jars VALUES (3, 3, 'Mint', NULL)`,
		`UPDATE jars SET litres = 0.25 WHERE id = 3`)
	after := state(t, h)

	undo, err := h.Undo(ctx, By{User: 2}, id)
	if err != nil {
		t.Fatal(err)
	}
	if got := state(t, h); got != before {
		t.Errorf("undone:\n%s\nwant\n%s", got, before)
	}
	old, _ := h.Action(ctx, id)
	a, _ := h.Action(ctx, undo)
	if old.UndoneBy != undo || a.Undoes != id || a.Kind != "undo:tidy" || a.Subject != "the shelves" || a.Who != "sam" {
		t.Errorf("undone %+v by %+v", old, a)
	}
	if _, err := h.Undo(ctx, By{User: 1}, id); err != ErrUndone {
		t.Errorf("undone twice: %v", err)
	}

	// Undoing the undo brings it back, and it can be undone again.
	redo, err := h.Undo(ctx, By{User: 1}, undo)
	if err != nil {
		t.Fatal(err)
	}
	if got := state(t, h); got != after {
		t.Errorf("redone:\n%s\nwant\n%s", got, after)
	}
	if a, _ := h.Action(ctx, redo); a.Kind != "redo:tidy" || a.Subject != "the shelves" {
		t.Errorf("redone by %+v", a)
	}
	if old, _ := h.Action(ctx, id); old.UndoneBy != 0 {
		t.Errorf("after redoing it still counts as undone: %+v", old)
	}
	if a, _ := h.Action(ctx, undo); a.UndoneBy != redo {
		t.Errorf("the undo: %+v", a)
	}
	if _, err := h.Undo(ctx, By{User: 1}, id); err != nil {
		t.Errorf("undoing it again: %v", err)
	}
	if got := state(t, h); got != before {
		t.Errorf("undone again: %s", got)
	}
	if _, err := h.Undo(ctx, By{User: 1}, 99); err != ErrNotFound {
		t.Errorf("a missing action: %v", err)
	}
}

// What was added since doesn't take a deleted row's place, though it was
// the last one: it can still come back.
func TestUndoDeleteAfterInsert(t *testing.T) {
	h := newHouse(t)
	do(t, h, `INSERT INTO shelves (name) VALUES ('Spices')`, `INSERT INTO jars (shelf, label) VALUES (1, 'Paprika')`)
	id := do(t, h, `DELETE FROM jars WHERE id = 1`)
	do(t, h, `INSERT INTO jars (shelf, label) VALUES (1, 'Mint')`)
	if _, err := h.Undo(t.Context(), By{User: 1}, id); err != nil {
		t.Fatal(err)
	}
	if got, want := state(t, h), "jar 1 on 1 Paprika null, jar 2 on 1 Mint null, shelf 1 Spices"; got != want {
		t.Errorf("undone:\n%s\nwant\n%s", got, want)
	}
}

// Undoing an undo's undo, and so on: who's undone by whom follows.
func TestUndoLine(t *testing.T) {
	h := newHouse(t)
	line := []int64{do(t, h, `INSERT INTO shelves (name) VALUES ('Spices')`)}
	for range 5 {
		id, err := h.Undo(t.Context(), By{User: 1}, line[len(line)-1])
		if err != nil {
			t.Fatal(err)
		}
		line = append(line, id)
		// From the last back: it stands, so the one before is undone by
		// it, so the one before that stands.
		for i := range line {
			want := int64(0)
			if (len(line)-1-i)%2 == 1 {
				want = line[i+1]
			}
			if a, err := h.Action(t.Context(), line[i]); err != nil || a.UndoneBy != want {
				t.Errorf("of %d, number %d is undone by %d, want %d (%v)", len(line), i, a.UndoneBy, want, err)
			}
		}
		if there := state(t, h) != ""; there != (len(line)%2 == 1) {
			t.Errorf("after %d, the shelf there: %v", len(line), there)
		}
	}
	if _, err := h.Undo(t.Context(), By{User: 1}, line[0]); err != ErrUndone {
		t.Errorf("undoing the first again: %v", err)
	}
}

func TestUndoneKinds(t *testing.T) {
	kind := "recipe.edit"
	for _, want := range []string{"undo:recipe.edit", "redo:recipe.edit", "undo:recipe.edit"} {
		if kind = undoing(kind); kind != want {
			t.Fatalf("got %s, want %s", kind, want)
		}
		if was, redo := Undone(kind); was != "recipe.edit" || redo != (want[0] == 'r') {
			t.Errorf("Undone(%s) = %s, %v", kind, was, redo)
		}
	}
	if was, redo := Undone("recipe.edit"); was != "" || redo {
		t.Errorf("Undone of an ordinary kind = %s, %v", was, redo)
	}
}

// The latest there is, is never ahead of the clock, nor of what was done.
func TestLatest(t *testing.T) {
	h := newHouse(t)
	now := t0
	h.Now = func() time.Time { return now }
	want := func(at time.Time) {
		t.Helper()
		if got, err := h.Latest(t.Context()); err != nil || !got.Equal(at) {
			t.Errorf("%v, %v, want %v", got, err, at)
		}
	}
	want(t0)
	do(t, h, `INSERT INTO shelves (name) VALUES ('Spices')`)
	now = t0.AddDate(1, 0, 0)
	want(t0)
	now = t0.Add(-time.Hour)
	want(now)
}

// What was done before a time can't be undone any more, but the history
// has it, and what was done since goes on as it was.
func TestForget(t *testing.T) {
	h := newHouse(t)
	ctx, now := t.Context(), t0
	h.Now = func() time.Time { return now }
	add := do(t, h, `INSERT INTO shelves (name) VALUES ('Spices')`, `INSERT INTO shelves (name) VALUES ('Oils')`)
	remove := do(t, h, `DELETE FROM shelves WHERE id = 1`)
	now = t0.Add(time.Hour)
	back, err := h.Undo(ctx, By{User: 1}, remove)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		before time.Time
		want   int
	}{{t0, 0}, {t0.Add(time.Hour), 2}, {t0.Add(time.Hour), 0}} {
		if n, err := h.Forget(ctx, c.before); n != c.want || err != nil {
			t.Errorf("forgot %d before %v (%v), want %d", n, c.before, err, c.want)
		}
	}
	if a, err := h.Action(ctx, add); !a.Forgotten || a.Subject != "the shelves" || err != nil {
		t.Errorf("%+v, %v", a, err)
	}
	if a, err := h.Action(ctx, back); a.Forgotten || err != nil {
		t.Errorf("%+v, %v", a, err)
	}
	if _, err := h.Undo(ctx, By{User: 1}, add); err != ErrForgotten {
		t.Errorf("undoing one forgotten: %v", err)
	}
	if _, err := h.Undo(ctx, By{User: 1}, remove); err != ErrUndone {
		t.Errorf("undoing one undone: %v", err)
	}
	if _, err := h.Undo(ctx, By{User: 1}, back); err != nil {
		t.Errorf("undoing the undo: %v", err)
	}
	if _, err := h.Undo(ctx, By{User: 1}, remove); err != ErrForgotten { // it stands again
		t.Errorf("undoing the other again: %v", err)
	}
}

// The next version comes after the highest there is or was given, also when
// that one was undone and the log forgot it.
func TestNext(t *testing.T) {
	h := newHouse(t)
	exec(t, h.DB, `CREATE TABLE labels (id INTEGER PRIMARY KEY AUTOINCREMENT, jar INTEGER NOT NULL, number INTEGER NOT NULL) STRICT`)
	tx, err := h.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(db.Audit(t.Context(), tx, "labels"), tx.Commit()); err != nil {
		t.Fatal(err)
	}
	next := func(jar int64, want int) int64 {
		t.Helper()
		id, err := h.Do(t.Context(), By{User: 1}, "label", "", func(a *Act) error {
			n, err := a.Next(t.Context(), "labels", "jar", jar)
			if n != want {
				t.Errorf("jar %d's next is %d, want %d", jar, n, want)
			}
			if err == nil {
				_, err = a.ExecContext(t.Context(), `INSERT INTO labels (jar, number) VALUES (?, ?)`, jar, n)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	next(1, 1)
	do(t, h, `INSERT INTO labels (jar, number) VALUES (1, 2), (2, 7)`)
	for _, id := range []int64{next(1, 3), next(1, 4)} {
		if _, err := h.Undo(t.Context(), By{User: 1}, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Forget(t.Context(), t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	next(1, 5)
	next(2, 8)
	next(3, 1)
}

func TestUndoRefusedWhenChanged(t *testing.T) {
	for name, tc := range map[string]struct {
		first, then string
	}{
		"edited since":      {`UPDATE jars SET label = 'a' WHERE id = 1`, `UPDATE jars SET label = 'b' WHERE id = 1`},
		"only its capitals": {`UPDATE jars SET label = 'a' WHERE id = 1`, `UPDATE jars SET label = 'A' WHERE id = 1`},
		"other column":      {`UPDATE jars SET label = 'a' WHERE id = 1`, `UPDATE jars SET litres = 9 WHERE id = 1`},
		"deleted since":     {`UPDATE jars SET label = 'a' WHERE id = 1`, `DELETE FROM jars WHERE id = 1`},
		"added then edited": {`INSERT INTO jars VALUES (5, 1, 'x', NULL)`, `UPDATE jars SET label = 'y' WHERE id = 5`},
		"built on":          {`INSERT INTO shelves (id, name) VALUES (5, 'New')`, `INSERT INTO jars VALUES (5, 5, 'x', NULL)`},
		"base gone":         {`DELETE FROM jars WHERE id = 1`, `DELETE FROM shelves WHERE id = 1`},
		"name taken":        {`UPDATE shelves SET name = 'Herbs' WHERE id = 1`, `INSERT INTO shelves (name) VALUES ('Spices')`},
		"id taken":          {`DELETE FROM jars WHERE id = 1`, `INSERT INTO jars VALUES (1, 1, 'x', NULL)`},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHouse(t)
			do(t, h, `INSERT INTO shelves (name) VALUES ('Spices')`, `INSERT INTO jars VALUES (1, 1, 'Paprika', 0.5)`)
			// Beside it, a change that could be undone on its own.
			id := do(t, h, `INSERT INTO shelves (id, name) VALUES (9, 'Beside')`, tc.first)
			do(t, h, tc.then)
			want := state(t, h)
			if got, err := h.Undo(t.Context(), By{User: 1}, id); err != ErrChanged {
				t.Errorf("got %d, %v", got, err)
			}
			if got := state(t, h); got != want {
				t.Errorf("a refused undo changed something:\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// A change someone undid no longer stands in an earlier one's way.
func TestUndoInTurn(t *testing.T) {
	h := newHouse(t)
	a := do(t, h, `INSERT INTO shelves (name) VALUES ('Spices')`)
	b := do(t, h, `UPDATE shelves SET name = 'Herbs'`)
	for _, id := range []int64{b, a} {
		if _, err := h.Undo(t.Context(), By{User: 1}, id); err != nil {
			t.Fatal(err)
		}
	}
	if s := state(t, h); s != "" {
		t.Errorf("left %s", s)
	}
}

func TestUndoThroughAssistant(t *testing.T) {
	h := newHouse(t)
	ctx := t.Context()
	add := func(by By, name string) int64 {
		return doBy(t, h, by, `INSERT INTO shelves (name) VALUES ('`+name+`')`)
	}
	alex, sam := By{User: 1, Grant: 1}, By{User: 2, Grant: 2}
	own, others, app := add(alex, "a"), add(sam, "b"), add(By{User: 1}, "c")
	for _, id := range []int64{others, app} {
		if _, err := h.Undo(ctx, alex, id); err != ErrNotFound {
			t.Errorf("an assistant undid %d: %v", id, err)
		}
	}
	if _, err := h.Undo(ctx, alex, own); err != nil {
		t.Errorf("its own: %v", err)
	}
	if _, err := h.Undo(ctx, By{User: 1}, others); err != nil {
		t.Errorf("a person, someone else's: %v", err)
	}
}

// The log outlives the columns it was written with.
func TestUndoAfterMigration(t *testing.T) {
	h := newHouse(t)
	ctx := t.Context()
	do(t, h, `INSERT INTO shelves (name) VALUES ('Spices')`, `INSERT INTO jars VALUES (1, 1, 'Paprika', 0.5)`)
	added := do(t, h, `INSERT INTO shelves (name) VALUES ('Oils')`, `INSERT INTO jars VALUES (2, 1, 'Mint', 0.5)`)
	edit := do(t, h, `UPDATE jars SET litres = 1 WHERE id = 1`)
	remove := do(t, h, `DELETE FROM jars WHERE id = 1`)
	reaudit := func(alter string) {
		tx, err := h.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		for _, q := range []string{`DROP TRIGGER audit_jars_insert`, `DROP TRIGGER audit_jars_update`, `DROP TRIGGER audit_jars_delete`, alter} {
			if _, err := tx.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		if err := db.Audit(context.Background(), tx, "jars"); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}

	reaudit(`ALTER TABLE jars ADD COLUMN lid TEXT DEFAULT 'tin'`)
	back, err := h.Undo(ctx, By{User: 1}, remove)
	if err != nil {
		t.Fatal(err)
	}
	var lid string
	if err := h.DB.QueryRow(`SELECT lid FROM jars WHERE id = 1`).Scan(&lid); err != nil || lid != "tin" {
		t.Errorf("a column added since: %q, %v", lid, err)
	}
	// Taking a row out would take what someone put in the new column with
	// it.
	lids := do(t, h, `UPDATE jars SET lid = 'glass' WHERE id = 2`)
	do(t, h, `UPDATE jars SET lid = 'cork' WHERE id = 1`)
	if _, err := h.Undo(ctx, By{User: 1}, added); err != ErrChanged {
		t.Errorf("undoing a row with a new lid: %v", err)
	}
	for _, id := range []int64{lids, added} {
		if _, err := h.Undo(ctx, By{User: 1}, id); err != nil {
			t.Errorf("undoing %d, once the lid is as it was: %v", id, err)
		}
	}
	do(t, h, `UPDATE jars SET lid = 'tin' WHERE id = 1`)
	reaudit(`ALTER TABLE jars DROP COLUMN litres`)
	for _, id := range []int64{edit, back} {
		if _, err := h.Undo(ctx, By{User: 1}, id); err != ErrChanged {
			t.Errorf("undoing %d without a column it wrote: %v", id, err)
		}
	}
}

// A column can have any name.
func TestUndoQuotedColumn(t *testing.T) {
	h := newHouse(t)
	exec(t, h.DB, `CREATE TABLE odd (id INTEGER PRIMARY KEY AUTOINCREMENT, "a""b'c" TEXT) STRICT`)
	tx, err := h.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(db.Audit(t.Context(), tx, "odd"), tx.Commit()); err != nil {
		t.Fatal(err)
	}
	add := do(t, h, `INSERT INTO odd VALUES (1, 'x')`)
	remove := do(t, h, `DELETE FROM odd`)
	if _, err := h.Undo(t.Context(), By{User: 1}, remove); err != nil {
		t.Fatal(err)
	}
	var got sql.NullString
	if err := h.DB.QueryRow(`SELECT "a""b'c" FROM odd`).Scan(&got); err != nil || got.String != "x" {
		t.Errorf("brought back as %v, %v", got, err)
	}
	if _, err := h.Undo(t.Context(), By{User: 1}, add); err != nil {
		t.Errorf("undoing the first: %v", err)
	}
}
