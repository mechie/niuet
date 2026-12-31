package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/sections"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/web/webtest"
)

// testEnv points the config at temp folders and returns them.
func testEnv(t *testing.T) (dataDir, backupDir string) {
	t.Helper()
	dataDir, backupDir = t.TempDir(), t.TempDir()
	t.Setenv("NIUET_DATA_DIR", dataDir)
	t.Setenv("NIUET_BACKUP_DIR", backupDir)
	t.Setenv("TMPDIR", os.TempDir()) // or serve sets it, for later tests too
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
	if want := (config{DataDir: "/data", BackupDir: "/backups", Addr: "127.0.0.1:8080", SnapshotHour: 3, SnapshotMin: 30, LogLevel: slog.LevelInfo,
		UndoDays: 180, HealthBackupAge: 36 * time.Hour, HealthMinFree: 256 << 20}); !reflect.DeepEqual(c, want) {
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
	for key, values := range map[string]map[string]bool{
		"NIUET_SNAPSHOT_TIME":       {"04:15": true, "4am": false},
		"NIUET_UNDO_DAYS":           {"0": true, "1": true, "36500": true, "36501": false, "-1": false, "x": false},
		"NIUET_HEALTH_BACKUP_HOURS": {"0": true, "8760": true, "-1": false, "x": false},
		"NIUET_HEALTH_MIN_FREE_MB":  {"0": true, "1024": true, "-1": false, "x": false},
		"NIUET_ADDR":                {"[::1]:80": true, "8080": false, "[::1]:0": false, "[::1]:": false, "[::1]:00": false, "[::1]:http": true, "[::1]:65535": true, "[::1]:65536": false, "[::1]:9223372036854775808": false, "[::1]:-1": false},
	} {
		for v, ok := range values {
			env = map[string]string{key: v}
			if _, err := loadConfig(getenv); (err == nil) != ok {
				t.Errorf("%s=%s: %v", key, v, err)
			}
		}
	}
	env = map[string]string{"NIUET_ALLOWED_LOGINS": " alex@example.com ,, sam@github", "NIUET_HEALTH_BACKUP_HOURS": "2", "NIUET_HEALTH_MIN_FREE_MB": "3", "NIUET_SNAPSHOT_TIME": "04:15"}
	c, err = loadConfig(getenv)
	if err != nil || !slices.Equal(c.AllowedLogins, []string{"alex@example.com", "sam@github"}) || c.HealthBackupAge != 2*time.Hour || c.HealthMinFree != 3<<20 ||
		c.SnapshotHour != 4 || c.SnapshotMin != 15 {
		t.Errorf("%+v %v", c, err)
	}
}

func TestLoadConfigMCP(t *testing.T) {
	good := map[string]string{
		"NIUET_MCP_ADDR": "unix:/run/niuet-mcp/mcp.sock", "NIUET_MCP_URL": "https://niuet-mcp.example.ts.net", "NIUET_APP_URL": "https://niuet.example.ts.net/",
	}
	load := func(set ...string) (config, error) {
		env := maps.Clone(good)
		for i := 0; i < len(set); i += 2 {
			env[set[i]] = set[i+1]
		}
		return loadConfig(func(k string) string { return env[k] })
	}
	c, err := load()
	if err != nil || c.MCPAddr != good["NIUET_MCP_ADDR"] || c.MCPURL != good["NIUET_MCP_URL"] || c.AppURL != "https://niuet.example.ts.net" ||
		!slices.Equal(c.MCPRedirectURIs, []string{"https://claude.ai/api/mcp/auth_callback"}) {
		t.Errorf("%+v %v", c, err)
	}
	if c, err := load("NIUET_MCP_REDIRECT_URIS", "https://a.example/x, https://b.example/y"); err != nil || len(c.MCPRedirectURIs) != 2 {
		t.Errorf("%v %v", c.MCPRedirectURIs, err)
	}
	for _, bad := range [][]string{
		{"NIUET_MCP_URL", ""}, {"NIUET_APP_URL", ""}, {"NIUET_MCP_ADDR", "unix:mcp.sock"}, {"NIUET_MCP_ADDR", "8081"}, {"NIUET_MCP_ADDR", "[::1]:9223372036854775808"},
		{"NIUET_ADDR", "unix:/run/niuet-mcp/mcp.sock"},
		// One address, written two ways.
		{"NIUET_ADDR", "unix:/run//niuet-mcp/mcp.sock"},
		{"NIUET_ADDR", "[::1]:8080", "NIUET_MCP_ADDR", "[0:0:0:0:0:0:0:1]:8080"},
		{"NIUET_ADDR", "127.0.0.1:8080", "NIUET_MCP_ADDR", "[::ffff:127.0.0.1]:8080"},
		{"NIUET_ADDR", "127.0.0.1:80", "NIUET_MCP_ADDR", "127.0.0.1:http"},
		{"NIUET_ADDR", ":8080", "NIUET_MCP_ADDR", "[::]:8080", "NIUET_INSECURE_TCP", "1"},
		{"NIUET_ADDR", "0.0.0.0:8080", "NIUET_MCP_ADDR", ":8080", "NIUET_INSECURE_TCP", "1"},
		{"NIUET_ADDR", "127.0.0.1:8080", "NIUET_MCP_ADDR", "127.0.0.1:08080"},
	} {
		if _, err := load(bad...); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	for _, other := range []string{"[::1]:8081", "127.0.0.1:8080"} {
		if _, err := load("NIUET_ADDR", "[::1]:8080", "NIUET_MCP_ADDR", other); err != nil {
			t.Errorf("another address refused: %v", err)
		}
	}
	// Off, the rest doesn't matter.
	if c, err := load("NIUET_MCP_ADDR", "", "NIUET_MCP_URL", ""); err != nil || c.MCPAddr != "" {
		t.Errorf("%+v %v", c, err)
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
	for _, args := range [][]string{{"serve", "-h"}, {"healthcheck", "-h"}, {"migrate", "-h"}, {"migrate", "now"}, {"migrate", "-force"}, {"snapshot", "-h"}, {"snapshot", "x"}} {
		if code, out, errOut := runCmd(t, args...); code != 2 || out != "" || !strings.Contains(errOut, "usage: niuet "+args[0]) {
			t.Errorf("%v: %d %q %q", args, code, out, errOut)
		}
		if _, err := os.Stat(filepath.Join(dataDir, "niuet.db")); err == nil {
			t.Fatalf("%v created the database", args)
		}
	}

	code, out, errOut := runCmd(t, "migrate")
	names, err := fs.Glob(db.Migrations, "*.sql")
	if want := "applied " + strings.Join(names, "\napplied ") + "\n"; err != nil || code != 0 || out != want {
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
	dataDir, backupDir := testEnv(t)
	if code, _, errOut := runCmd(t, "migrate"); code != 0 {
		t.Fatal(errOut)
	}
	const photo = "abcdefghijklmnopqrstuvwxyz.jpg"
	if err := os.Mkdir(filepath.Join(dataDir, "photos"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "photos", photo), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, out, _ := runCmd(t, "snapshot")
	snap, copied, _ := strings.Cut(out, "\n")
	snap = filepath.Base(snap)
	if copied != "copied 1 photo files to "+filepath.Join(backupDir, "photos")+"\n" {
		t.Errorf("snapshot: %q", out)
	}
	if err := os.Remove(filepath.Join(dataDir, "photos", photo)); err != nil {
		t.Fatal(err)
	}

	newer := filepath.Join(dataDir, "photos", strings.Repeat("b", 26)+".jpg")
	old := time.Now().AddDate(0, 0, -9)
	if err := errors.Join(os.WriteFile(newer, nil, 0o600), os.Chtimes(newer, old, old)); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runCmd(t, "restore", snap)
	if fi, err := os.Stat(newer); err != nil || time.Since(fi.ModTime()) > time.Hour {
		t.Errorf("a photo only the previous database names would be deleted at once (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "photos", photo)); err != nil {
		t.Errorf("the photo isn't back: %v", err)
	}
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

// Nothing starts an empty house where a restore was cut short.
func TestRestoreCutShort(t *testing.T) {
	dataDir, _ := testEnv(t)
	if code, _, errOut := runCmd(t, "migrate"); code != 0 {
		t.Fatal(errOut)
	}
	path, aside := filepath.Join(dataDir, "niuet.db"), filepath.Join(dataDir, "replaced-20261024-120000Z")
	if err := errors.Join(os.Mkdir(aside, 0o700), os.Rename(path, filepath.Join(aside, "niuet.db"))); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"migrate", "serve"} {
		if code, _, errOut := runCmd(t, cmd); code != 1 || !strings.Contains(errOut, aside) {
			t.Errorf("%s: exit %d, %q", cmd, code, errOut)
		}
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("%s made a new database", cmd)
		}
	}
}

// A restored database that names photos no folder has says so.
func TestRestoreLacksPhotos(t *testing.T) {
	restoreLacking(t, func(_, _ string) {}, "neither in ")
}

// Nor does it say that the backup lacks what couldn't be copied.
func TestRestoreCantCopyPhotos(t *testing.T) {
	restoreLacking(t, func(dataDir, backupDir string) {
		inBackup := filepath.Join(backupDir, "photos")
		if err := os.MkdirAll(inBackup, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(inBackup, "abcdefghijklmnopqrstuvwxyz.jpg"), []byte("a photo"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dataDir, "elsewhere"), filepath.Join(dataDir, "photos")); err != nil {
			t.Fatal(err)
		}
	}, "not in ")
}

// restoreLacking restores a database with one photo, after before, and
// checks that it says how the photo's files are nowhere.
func restoreLacking(t *testing.T, before func(dataDir, backupDir string), nowhere string) {
	t.Helper()
	dataDir, backupDir := testEnv(t)
	if code, _, errOut := runCmd(t, "migrate"); code != 0 {
		t.Fatal(errOut)
	}
	d, err := db.Open(t.Context(), filepath.Join(dataDir, "niuet.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (&house.House{DB: d}).Do(t.Context(), house.By{}, "test", "", func(a *house.Act) error {
		_, err := a.Exec(`INSERT INTO cooking_recipes (id, title, status) VALUES (1, 'Stew', 'keeper');
			INSERT INTO cooking_photos (recipe_id, file, width, height, created_at) VALUES (1, 'abcdefghijklmnopqrstuvwxyz.jpg', 9, 9, '2026-03-01T10:00:00Z')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	_, snap, _ := runCmd(t, "snapshot")
	before(dataDir, backupDir)
	code, out, errOut := runCmd(t, "restore", filepath.Base(strings.TrimSpace(snap)))
	if code != 1 || !strings.Contains(out, "\nrestored ") || !strings.HasSuffix(out, "\nmissing abcdefghijklmnopqrstuvwxyz.jpg\nmissing abcdefghijklmnopqrstuvwxyz-t.jpg\n") ||
		!strings.Contains(errOut, "the database is restored, but 2 photo files it names are "+nowhere) {
		t.Errorf("restore: %d %q %q", code, out, errOut)
	}
}

func TestExportCmd(t *testing.T) {
	dataDir, _ := testEnv(t)
	name := filepath.Join(t.TempDir(), "all.zip")
	if code, _, _ := runCmd(t, "export", "-o", name); code != 1 {
		t.Errorf("exported a missing database: %d", code)
	}
	if _, err := os.Stat(name); err == nil {
		t.Error("it left a file")
	}
	if code, _, errOut := runCmd(t, "migrate"); code != 0 {
		t.Fatal(errOut)
	}
	if code, out, errOut := runCmd(t, "export", "x"); code != 2 || out != "" || !strings.Contains(errOut, "usage: niuet export") {
		t.Errorf("%d %q %q", code, out, errOut)
	}
	if code, out, errOut := runCmd(t, "export", "-o", name); code != 0 || out != name+"\n" {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	written, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	code, out, _ := runCmd(t, "export")
	for _, b := range []string{string(written), out} {
		z, err := zip.NewReader(strings.NewReader(b), int64(len(b)))
		if err != nil || code != 0 {
			t.Fatalf("%d, %v", code, err)
		}
		if text, err := fs.ReadFile(z, "kitchen.md"); err != nil || len(text) == 0 {
			t.Errorf("kitchen.md: %q, %v", text, err)
		}
	}
	// It never writes over a file, and one it couldn't finish goes.
	if code, _, _ := runCmd(t, "export", "-o", name); code != 1 {
		t.Errorf("wrote over a file: %d", code)
	}
	if now, err := os.ReadFile(name); err != nil || !bytes.Equal(now, written) {
		t.Errorf("the file that was there isn't as it was: %v", err)
	}
	d, err := db.Open(t.Context(), filepath.Join(dataDir, "niuet.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DROP TABLE lists_items`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	broken := filepath.Join(t.TempDir(), "broken.zip")
	if code, _, _ := runCmd(t, "export", "-o", broken); code != 1 {
		t.Errorf("exported without a table: %d", code)
	}
	if _, err := os.Stat(broken); err == nil {
		t.Error("it left half a file")
	}
}

func TestImportCmd(t *testing.T) {
	testEnv(t)
	file := filepath.Join(t.TempDir(), "recipes.json")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"recipes": [{"title": "Rice", "versions": [{}]}]}`)
	is := func(code int, out, errOut string, args ...string) {
		t.Helper()
		gotCode, gotOut, gotErr := runCmd(t, append([]string{"import"}, args...)...)
		if gotCode != code || gotOut != out || !strings.Contains(gotErr, errOut) || errOut == "" && gotErr != "" {
			t.Errorf("import %v: %d %q %q", args, gotCode, gotOut, gotErr)
		}
	}
	is(1, "", "no such file", file) // no database
	if code, _, errOut := runCmd(t, "migrate"); code != 0 {
		t.Fatal(errOut)
	}
	is(2, "", "usage: niuet import")
	is(2, "", "usage: niuet import", file, file)
	is(1, "", "no such file", file+"x")
	const did = "R1 Rice (queued): 1 version, 0 cooks, 0 notes\n"
	is(0, did+"nothing was changed: without -check it will be\n", "", "-check", file)
	is(0, did, "", file)
	is(1, "", "niuet: nothing was imported: recipe 1 (Rice): there's already R1 Rice\n", file)
	write(`{"recipes": [{"title": "Beans", "status": "eaten", "versions": [{}]}]}`)
	is(1, "", "recipe 1 (Beans): Pick one of the options. (status)", file)
	write(`{"kitchen": {}}`)
	is(0, "nothing to change: it was already so\n", "", file)
	is(0, "nothing to change: it was already so\n", "", "-check", file)

	write(`{"recipes": [{"title": "Peas", "versions": [{}]}]}`)
	var stderr strings.Builder
	if code := run(t.Context(), []string{"import", file}, fullDisk{}, &stderr); code != 1 || !strings.Contains(stderr.String(), "it was imported, but") {
		t.Errorf("a report nobody got: %d %q", code, &stderr)
	}
	is(1, "", "there's already R2 Peas", file)
	write(`{"kitchen": {}}`)

	// - is standard input.
	stdin := os.Stdin
	defer func() { os.Stdin = stdin }()
	var err error
	if os.Stdin, err = os.Open(file); err != nil {
		t.Fatal(err)
	}
	defer os.Stdin.Close()
	is(0, "nothing to change: it was already so\n", "", "-")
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

func TestLoadConfigHealthBackupHoursCap(t *testing.T) {
	// Past a year, hours overflow a Duration toward negative, which would
	// turn the check off without a word.
	for _, v := range []string{"8761", "9999999999999"} {
		if _, err := loadConfig(func(k string) string {
			if k == "NIUET_HEALTH_BACKUP_HOURS" {
				return v
			}
			return ""
		}); err == nil {
			t.Errorf("NIUET_HEALTH_BACKUP_HOURS=%s accepted", v)
		}
	}
}

func TestHealthcheck(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	status := http.StatusOK
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		if status != http.StatusOK {
			http.Error(w, "unhealthy: backups", status)
		}
	}))
	srv.Listener = ln
	srv.Start()
	defer srv.Close()

	_, port, _ := net.SplitHostPort(ln.Addr().String())
	testEnv(t)
	t.Setenv("NIUET_ADDR", "127.0.0.1:"+port)
	if code, _, errOut := runCmd(t, "healthcheck"); code != 0 {
		t.Errorf("healthy: %d %s", code, errOut)
	}
	status = http.StatusServiceUnavailable
	// Docker's health log keeps what the command prints: which check.
	if code, _, errOut := runCmd(t, "healthcheck"); code != 1 || !strings.Contains(errOut, "503 Service Unavailable: unhealthy: backups (") {
		t.Errorf("unhealthy: %d %q", code, errOut)
	}
	srv.Close()
	if code, _, _ := runCmd(t, "healthcheck"); code != 1 {
		t.Errorf("down: %d", code)
	}
}

// The health check asks where the app listens.
func TestHealthcheckHost(t *testing.T) {
	testEnv(t)
	for _, tc := range [][2]string{{"127.0.0.1:0", "127.0.0.1"}, {"127.0.0.2:0", "127.0.0.2"}, {"[::1]:0", "::1"}, {"[::1%lo]:0", "::1%lo"}, {"[::1]:0", "::"}, {"127.0.0.1:0", "0.0.0.0"}, {"127.0.0.1:0", ""}} {
		listens, addr := tc[0], tc[1]
		ln, err := net.Listen("tcp", listens)
		if err != nil {
			t.Logf("no %s here: %v", listens, err)
			continue
		}
		srv := &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})}
		go srv.Serve(ln)
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		t.Setenv("NIUET_INSECURE_TCP", "1")
		t.Setenv("NIUET_ADDR", net.JoinHostPort(addr, port))
		if code, _, errOut := runCmd(t, "healthcheck"); code != 0 {
			t.Errorf("listening on %s for %q: %s", ln.Addr(), addr, errOut)
		}
		srv.Close()
	}
}

// A port may be a service's name, as for listening.
func TestHealthcheckPort(t *testing.T) {
	testEnv(t)
	t.Setenv("NIUET_ADDR", "127.0.0.1:http")
	if _, _, errOut := runCmd(t, "healthcheck"); strings.Contains(errOut, "invalid port") {
		t.Error(errOut)
	}
	t.Setenv("NIUET_ADDR", "127.0.0.1:nosuch")
	if code, _, errOut := runCmd(t, "healthcheck"); code != 1 || !strings.Contains(errOut, "nosuch") {
		t.Errorf("a port with no such name: %d %s", code, errOut)
	}
}

// A port other machines can reach is a login for anyone: refused unless
// asked for.
func TestLoadConfigExposedAddr(t *testing.T) {
	env := map[string]string{"NIUET_ADDR": ":8080"}
	getenv := func(k string) string { return env[k] }
	if _, err := loadConfig(getenv); err == nil || !strings.Contains(err.Error(), "NIUET_INSECURE_TCP") {
		t.Errorf(":8080 without NIUET_INSECURE_TCP: %v", err)
	}
	env["NIUET_INSECURE_TCP"] = "1"
	if c, err := loadConfig(getenv); err != nil || c.Addr != ":8080" {
		t.Errorf("with NIUET_INSECURE_TCP=1: %v", err)
	}
	env["NIUET_INSECURE_TCP"] = "maybe"
	if _, err := loadConfig(getenv); err == nil {
		t.Error("NIUET_INSECURE_TCP=maybe accepted")
	}
	env["NIUET_ADDR"] = "127.0.0.1:8080"
	if _, err := loadConfig(getenv); err == nil {
		t.Error("an invalid NIUET_INSECURE_TCP is an error whatever the address")
	}
}

func TestLoadConfigUnixAddr(t *testing.T) {
	for addr, ok := range map[string]bool{
		"unix:/run/niuet/niuet.sock": true,
		"unix:niuet.sock":            false,
		"127.0.0.1:8080":             true,
	} {
		_, err := loadConfig(func(k string) string {
			if k == "NIUET_ADDR" {
				return addr
			}
			return ""
		})
		if (err == nil) != ok {
			t.Errorf("%s: err %v", addr, err)
		}
	}
}

func TestExposedTCP(t *testing.T) {
	for addr, want := range map[string]bool{
		"unix:/run/niuet/niuet.sock": false,
		"127.0.0.1:8080":             false,
		"[::1]:8080":                 false,
		"localhost:8080":             false,
		":8080":                      true,
		"0.0.0.0:8080":               true,
		"[::]:8080":                  true,
		"192.0.2.10:8080":            true,
		"niuet.example:8080":         true,
	} {
		if got := exposedTCP(addr); got != want {
			t.Errorf("exposedTCP(%q) = %v", addr, got)
		}
	}
}

func TestListenUnix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "niuet.sock")
	// A socket left behind by a crash.
	stale, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	stale.(*net.UnixListener).SetUnlinkOnClose(false)
	stale.Close()

	ln, err := listen("unix:" + path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})}
	go srv.Serve(ln)
	defer srv.Close()

	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o660 {
		t.Errorf("socket mode %v, err %v", fi.Mode(), err)
	}
	testEnv(t)
	t.Setenv("NIUET_ADDR", "unix:"+path)
	if code, _, errOut := runCmd(t, "healthcheck"); code != 0 {
		t.Errorf("healthcheck over the socket: %d %s", code, errOut)
	}

	// Another one starting leaves this one its socket.
	if _, err := listen("unix:" + path); err == nil || !strings.Contains(err.Error(), "already listening") {
		t.Errorf("listened where something does: %v", err)
	}
	if code, _, errOut := runCmd(t, "healthcheck"); code != 0 {
		t.Errorf("the first one lost its socket: %d %s", code, errOut)
	}

	// A socket it can't connect to, for another reason than that nothing
	// listens: it may be in use.
	other := filepath.Join(t.TempDir(), "other.sock")
	pc, err := net.ListenPacket("unixgram", other)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if _, err := listen("unix:" + other); err == nil {
		t.Error("listened over a socket in use")
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("a socket in use was removed: %v", err)
	}

	// Not a socket: refuse rather than delete someone's file.
	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, []byte("keep"), 0o644)
	if _, err := listen("unix:" + file); err == nil {
		t.Error("listened over a regular file")
	}
	if b, _ := os.ReadFile(file); string(b) != "keep" {
		t.Error("regular file was replaced")
	}
}

func TestTempIn(t *testing.T) {
	dir := t.TempDir()
	left := filepath.Join(dir, "tmp", "multipart-1")
	theirs := filepath.Join(dir, "tmp", "niuet-20260301-030000.db")
	if err := errors.Join(os.Mkdir(filepath.Dir(left), 0o700), os.WriteFile(left, nil, 0o600), os.WriteFile(theirs, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", "/elsewhere")
	if err := tempIn(dir); err != nil || os.TempDir() != "/elsewhere" {
		t.Errorf("set: in %s (%v)", os.TempDir(), err)
	}
	t.Setenv("TMPDIR", "")
	if err := tempIn(dir); err != nil || os.TempDir() != filepath.Dir(left) {
		t.Errorf("not set: in %s (%v)", os.TempDir(), err)
	}
	if files, err := os.ReadDir(os.TempDir()); err != nil || len(files) != 1 || files[0].Name() != filepath.Base(theirs) {
		t.Errorf("there are %v (%v)", files, err)
	}
}

func TestHealthChecks(t *testing.T) {
	cfg := config{DataDir: t.TempDir(), BackupDir: t.TempDir(), HealthBackupAge: time.Hour, HealthMinFree: 1}
	log := slog.New(slog.DiscardHandler)
	names := func(c config) (out []string) {
		for _, ch := range healthChecks(c, log).Checks {
			out = append(out, ch.Name)
		}
		return out
	}
	if got := names(cfg); !slices.Equal(got, []string{"backups", "photo backups", "disk"}) {
		t.Errorf("both on: %q", got)
	}
	cfg.HealthBackupAge, cfg.HealthMinFree = 0, 0
	if got := names(cfg); got != nil {
		t.Errorf("thresholds 0: %q", got)
	}
}

// expired adds two sign-ins, one that has.
const expired = `INSERT INTO users (id, auth_subject, display_name) VALUES (1, 'alex@example.com', 'Alex');
	INSERT INTO oauth_clients VALUES ('c', 'Claude', '[]', '2026-01-01T00:00:00Z');
	INSERT INTO oauth_grants (id, user_id, client_id, scope, resource, created_at, expires_at) VALUES
		(1, 1, 'c', 's', 'r', '2026-01-01T00:00:00Z', '9999-12-31T23:59:59Z');
	INSERT INTO oauth_tokens (hash, grant_id, kind, expires_at) VALUES
		('old', 1, 'access', '2026-01-01T01:00:00Z'), ('new', 1, 'access', '9999-12-31T23:59:59Z')`

// The chores forget sign-ins that have expired.
func TestChoresConnections(t *testing.T) {
	d := dbtest.Migrated(t)
	if _, err := d.Exec(expired); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	app, err := web.New(web.Config{House: &house.House{DB: d}, Photos: &photos.Files{Dir: t.TempDir()}, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	// It does them once and then waits for a day, or for this to end.
	ctx, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	chores(ctx, d, app, log)
	var left string
	if err := d.QueryRow(`SELECT group_concat(hash) FROM oauth_tokens`).Scan(&left); err != nil || left != "new" {
		t.Errorf("left %q, %v", left, err)
	}
}

// While it serves it does them.
func TestServeChores(t *testing.T) {
	dataDir, _ := testEnv(t)
	t.Setenv("NIUET_ADDR", "unix:"+filepath.Join(t.TempDir(), "niuet.sock"))
	if code, _, errOut := runCmd(t, "migrate"); code != 0 {
		t.Fatal(errOut)
	}
	d, err := db.Open(t.Context(), filepath.Join(dataDir, "niuet.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(expired); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan int)
	go func() { done <- run(ctx, []string{"serve"}, io.Discard, io.Discard) }()
	var left string
	for deadline := time.Now().Add(30 * time.Second); left != "new" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if err := d.QueryRow(`SELECT group_concat(hash) FROM oauth_tokens`).Scan(&left); err != nil {
			t.Error(err)
			break
		}
	}
	stop()
	if code := <-done; code != 0 || left != "new" {
		t.Errorf("stopped with %d, left %q", code, left)
	}
}

// The chores forget what can no longer be undone, unless it's for ever.
func TestChoresForget(t *testing.T) {
	for days, want := range map[int]int{0: 3, 180: 2} {
		d := dbtest.Migrated(t)
		h := &house.House{DB: d}
		if _, err := h.EnsureUser(t.Context(), "alex@example.com", ""); err != nil {
			t.Fatal(err)
		}
		for _, ago := range []int{181, 179, 0} {
			h.Now = func() time.Time { return time.Now().AddDate(0, 0, -ago) }
			if _, err := h.Do(t.Context(), house.By{User: 1}, "list.add", "", func(a *house.Act) error {
				_, err := a.Exec(`INSERT INTO lists_lists (name, folded) VALUES (?1, ?1)`, ago)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		app, err := web.New(web.Config{House: h, Photos: &photos.Files{Dir: t.TempDir()}, Sections: sections.All(), UndoDays: days, Log: slog.New(slog.DiscardHandler)})
		if err != nil {
			t.Fatal(err)
		}
		// It does them once and then waits for a day, or for this to end.
		logs := &bytes.Buffer{}
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		chores(ctx, d, app, slog.New(slog.NewTextHandler(logs, nil)))
		stop()
		var left int
		if err := d.QueryRow(`SELECT count(*) FROM change_log`).Scan(&left); err != nil || left != want || strings.Contains(logs.String(), "actions=1") != (days > 0) {
			t.Errorf("%d days: %d left (%v), want %d: %s", days, left, err, want, logs)
		}
	}
}

// A picture that nothing ever had goes though nobody has done anything
// since it came.
func TestChoresPhotos(t *testing.T) {
	d := dbtest.Migrated(t)
	h := &house.House{DB: d, Now: func() time.Time { return time.Now().AddDate(0, 0, -9) }}
	if _, err := h.EnsureUser(t.Context(), "alex@example.com", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Do(t.Context(), house.By{User: 1}, "list.add", "", func(a *house.Act) error {
		_, err := a.Exec(`INSERT INTO lists_lists (name, folded) VALUES ('Market', 'market')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	files := &photos.Files{Dir: t.TempDir()}
	left := filepath.Join(files.Dir, "abcdefghijklmnopqrstuvwxyz.jpg")
	if err := os.WriteFile(left, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	came := time.Now().AddDate(0, 0, -2)
	if err := os.Chtimes(left, came, came); err != nil {
		t.Fatal(err)
	}
	app, err := web.New(web.Config{House: h, Photos: files, Sections: sections.All(), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	ctx, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	chores(ctx, d, app, slog.New(slog.NewTextHandler(logs, nil)))
	if _, err := os.Stat(left); err == nil || !strings.Contains(logs.String(), "files=1") {
		t.Errorf("it's still there: %v, %s", err, logs)
	}

	// What goes wrong is said, unless it's that the app is stopping.
	app.UndoDays = 180
	d.Close()
	for _, stopping := range []bool{false, true} {
		logs.Reset()
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		if stopping {
			stop()
		}
		chores(ctx, d, app, slog.New(slog.NewTextHandler(logs, nil)))
		stop()
		for _, what := range []string{"no longer be undone", "photos nothing has"} {
			if strings.Contains(logs.String(), what) == stopping {
				t.Errorf("stopping: %v, about %q: %s", stopping, what, logs)
			}
		}
	}
}

// A server that starts with its clock ahead lets go of nothing.
func TestChoresClockAhead(t *testing.T) {
	d := dbtest.Migrated(t)
	h := &house.House{DB: d}
	if _, err := h.EnsureUser(t.Context(), "alex@example.com", ""); err != nil {
		t.Fatal(err)
	}
	files := &photos.Files{Dir: t.TempDir()}
	add := func() error {
		_, err := h.Do(t.Context(), house.By{User: 1}, "list.add", "", func(a *house.Act) error {
			_, err := a.Exec(`INSERT INTO lists_lists (name, folded) VALUES ('Market', 'market')`)
			return err
		})
		return err
	}
	if err := add(); err != nil {
		t.Fatal(err)
	}
	h.Now = func() time.Time { return time.Now().AddDate(1, 0, 0) }
	app, err := web.New(web.Config{House: h, Photos: files, Sections: sections.All(), UndoDays: 180, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	logs := &bytes.Buffer{}
	chores(ctx, d, app, slog.New(slog.NewTextHandler(logs, nil)))
	var left int
	if err := d.QueryRow(`SELECT count(*) FROM change_log`).Scan(&left); err != nil || left != 1 || logs.Len() > 0 {
		t.Errorf("%d left, %v: %s", left, err, logs)
	}
}

// A photo that can no longer be brought back stays a day, for a backup that
// names it to copy it, however often the app starts meanwhile.
func TestChoresPhotosDayLater(t *testing.T) {
	d := dbtest.Migrated(t)
	then := time.Now().AddDate(-1, 0, 0)
	h := &house.House{DB: d, Now: func() time.Time { return then }}
	if _, err := h.EnsureUser(t.Context(), "alex@example.com", ""); err != nil {
		t.Fatal(err)
	}
	do := func(q string, args ...any) {
		t.Helper()
		if _, err := h.Do(t.Context(), house.By{User: 1}, "list.add", "", func(a *house.Act) error {
			_, err := a.Exec(q, args...)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	name := strings.Repeat("a", 26) + ".jpg"
	do(`INSERT INTO lists_lists (name, folded) VALUES (?1, ?1)`, name)
	do(`DELETE FROM lists_lists`)
	h.Now = time.Now
	do(`INSERT INTO lists_lists (name, folded) VALUES ('Market', 'market')`)
	files := &photos.Files{Dir: t.TempDir()}
	file := filepath.Join(files.Dir, name)
	if err := errors.Join(os.WriteFile(file, nil, 0o600), os.Chtimes(file, then, then)); err != nil {
		t.Fatal(err)
	}
	app, err := web.New(web.Config{House: h, Photos: files, Sections: sections.All(), UndoDays: 180, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	for i, stays := range []bool{true, true, false} {
		if day := time.Now().Add(-25 * time.Hour); i == 2 {
			if err := os.Chtimes(file, day, day); err != nil {
				t.Fatal(err)
			}
		}
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		chores(ctx, d, app, slog.New(slog.DiscardHandler))
		stop()
		if _, err := os.Stat(file); (err == nil) != stays {
			t.Errorf("start %d: it's there: %v, want %v", i, err == nil, stays)
		}
	}
}

// It has that day before it's forgotten, so being stopped then costs it
// nothing.
func TestPhotosRenewUndoable(t *testing.T) {
	t.Parallel()
	d := dbtest.Migrated(t)
	h := &house.House{DB: d}
	if _, err := h.EnsureUser(t.Context(), "alex@example.com", ""); err != nil {
		t.Fatal(err)
	}
	files := &photos.Files{Dir: t.TempDir()}
	then := time.Now().AddDate(-1, 0, 0)
	kept, removed, lost, never := strings.Repeat("a", 26)+".jpg", strings.Repeat("b", 26)+".jpg", strings.Repeat("c", 26)+".jpg", strings.Repeat("d", 26)+".jpg"
	if _, err := h.Do(t.Context(), house.By{User: 1}, "list.add", "", func(a *house.Act) error {
		for _, name := range []string{kept, removed, lost} {
			if _, err := a.Exec(`INSERT INTO lists_lists (name, folded) VALUES (?1, ?1)`, name); err != nil {
				return err
			}
		}
		_, err := a.Exec(`DELETE FROM lists_lists WHERE name <> ?`, kept)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{kept, removed, never} { // lost has no file
		file := filepath.Join(files.Dir, name)
		if err := errors.Join(os.WriteFile(file, nil, 0o600), os.Chtimes(file, then, then)); err != nil {
			t.Fatal(err)
		}
	}
	if err := files.RenewUndoable(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	for name, renewed := range map[string]bool{kept: false, removed: true, never: false} {
		if fi, err := os.Stat(filepath.Join(files.Dir, name)); err != nil || fi.ModTime().After(then.Add(time.Hour)) != renewed {
			t.Errorf("%s: %v, %v; renewed: want %v", name, fi, err, renewed)
		}
	}
}

// The app as the container runs it: on a socket, asked by a proxy, then
// told to stop.
func TestServe(t *testing.T) {
	dataDir, backupDir := testEnv(t)
	dataDir, backupDir = filepath.Join(dataDir, "new"), filepath.Join(backupDir, "new") // which it makes
	t.Setenv("NIUET_DATA_DIR", dataDir)
	t.Setenv("NIUET_BACKUP_DIR", backupDir)
	path := filepath.Join(t.TempDir(), "niuet.sock")
	t.Setenv("NIUET_ADDR", "unix:"+path)
	t.Setenv("NIUET_ALLOWED_LOGINS", "sam@example.com, alex@example.com")
	public := filepath.Join(filepath.Dir(path), "mcp.sock")
	t.Setenv("NIUET_MCP_ADDR", "unix:"+public)
	t.Setenv("NIUET_MCP_URL", "https://niuet-mcp.example.ts.net")
	t.Setenv("NIUET_APP_URL", "https://niuet.example.ts.net/")
	ctx, stop := context.WithCancel(t.Context())
	var logs bytes.Buffer
	done := make(chan int)
	go func() { done <- run(ctx, []string{"serve"}, io.Discard, &logs) }()
	defer stop()

	deadline := time.Now().Add(30 * time.Second)
	for {
		if code, _, _ := runCmd(t, "healthcheck"); code == 0 {
			break
		}
		if time.Now().After(deadline) {
			stop()
			<-done
			t.Fatalf("never healthy: %s", &logs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	on := func(sock string) *http.Client {
		return &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", sock)
		}}}
	}
	client := on(path)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://niuet/settings", nil)
	req.Header.Set("Tailscale-User-Login", "alex@example.com")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "Settings") {
		t.Errorf("settings: %d %s", resp.StatusCode, b)
	}
	resp, err = on(public).Get("http://niuet/.well-known/oauth-protected-resource")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "https://niuet-mcp.example.ts.net/mcp") {
		t.Errorf("the public side: %d %s", resp.StatusCode, b)
	}

	// The first start takes the first snapshot, beside serving.
	for {
		if snaps, _ := db.ListSnapshots(backupDir, time.Local); len(snaps) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Error("no snapshot")
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	stop()
	if code := <-done; code != 0 {
		t.Errorf("stopped with %d: %s", code, &logs)
	}
	// The daily chores had no trouble.
	if strings.Contains(logs.String(), "forgetting expired sign-ins") {
		t.Errorf("%s", &logs)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "niuet.db")); err != nil {
		t.Error(err)
	}
}

// Everything the binary's sections bring fits together.
func TestSections(t *testing.T) {
	app, err := web.New(web.Config{House: &house.House{}, Photos: &photos.Files{}, Sections: sections.All(), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	webtest.CheckPages(t, app)
}
