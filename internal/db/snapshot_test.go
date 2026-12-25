package db

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSnapshot(t *testing.T) {
	db, _ := migrated(t)
	mustExec(t, db, `CREATE TABLE t(x)`)
	mustExec(t, db, `INSERT INTO t VALUES ('kept')`)

	dir := t.TempDir()
	now := time.Date(2026, 3, 14, 3, 30, 0, 0, time.UTC)
	path, err := Snapshot(t.Context(), db, dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "niuet-20260314-033000Z.sqlite3"); path != want {
		t.Errorf("path %s, want %s", path, want)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("backup dir has %d files, want only the snapshot", len(entries))
	}
	// Only the owner reads it, whatever the umask: it is every user's data.
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("snapshot mode %v, err %v", fi.Mode(), err)
	}

	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := scalar[string](t, s, `SELECT x FROM t`); got != "kept" {
		t.Errorf("snapshot has %q", got)
	}

	// A second snapshot in the same second takes the next second's name,
	// and leaves the first alone.
	before, _ := os.ReadFile(path)
	mustExec(t, db, `INSERT INTO t VALUES ('later')`)
	second, err := Snapshot(t.Context(), db, dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "niuet-20260314-033001Z.sqlite3"); second != want {
		t.Errorf("second snapshot %s, want %s", second, want)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, before) {
		t.Error("the second snapshot changed the first")
	}
	if snaps, err := ListSnapshots(dir, time.UTC); err != nil || len(snaps) != 2 || snaps[0].Path != second {
		t.Errorf("snapshots, newest first: %v %v", snaps, err)
	}
}

