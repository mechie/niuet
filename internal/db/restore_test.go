package db

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRestore(t *testing.T) {
	ctx := t.Context()
	live, path := migrated(t)
	mustExec(t, live, `CREATE TABLE t(x)`)
	mustExec(t, live, `INSERT INTO t VALUES ('before')`)
	// A sign-in code still unredeemed when the snapshot is taken.
	mustExec(t, live, `INSERT INTO users (id, display_name, auth_subject) VALUES (1, 'Alex', 'alex@example.com')`)
	mustExec(t, live, `INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES ('c1', 'Claude', '[]', '2026-10-24T11:00:00Z')`)
	mustExec(t, live, `INSERT INTO oauth_codes (hash, client_id, user_id, redirect_uri, code_challenge, scope, resource, lifetime, expires_at)
		VALUES ('h', 'c1', 1, 'https://claude.ai/api/mcp/auth_callback', 'x', 'household:read library:write', 'https://niuet-mcp.example.ts.net/mcp', '1y', '2026-10-24T12:00:30Z')`)
	snap, err := Snapshot(ctx, live, t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, live, `UPDATE t SET x = 'after'`)

	// While the app has the database open, -wal/-shm exist.
	if _, err := Restore(ctx, snap, path, false, time.Now()); !errors.Is(err, ErrInUse) {
		t.Fatalf("restore over an open database: %v", err)
	}
	live.Close()
	// Reading it with the app stopped leaves -wal and -shm files, which
	// don't mean it's in use.
	ro, err := OpenReadOnly(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if got := scalar[string](t, ro, `SELECT x FROM t`); got != "after" {
		t.Errorf("live database has %q", got)
	}
	ro.Close()
	if _, err := os.Stat(path + "-shm"); err != nil {
		t.Fatalf("reading the database left no -shm, so this tests nothing: %v", err)
	}

	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	aside, err := Restore(ctx, snap, path, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(filepath.Dir(path), "replaced-20261024-120000Z"); aside != want {
		t.Errorf("aside %s, want %s", aside, want)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{"niuet.db", "replaced-20261024-120000Z"}; !slices.Equal(names, want) {
		t.Errorf("the restore left %v, want %v", names, want)
	}
	old, err := OpenReadOnly(ctx, filepath.Join(aside, "niuet.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if got := scalar[string](t, old, `SELECT x FROM t`); got != "after" {
		t.Errorf("replaced database has %q", got)
	}

	restored, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if got := scalar[string](t, restored, `SELECT x FROM t`); got != "before" {
		t.Errorf("restored database has %q", got)
	}
	if got := scalar[string](t, restored, `PRAGMA journal_mode`); got != "wal" {
		t.Errorf("restored journal_mode=%s", got)
	}
	// Its codes expire at once: one exchanged since would work again.
	if got := scalar[string](t, restored, `SELECT expires_at FROM oauth_codes`); got != Time(now) {
		t.Errorf("restored code expires at %s, want %s", got, Time(now))
	}
}

// A restore leaves the copy another one is preparing alone.
func TestRestoreTwice(t *testing.T) {
	live, path := migrated(t)
	snap, err := Snapshot(t.Context(), live, t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	live.Close()
	others := path + ".restore.tmp"
	if err := os.WriteFile(others, []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	if aside, err := Restore(t.Context(), snap, path, false, time.Now()); aside != "" || err == nil || !strings.Contains(err.Error(), others) {
		t.Errorf("a second restore: %q, %v", aside, err)
	}
	if got, err := os.ReadFile(others); string(got) != "theirs" {
		t.Errorf("the other's copy has %q (%v)", got, err)
	}
	if err := os.Remove(others); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(t.Context(), snap, path, false, time.Now()); err != nil {
		t.Error(err)
	}
}

// A copy that fails leaves nothing behind.
func TestCopyDBFails(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "src"), filepath.Join(t.TempDir(), "copy")
	if err := os.WriteFile(src, []byte(strings.Repeat("not a database", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyDB(t.Context(), src, dst); err == nil {
		t.Error("copied what isn't a database")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("it left what it had copied")
	}
}

// An app that started while the copy was being made keeps its database.
func TestRestoreAppStarted(t *testing.T) {
	live, path := migrated(t)
	mustExec(t, live, `CREATE TABLE t(x)`)
	tmp := path + ".restore.tmp"
	if err := os.WriteFile(tmp, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if aside, err := moveIn(t.Context(), tmp, path, false, time.Now()); aside != "" || !errors.Is(err, ErrInUse) {
		t.Errorf("moved over an open database: %q, %v", aside, err)
	}
}

// What can't take the database's place leaves it there, with what its -wal
// holds.
func TestRestoreMovesBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "niuet.db")
	for _, ext := range []string{"", "-wal"} {
		if err := os.WriteFile(path+ext, []byte("theirs"+ext), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	aside, err := moveIn(t.Context(), path+".restore.tmp", path, true, time.Now())
	if aside != "" || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("put a copy that isn't there in place: %q, %v", aside, err)
	}
	for _, ext := range []string{"", "-wal"} {
		if got, err := os.ReadFile(path + ext); string(got) != "theirs"+ext {
			t.Errorf("%s is %q, %v", path+ext, got, err)
		}
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 2 {
		t.Errorf("left %v", left)
	}
}

func TestRestoreRefusesBadSnapshot(t *testing.T) {
	_, path := migrated(t)
	bad := filepath.Join(t.TempDir(), "bad.sqlite3")
	os.WriteFile(bad, []byte("not a database"), 0o644)
	if _, err := Restore(t.Context(), bad, path, true, time.Now()); err == nil {
		t.Fatal("restored a bad snapshot")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if e.IsDir() {
			t.Errorf("moved files aside for a bad snapshot: %s", e.Name())
		}
	}
}

// After a crash the last writes are only in -wal: the database set aside
// has them.
func TestRestoreAfterCrash(t *testing.T) {
	ctx := t.Context()
	live, path := migrated(t)
	snap, err := Snapshot(ctx, live, t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, live, `CREATE TABLE late(x)`)
	crashed := filepath.Join(t.TempDir(), "niuet.db")
	for _, ext := range []string{"", "-wal"} {
		b, err := os.ReadFile(path + ext)
		if err == nil {
			err = os.WriteFile(crashed+ext, b, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	aside, err := Restore(ctx, snap, crashed, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	old, err := OpenReadOnly(ctx, filepath.Join(aside, "niuet.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if n := scalar[int](t, old, `SELECT count(*) FROM sqlite_schema WHERE name = 'late'`); n != 1 {
		t.Error("the database set aside lost what was only in -wal")
	}
	old.Close()

	// Changing one's mind brings that back too: it goes in the copy.
	kept := filepath.Join(t.TempDir(), "niuet.db")
	for _, ext := range []string{"", "-wal"} {
		b, err := os.ReadFile(path + ext)
		if err == nil {
			err = os.WriteFile(kept+ext, b, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Restore(ctx, kept, crashed, false, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	back, err := OpenReadOnly(ctx, crashed)
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	if n := scalar[int](t, back, `SELECT count(*) FROM sqlite_schema WHERE name = 'late'`); n != 1 {
		t.Error("restoring a database lost what was only in its -wal")
	}
}

// A database that doesn't open can't be asked: it's replaced by force only.
func TestRestoreOverBroken(t *testing.T) {
	ctx := t.Context()
	live, _ := migrated(t)
	snap, err := Snapshot(ctx, live, t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "niuet.db")
	for _, ext := range []string{"", "-wal"} {
		if err := os.WriteFile(path+ext, []byte("not a database"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Restore(ctx, snap, path, false, time.Now()); err == nil || errors.Is(err, ErrInUse) || !strings.Contains(err.Error(), "-force") {
		t.Errorf("restore over a broken database: %v", err)
	}
	aside, err := Restore(ctx, snap, path, true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(aside, "niuet.db")); err != nil || string(b) != "not a database" {
		t.Errorf("set aside %q, %v", b, err)
	}
}

func TestRestoreIntoEmpty(t *testing.T) {
	live, _ := migrated(t)
	snap, err := Snapshot(t.Context(), live, t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "niuet.db")
	aside, err := Restore(t.Context(), snap, path, false, time.Now())
	if err != nil || aside != "" {
		t.Errorf("aside %q, err %v", aside, err)
	}
}

// A restore killed between its two moves leaves the database in the folder
// it moves it into, and a new one mustn't be started in its place.
func TestMovedAside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "niuet.db")
	put := func(name ...string) string {
		t.Helper()
		p := filepath.Join(append([]string{dir}, name...)...)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
		return filepath.Dir(p)
	}
	moved := func(what, aside string) {
		t.Helper()
		err := MovedAside(path)
		if (err != nil) != (aside != "") || err != nil && !strings.Contains(err.Error(), "into "+aside+":") || err != nil && !strings.Contains(err.Error(), "delete "+path+".restore.tmp and") {
			t.Errorf("%s: %v, want it to name %q", what, err, aside)
		}
	}
	moved("a new house", "")
	put("replaced-20261024-130000Z", "niuet.db-wal")
	put("backups", "niuet.db")
	put("replaced-notes")
	moved("no database in any", "")
	blind := put("replaced-20261021-120000Z", "niuet.db")
	if err := os.Chmod(blind, 0); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() != 0 { // who can look anywhere
		if err := MovedAside(path); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("a folder that can't be looked into: %v", err)
		}
	}
	if err := os.Chmod(blind, 0o700); err != nil { // #nosec G302 -- a folder
		t.Fatal(err)
	}
	moved("one replaced", put("replaced-20261022-120000Z", "niuet.db"))
	moved("two replaced", put("replaced-20261023-120000Z", "niuet.db"))
	put("niuet.db")
	moved("restored", "")
	if err := MovedAside(filepath.Join(dir, "none", "niuet.db")); err == nil {
		t.Error("a folder that can't be read passes for one without a database")
	}
}
