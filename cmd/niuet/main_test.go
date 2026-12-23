package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mechie/niuet/internal/db"
)

// testEnv points the config at temp folders and returns them.
func testEnv(t *testing.T) (dataDir, backupDir string) {
	t.Helper()
	dataDir, backupDir = t.TempDir(), t.TempDir()
	t.Setenv("NIUET_DATA_DIR", dataDir)
	t.Setenv("NIUET_BACKUP_DIR", backupDir)
	return dataDir, backupDir
}

func runCmd(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestLoadConfig(t *testing.T) {
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }
	c, err := loadConfig(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if want := (config{DataDir: "/data", BackupDir: "/backups", LogLevel: slog.LevelInfo}); c != want {
		t.Errorf("defaults: %+v", c)
	}
	env["NIUET_LOG_LEVEL"] = " debug "
	if c, err := loadConfig(getenv); err != nil || c.LogLevel != slog.LevelDebug {
		t.Errorf("debug: %v %v", c.LogLevel, err)
	}
	env["NIUET_LOG_LEVEL"] = "loud"
	if _, err := loadConfig(getenv); err == nil {
		t.Error("NIUET_LOG_LEVEL=loud accepted")
	}
}

// Help and version don't need a config, so a bad one doesn't hide them.
func TestHelpWithBadConfig(t *testing.T) {
	t.Setenv("NIUET_LOG_LEVEL", "loud")
	if code, _, _ := runCmd(t, "migrate"); code != 2 {
		t.Fatalf("bad config accepted: exit %d", code)
	}
	if code, out, _ := runCmd(t, "version"); code != 0 || strings.TrimSpace(out) != version {
		t.Errorf("version: exit %d, %q", code, out)
	}
	if code, out, _ := runCmd(t, "help"); code != 0 || out != usage {
		t.Errorf("help: exit %d, %q", code, out)
	}
}

func TestMigrateSnapshotSQL(t *testing.T) {
	dataDir, backupDir := testEnv(t)

	if code, _, errOut := runCmd(t, "snapshot"); code == 0 {
		t.Error("snapshot of a missing database succeeded")
	} else if _, err := os.Stat(filepath.Join(dataDir, "niuet.db")); err == nil {
		t.Errorf("snapshot created the database (%s)", errOut)
	}

	// Asking for help, or a mistake, runs nothing.
	for _, args := range [][]string{{"migrate", "-h"}, {"migrate", "now"}, {"migrate", "-force"}, {"snapshot", "-h"}, {"snapshot", "x"}} {
		if code, out, errOut := runCmd(t, args...); code != 2 || out != "" || !strings.Contains(errOut, "usage: niuet "+args[0]) {
			t.Errorf("%v: %d %q %q", args, code, out, errOut)
		}
		if _, err := os.Stat(filepath.Join(dataDir, "niuet.db")); err == nil {
			t.Fatalf("%v created the database", args)
		}
	}

	code, out, errOut := runCmd(t, "migrate")
	if code != 0 || out != "applied 0001_init.sql\n" {
		t.Fatalf("migrate: %d %q %q", code, out, errOut)
	}
	// A new database is not snapshotted before its first migration.
	if snaps, _ := db.ListSnapshots(backupDir, time.Local); len(snaps) != 0 {
		t.Errorf("%d snapshots after first migrate", len(snaps))
	}
	if _, out, _ := runCmd(t, "migrate"); !strings.Contains(out, "up to date") {
		t.Errorf("second migrate: %q", out)
	}

	code, out, errOut = runCmd(t, "snapshot")
	if code != 0 {
		t.Fatalf("snapshot: %d %q", code, errOut)
	}
	snap := strings.TrimSpace(out)
	if filepath.Dir(snap) != backupDir {
		t.Errorf("snapshot at %q", snap)
	}

	code, out, errOut = runCmd(t, "sql", "SELECT version, name FROM schema_migrations WHERE version = 1")
	if code != 0 || !strings.Contains(out, "0001_init.sql") || !strings.Contains(out, "(1 rows)") {
		t.Errorf("sql: %d %q %q", code, out, errOut)
	}
	code, out, _ = runCmd(t, "sql", "-json", "-db", snap, "SELECT version FROM schema_migrations WHERE version = 1")
	var rows []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &rows) != nil || len(rows) != 1 || rows[0]["version"] != 1.0 {
		t.Errorf("sql -json on snapshot: %d %q", code, out)
	}
	if code, _, errOut := runCmd(t, "sql", "DELETE FROM schema_migrations"); code != 1 || !strings.Contains(errOut, "niuet:") {
		t.Errorf("write allowed: %d %q", code, errOut)
	}
	if code, _, _ := runCmd(t, "sql"); code != 2 {
		t.Errorf("sql without a query: %d", code)
	}
}

