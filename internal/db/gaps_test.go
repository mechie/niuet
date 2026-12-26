package db

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

// snapshotOf snapshots a migrated database after the seed SQL and
// returns the snapshot's path.
func snapshotOf(t *testing.T, seed ...string) string {
	t.Helper()
	d, _ := migrated(t)
	for _, q := range seed {
		mustExec(t, d, q)
	}
	snap, err := Snapshot(t.Context(), d, t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestRestoreSignInCodes(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

	// A snapshot from before remote sign-in has no codes to expire.
	old := snapshotOf(t, `DROP TABLE oauth_codes`)
	if _, err := Restore(ctx, old, filepath.Join(t.TempDir(), "niuet.db"), false, now); err != nil {
		t.Errorf("restore without oauth_codes: %v", err)
	}

	// Codes that can't be expired fail the restore.
	stuck := snapshotOf(t,
		`INSERT INTO users (id, display_name, auth_subject) VALUES (1, 'Alex', 'alex@example.com')`,
		`INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES ('c1', 'Claude', '[]', '2026-10-24T11:00:00Z')`,
		`INSERT INTO oauth_codes (hash, client_id, user_id, redirect_uri, code_challenge, scope, resource, lifetime, expires_at)
			VALUES ('h', 'c1', 1, 'https://example.com/cb', 'x', 'household:read', 'https://example.ts.net/mcp', '1y', '2026-10-24T12:00:30Z')`,
		`CREATE TRIGGER keep_codes BEFORE UPDATE ON oauth_codes BEGIN SELECT RAISE(ABORT, 'codes kept'); END`)
	live := filepath.Join(t.TempDir(), "niuet.db")
	os.WriteFile(live, []byte("live"), 0o600)
	if aside, err := Restore(ctx, stuck, live, false, now); err == nil || !strings.Contains(err.Error(), "codes kept") || aside != "" {
		t.Errorf("restore with codes that can't expire: %q, %v", aside, err)
	}
	// And the database it would have replaced stays, alone.
	if b, err := os.ReadFile(live); err != nil || string(b) != "live" {
		t.Errorf("after a failed restore the database is %q, %v", b, err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(live)); len(entries) != 1 {
		t.Errorf("a failed restore left %d files", len(entries)-1)
	}
}

func TestSnapshotNames(t *testing.T) {
	t.Parallel()
	d, _ := migrated(t)
	now := time.Date(2026, 10, 24, 3, 30, 0, 0, time.UTC)

	// A temporary file is another process's claim on the name.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, SnapshotName(now)+".tmp"), []byte("partial"), 0o600)
	if p, err := Snapshot(t.Context(), d, dir, now); err != nil || p != filepath.Join(dir, SnapshotName(now.Add(time.Second))) {
		t.Errorf("beside one under way: %q, %v", p, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, SnapshotName(now)+".tmp")); err != nil || string(b) != "partial" {
		t.Errorf("the one under way: %q, %v", b, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("%d files, want the snapshot and the one under way", len(entries))
	}
	if p, err := Snapshot(t.Context(), d, filepath.Join(dir, "missing"), now); err == nil {
		t.Errorf("into a missing folder: %s", p)
	}

	// Several at once each write their own.
	dir = t.TempDir()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if p, err := Snapshot(t.Context(), d, dir, now); err != nil {
				t.Error(err)
			} else if err := Verify(t.Context(), p); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if snaps, err := ListSnapshots(dir, time.UTC); err != nil || len(snaps) != 8 {
		t.Errorf("%d snapshots, %v; want 8", len(snaps), err)
	}

	// A minute of names taken: the next second's is used, then none.
	dir = t.TempDir()
	for s := range 60 {
		os.WriteFile(filepath.Join(dir, SnapshotName(now.Add(time.Duration(s)*time.Second))), nil, 0o600)
	}
	if p, err := Snapshot(t.Context(), d, dir, now); err != nil || p != filepath.Join(dir, SnapshotName(now.Add(time.Minute))) {
		t.Errorf("60 seconds taken: %q, %v", p, err)
	}
	if p, err := Snapshot(t.Context(), d, dir, now); err == nil || !strings.Contains(err.Error(), SnapshotName(now)) {
		t.Errorf("61 seconds taken: wrote %q, %v", p, err)
	}
}

func TestPruneTmpAge(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	now := time.Date(2026, 10, 24, 3, 30, 0, 0, time.UTC)
	touch := func(name string, age time.Duration) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, nil, 0o600)
		os.Chtimes(p, now.Add(-age), now.Add(-age))
		return p
	}
	// A kept snapshot is never taken for a stale temporary file, however
	// old the file; a temporary file is stale at exactly a day.
	kept := touch(SnapshotName(now.AddDate(0, 0, -1)), 72*time.Hour)
	stale := touch(SnapshotName(now)+".tmp", staleTmpAge)
	fresh := touch(SnapshotName(now.Add(time.Second))+".tmp", staleTmpAge-time.Second)
	removed, err := Prune(dir, DefaultRetention, now)
	if err != nil || len(removed) != 1 || removed[0] != stale {
		t.Errorf("removed %v, %v; want %s", removed, err, stale)
	}
	for _, p := range []string{kept, fresh} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v", filepath.Base(p), err)
		}
	}
}