func TestSnapshotJournalMode(t *testing.T) {
	db, _ := migrated(t)
	path, err := Snapshot(t.Context(), db, t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ro, err := OpenReadOnly(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	// Rollback-journal mode, so the file opens without -wal/-shm companions.
	if got := scalar[string](t, ro, "PRAGMA journal_mode"); got != "delete" {
		t.Errorf("journal_mode=%s", got)
	}
}

func TestSnapshotRefusesUnmigrated(t *testing.T) {
	db, _ := openTest(t)
	dir := t.TempDir()
	if _, err := Snapshot(t.Context(), db, dir, time.Now()); err == nil {
		t.Error("snapshot of a database without application_id verified")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("failed snapshot left %d files", len(entries))
	}
}

func TestVerifyCorrupt(t *testing.T) {
	db, _ := migrated(t)
	mustExec(t, db, `CREATE TABLE t(x)`)
	for i := range 200 {
		mustExec(t, db, `INSERT INTO t VALUES (?)`, strings.Repeat("x", i))
	}
	path, err := Snapshot(t.Context(), db, t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Scribble over the second page (the table's b-tree).
	for i := 4096; i < 4096+200 && i < len(b); i++ {
		b[i] = 0xff
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Verify(t.Context(), path); err == nil {
		t.Error("corrupt snapshot verified")
	}

	notDB := filepath.Join(t.TempDir(), "x.sqlite3")
	os.WriteFile(notDB, []byte("hello"), 0o644)
	if err := Verify(t.Context(), notDB); err == nil {
		t.Error("non-database verified")
	}
}

func TestKeep(t *testing.T) {
	loc := time.UTC
	var snaps []SnapshotFile
	// Nightly for 400 days, plus an extra one on the newest day.
	start := time.Date(2026, 10, 24, 3, 30, 0, 0, loc)
	snaps = append(snaps, SnapshotFile{Path: "extra", Taken: start.Add(time.Hour)})
	for d := range 400 {
		ts := start.AddDate(0, 0, -d)
		snaps = append(snaps, SnapshotFile{Path: SnapshotName(ts), Taken: ts})
	}

	keep := Keep(snaps, DefaultRetention)
	var kept []string
	for _, s := range snaps {
		if keep[s.Path] {
			kept = append(kept, s.Taken.Format("2006-01-02T15"))
		}
	}
	want := []string{
		// 14 days, newest per day (the extra one wins on the 24th).
		"2026-10-24T04", "2026-10-23T03", "2026-10-22T03", "2026-10-21T03",
		"2026-10-20T03", "2026-10-19T03", "2026-10-18T03", "2026-10-17T03",
		"2026-10-16T03", "2026-10-15T03", "2026-10-14T03", "2026-10-13T03",
		"2026-10-12T03", "2026-10-11T03",
		// 12 months, newest per month; October's is already kept.
		"2026-09-30T03", "2026-08-31T03", "2026-07-31T03", "2026-06-30T03",
		"2026-05-31T03", "2026-04-30T03", "2026-03-31T03", "2026-02-28T03",
		"2026-01-31T03", "2025-12-31T03", "2025-11-30T03",
	}
	if !slices.Equal(kept, want) {
		t.Errorf("kept\n%v\nwant\n%v", kept, want)
	}

	if got := Keep(snaps[:1], Retention{}); len(got) != 0 {
		t.Errorf("zero retention kept %v", got)
	}
}

// One from before an update stays with its day's also when that's its month's.
func TestKeepMonthsUpdate(t *testing.T) {
	at := func(month time.Month, hour int) time.Time { return time.Date(2026, month, 30, hour, 0, 0, 0, time.UTC) }
	snaps := []SnapshotFile{
		{Path: "now", Taken: at(10, 3)},
		{Path: "month's", Taken: at(9, 3)},
		{Path: "update", Taken: at(9, 1), BeforeUpdate: true},
		{Path: "same day", Taken: at(9, 0)},
	}
	if got := Keep(snaps, Retention{Daily: 1, Monthly: 2}); len(got) != 3 || !got["update"] || got["same day"] {
		t.Errorf("kept %v", got)
	}
}

// The one to go back to outlives that night's, for as long as its day.
func TestSnapshotBeforeUpdate(t *testing.T) {
	d, _ := migrated(t)
	dir := t.TempDir()
	day := func(n int) time.Time { return time.Date(2026, 10, n, 1, 0, 0, 0, time.UTC) }
	take := func(f func(context.Context, *sql.DB, string, time.Time) (string, error), at time.Time) string {
		t.Helper()
		p, err := f(t.Context(), d, dir, at)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	before := take(SnapshotBeforeUpdate, day(1))
	if want := "niuet-20261001-010000Z-before-update.sqlite3"; filepath.Base(before) != want {
		t.Errorf("%s, want %s", filepath.Base(before), want)
	}
	again := take(SnapshotBeforeUpdate, day(1).Add(time.Hour))
	night := take(Snapshot, day(1).Add(150*time.Minute))
	later := take(Snapshot, day(2))
	last := take(Snapshot, day(3))
	for _, step := range []struct{ daily, gone []string }{
		{[]string{last, later, night, again, before}, nil},
		{[]string{last, later}, []string{night, again, before}},
	} {
		r := Retention{Daily: 3 - len(step.gone)/3}
		removed, err := Prune(dir, r, day(3))
		if err != nil || !slices.Equal(removed, step.gone) {
			t.Errorf("%d days: removed %v (%v), want %v", r.Daily, removed, err, step.gone)
		}
		var left []string
		snaps, err := ListSnapshots(dir, time.UTC)
		for _, s := range snaps {
			left = append(left, s.Path)
		}
		if err != nil || !slices.Equal(left, step.daily) {
			t.Errorf("%d days: kept %v (%v), want %v", r.Daily, left, err, step.daily)
		}
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	loc := time.FixedZone("test", -5*3600)
	now := time.Date(2026, 10, 24, 3, 30, 0, 0, loc)
	touch := func(name string, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, now.Add(-age), now.Add(-age))
		return p
	}
	var all []string
	for d := range 30 {
		all = append(all, touch(SnapshotName(now.AddDate(0, 0, -d)), 0))
	}
	unrelated := []string{
		touch("notes.txt", 0),
		touch("niuet-2026.sqlite3", 0),
		touch("niuet-20200101-000000Z.sqlite3.bak", 0),
	}
	freshTmp := touch(SnapshotName(now)+".tmp", time.Minute)
	staleTmp := touch(SnapshotName(now.AddDate(0, 0, -3))+".tmp", 48*time.Hour)

	removed, err := Prune(dir, DefaultRetention, now)
	if err != nil {
		t.Fatal(err)
	}
	// 30 nightly snapshots across September and October: keep 14 days plus
	// the newest of September.
	wantRemoved := append(slices.Clone(all[14:]), staleTmp)
	keptSept := filepath.Join(dir, SnapshotName(time.Date(2026, 9, 30, 3, 30, 0, 0, loc)))
	wantRemoved = slices.DeleteFunc(wantRemoved, func(p string) bool { return p == keptSept })
	slices.Sort(removed)
	slices.Sort(wantRemoved)
	if !slices.Equal(removed, wantRemoved) {
		t.Errorf("removed\n%v\nwant\n%v", removed, wantRemoved)
	}
	for _, p := range append(unrelated, freshTmp, keptSept, all[0], all[13]) {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed", filepath.Base(p))
		}
	}
}

func TestMaking(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		name string
		want bool
	}{{"notes.tmp", false}, {"niuet-20261024-033000Z.sqlite3", false}, {"niuet-20261024-033100Z.sqlite3.tmp", true}} {
		if err := os.WriteFile(filepath.Join(dir, c.name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := Making(dir); err != nil || got != c.want {
			t.Errorf("with %s: %v, %v", c.name, got, err)
		}
	}
	if _, err := Making(filepath.Join(dir, "none")); err == nil {
		t.Error("no folder is no error")
	}
}