// An update that fails leaves no snapshot, however often it's tried; one
// that works, if only in part, leaves the snapshot to go back to.
func TestMigrateSnapshots(t *testing.T) {
	_, backupDir := testEnv(t)
	if code, _, errOut := runCmd(t, "migrate"); code != 0 {
		t.Fatal(errOut)
	}
	real := db.Migrations
	t.Cleanup(func() { db.Migrations = real })
	next := fstest.MapFS{}
	names, err := fs.Glob(real, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		b, err := fs.ReadFile(real, name)
		if err != nil {
			t.Fatal(err)
		}
		next[name] = &fstest.MapFile{Data: b}
	}
	db.Migrations = next
	update := fmt.Sprintf("%04d_update.sql", len(names)+1)

	next[update] = &fstest.MapFile{Data: []byte("CREATE TABLE broken(")}
	if code, _, _ := runCmd(t, "migrate"); code != 1 {
		t.Errorf("a broken update: %d", code)
	}
	if snaps, err := db.ListSnapshots(backupDir, time.UTC); err != nil || len(snaps) != 0 {
		t.Errorf("a failed update left %v (%v)", snaps, err)
	}
	next[update] = &fstest.MapFile{Data: []byte("CREATE TABLE fine(x)")}
	if code, _, errOut := runCmd(t, "migrate"); code != 0 {
		t.Errorf("an update: %d %s", code, errOut)
	}
	if snaps, err := db.ListSnapshots(backupDir, time.UTC); err != nil || len(snaps) != 1 || !snaps[0].BeforeUpdate {
		t.Errorf("an update left %v (%v)", snaps, err)
	}
	next[fmt.Sprintf("%04d_part.sql", len(names)+2)] = &fstest.MapFile{Data: []byte("CREATE TABLE part(x)")}
	next[fmt.Sprintf("%04d_rest.sql", len(names)+3)] = &fstest.MapFile{Data: []byte("CREATE TABLE broken(")}
	if code, _, _ := runCmd(t, "migrate"); code != 1 {
		t.Errorf("an update that stops halfway: %d", code)
	}
	if snaps, err := db.ListSnapshots(backupDir, time.UTC); err != nil || len(snaps) != 2 {
		t.Errorf("an update that stopped halfway left %v (%v)", snaps, err)
	}
}

func TestRestoreCmd(t *testing.T) {
	dataDir, _ := testEnv(t)
	if code, _, errOut := runCmd(t, "migrate"); code != 0 {
		t.Fatal(errOut)
	}
	_, out, _ := runCmd(t, "snapshot")
	snap := filepath.Base(strings.TrimSpace(out))

	code, out, errOut := runCmd(t, "restore", snap)
	if code != 0 || !strings.Contains(out, "previous database moved to "+filepath.Join(dataDir, "replaced-")) {
		t.Fatalf("restore: %d %q %q", code, out, errOut)
	}
	if code, out, _ := runCmd(t, "sql", "SELECT count(*) AS n FROM schema_migrations"); code != 0 || !strings.Contains(out, "1") {
		t.Errorf("restored database: %d %q", code, out)
	}
	if code, _, _ := runCmd(t, "restore", "niuet-19990101-000000.sqlite3"); code != 1 {
		t.Errorf("missing snapshot: %d", code)
	}
}

func TestWriteTable(t *testing.T) {
	var b bytes.Buffer
	writeTable(&b, &db.Result{
		Columns: []string{"id", "title", "score", "cover", "no\tt\nes"},
		Rows: [][]any{
			{int64(1), "Lentils", 8.5, []byte{0xca, 0xfe}, nil},
			{int64(22), "two\nlines\tand tab", nil, nil, "x"},
		},
	})
	want := "id  title                score  cover    no\\tt\\nes\n" +
		"1   Lentils              8.5    x'cafe'  NULL\n" +
		`22  two\nlines\tand tab  NULL   NULL     x` + "\n" +
		"(2 rows)\n"
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

func TestWriteJSON(t *testing.T) {
	var b bytes.Buffer
	writeJSON(&b, &db.Result{
		Columns: []string{"z", "a"},
		Rows:    [][]any{{int64(1), "x"}, {nil, []byte("hi")}},
	})
	want := "[\n  {\"z\": 1, \"a\": \"x\"},\n  {\"z\": null, \"a\": \"aGk=\"}\n]\n"
	if b.String() != want {
		t.Errorf("got %q", b.String())
	}
	b.Reset()
	if err := writeJSON(&b, &db.Result{Columns: []string{"a", "b", "a"}, Rows: [][]any{{int64(1), nil, int64(2)}}}); err == nil || !strings.Contains(err.Error(), `"a"`) || b.Len() > 0 {
		t.Errorf("two columns of one name: %v, %q", err, b.String())
	}
	writeJSON(&b, &db.Result{Columns: []string{"a"}})
	if b.String() != "[]\n" {
		t.Errorf("empty: %q", b.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	if code, _, _ := runCmd(t, "frobnicate"); code != 2 {
		t.Errorf("got %d", code)
	}
	if code, _, _ := runCmd(t); code != 2 {
		t.Errorf("no args: %d", code)
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left") }

func TestRunFailedWrite(t *testing.T) {
	for _, cmd := range []string{"version", "help"} {
		var stderr strings.Builder
		if got := run(context.Background(), []string{cmd}, fullDisk{}, &stderr); got != 1 {
			t.Errorf("%s: status = %d, want 1", cmd, got)
		}
		if want := "niuet: no space left\n"; stderr.String() != want {
			t.Errorf("%s: stderr = %q, want %q", cmd, stderr.String(), want)
		}
	}
}

// A command whose output is lost did what it did, but says so.
func TestRunLosesOutput(t *testing.T) {
	_, backupDir := testEnv(t)
	lost := func(want string, args ...string) {
		t.Helper()
		var stderr strings.Builder
		if got := run(t.Context(), args, fullDisk{}, &stderr); got != 1 || !strings.Contains(stderr.String(), want) || strings.Count(stderr.String(), "no space left") != 1 {
			t.Errorf("%v: status %d, stderr %q", args, got, stderr.String())
		}
	}
	const written = "what it did couldn't be written: no space left"
	lost(written, "migrate")
	lost(written, "migrate") // up to date
	lost(written, "snapshot")
	snaps, err := db.ListSnapshots(backupDir, time.UTC)
	if err != nil || len(snaps) != 1 {
		t.Fatal(snaps, err)
	}
	lost("niuet: no space left", "sql", "SELECT 1")
	lost(written, "restore", filepath.Base(snaps[0].Path))
}