func TestMigrateEdges(t *testing.T) {
	t.Parallel()
	if _, err := LoadMigrations(fstest.MapFS{"0001_a.sql": {}, "0003_c.sql": {}}); err == nil || err.Error() != "migration 0003_c.sql: expected version 0002" {
		t.Errorf("gap: %v", err)
	}
	// Nothing pending: nothing is written, so a read-only database will do.
	_, path := migrated(t)
	ro, err := OpenReadOnly(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if applied, err := Migrate(t.Context(), ro, Migrations); applied != nil || err != nil {
		t.Errorf("up to date: %v, %v", applied, err)
	}
}

// Of two snapshots at 2:50 and 2:10 on the night the clock goes back, the
// second is the newer.
func TestSnapshotsAsClocksGoBack(t *testing.T) {
	t.Parallel()
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	at := time.Date(2026, 10, 25, 0, 50, 0, 0, time.UTC)
	for _, taken := range []time.Time{at, at.Add(20 * time.Minute)} {
		os.WriteFile(filepath.Join(dir, SnapshotName(taken.In(madrid))), nil, 0o600)
	}
	snaps, err := ListSnapshots(dir, madrid)
	if err != nil || len(snaps) != 2 || !snaps[0].Taken.Equal(at.Add(20*time.Minute)) || snaps[0].Taken.Location() != madrid {
		t.Errorf("newest first: %v, %v", snaps, err)
	}
}

// An empty blob isn't NULL.
func TestQueryEmptyBlob(t *testing.T) {
	t.Parallel()
	d, _ := openTest(t)
	res, err := Query(t.Context(), d, `SELECT x'', NULL`)
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := res.Rows[0][0].([]byte); !ok || b == nil || len(b) != 0 || res.Rows[0][1] != nil {
		t.Errorf("got %#v", res.Rows[0])
	}
}

// A query refused for its second statement leaves nothing open behind it.
func TestQueryRefusalCloses(t *testing.T) {
	t.Parallel()
	d, _ := openTest(t)
	for _, q := range []string{`SELECT 1; SELECT 2`, `SELECT 1; -- only a comment`} {
		QueryLimit(t.Context(), d, q, 0)
	}
	if err := d.Close(); err != nil {
		t.Errorf("close after the queries: %v", err)
	}
}

// Numbers given to versions before there was a count of them count too,
// those of undone versions included.
func TestMigrateVersionNumbers(t *testing.T) {
	t.Parallel()
	db, _ := openTest(t)
	before := fstest.MapFS{}
	all, err := LoadMigrations(Migrations)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range all[:8] {
		before[m.Name] = &fstest.MapFile{Data: []byte(m.SQL)}
	}
	if _, err := Migrate(t.Context(), db, before); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO actions (id, kind, subject, at) VALUES (1, 'k', '', '2026-01-01T00:00:00Z');
		INSERT INTO change_log (action_id, table_name, row_id, op, before, after) VALUES
			(1, 'cooking_recipes', 4, 'insert', NULL, '{"id":4}'),
			(1, 'cooking_revisions', 1, 'insert', NULL, '{"recipe_id":4,"number":9}'),
			(1, 'cooking_revisions', 2, 'insert', NULL, '{"recipe_id":4,"number":10}'),
			(1, 'cooking_revisions', 2, 'delete', '{"recipe_id":4,"number":10}', NULL),
			(1, 'notes_versions', 1, 'delete', '{"note_id":4,"number":2}', NULL)`)
	if _, err := Migrate(t.Context(), db, Migrations); err != nil {
		t.Fatal(err)
	}
	const q = `SELECT group_concat(table_name || ' ' || parent_id || ' ' || highest, ', ' ORDER BY table_name) FROM version_numbers`
	if got, want := scalar[string](t, db, q), "cooking_revisions 4 10, notes_versions 4 2"; got != want {
		t.Errorf("counted %s, want %s", got, want)
	}
}
