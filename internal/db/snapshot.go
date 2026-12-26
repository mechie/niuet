package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3/driver"
)

// snapshotLayout is a time in UTC: a wall clock says 2:30 twice on the
// night it goes back, and the later snapshot could look like the older.
const snapshotLayout = "20060102-150405Z"

// beforeUpdate marks the snapshots to go back to if an update turns out
// badly, which Keep keeps apart from the night's.
const beforeUpdate = "-before-update"

var snapshotName = regexp.MustCompile(`^niuet-(\d{8}-\d{6}Z)(` + beforeUpdate + `)?\.sqlite3$`)

// SnapshotName is the file name for a snapshot taken at t, in UTC.
func SnapshotName(t time.Time) string {
	return "niuet-" + t.UTC().Format(snapshotLayout) + ".sqlite3"
}

// Snapshot writes a consistent copy of db into dir with VACUUM INTO, checks
// it, and only then gives it its final name, so a file named
// niuet-*.sqlite3 is always a complete, verified snapshot. The copy is in
// rollback-journal mode and opens with a stock sqlite3 shell.
//
// Names are to the second. If now's is taken, the next free second's is used: an
// existing snapshot is never overwritten, and a later one still sorts
// after it.
//
// dir has to be there. One that isn't is most likely a volume that isn't
// mounted, and making it would keep the backups where nobody looks.
func Snapshot(ctx context.Context, db *sql.DB, dir string, now time.Time) (string, error) {
	return snapshot(ctx, db, dir, now, SnapshotName)
}

// SnapshotBeforeUpdate is Snapshot, for the state the database has before
// migrating it: the only one the previous version can open.
func SnapshotBeforeUpdate(ctx context.Context, db *sql.DB, dir string, now time.Time) (string, error) {
	return snapshot(ctx, db, dir, now, func(t time.Time) string {
		return strings.Replace(SnapshotName(t), ".", beforeUpdate+".", 1)
	})
}

func snapshot(ctx context.Context, db *sql.DB, dir string, now time.Time, name func(time.Time) string) (string, error) {
	var final, tmp string
	for tries := 0; final == ""; tries++ {
		if tries > 60 {
			return "", fmt.Errorf("snapshot %s already exists, and the minute after it is taken", name(now))
		}
		var err error
		if final, tmp, err = reserve(filepath.Join(dir, name(now.Add(time.Duration(tries)*time.Second)))); err != nil {
			return "", err
		}
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("vacuum into %s: %w", tmp, err)
	}
	if err := Verify(ctx, tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := syncFile(tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return "", err
	}
	// Best effort: not every filesystem (e.g. some host bind mounts) can
	// sync a directory.
	_ = syncFile(dir)
	return final, nil
}

// reserve creates the temporary file that becomes final, or returns "" if
// that name is taken. The temporary file is the claim on the name: only
// who created it may write final, so two processes at it in the same
// second never touch each other's. One left by a crash holds a name nobody
// wants any more, until Prune removes it.
func reserve(final string) (name, tmp string, err error) {
	tmp = final + ".tmp"
	// The backup folder is a host folder, where SQLite's default 0644
	// would let any account on the host read the whole household. VACUUM
	// INTO accepts an empty file and keeps its mode.
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if err = f.Close(); err == nil {
		if _, err = os.Stat(final); errors.Is(err, os.ErrNotExist) {
			return final, tmp, nil
		}
	}
	os.Remove(tmp)
	return "", "", err
}

// Verify opens a snapshot read-only and checks that it passes
// PRAGMA integrity_check and is a Niuet database.
func Verify(ctx context.Context, path string) error {
	s, err := driver.Open(dsn(path, "mode=ro"))
	if err != nil {
		return err
	}
	defer s.Close()

	rows, err := s.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return fmt.Errorf("verify %s: %w", path, err)
	}
	defer rows.Close()
	var problems []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return fmt.Errorf("verify %s: %w", path, err)
		}
		problems = append(problems, line)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("verify %s: %w", path, err)
	}
	if !slices.Equal(problems, []string{"ok"}) {
		return fmt.Errorf("verify %s: integrity_check: %s", path, strings.Join(problems, "; "))
	}

	var appID int64
	if err := s.QueryRowContext(ctx, `PRAGMA application_id`).Scan(&appID); err != nil {
		return fmt.Errorf("verify %s: %w", path, err)
	}
	if appID != ApplicationID {
		return fmt.Errorf("verify %s: application_id is %#x, not a migrated Niuet database", path, appID)
	}
	return nil
}

func syncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// A SnapshotFile is a finished snapshot in the backup folder.
type SnapshotFile struct {
	Path         string
	Taken        time.Time // from the file name, in loc
	BeforeUpdate bool      // taken by SnapshotBeforeUpdate
}

// ListSnapshots returns the snapshots in dir, newest first, with
// their times in loc. Other files are ignored.
func ListSnapshots(dir string, loc *time.Location) ([]SnapshotFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []SnapshotFile
	for _, e := range entries {
		m := snapshotName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		t, err := time.Parse(snapshotLayout, m[1])
		if err != nil {
			continue
		}
		out = append(out, SnapshotFile{Path: filepath.Join(dir, e.Name()), Taken: t.In(loc), BeforeUpdate: m[2] != ""})
	}
	slices.SortFunc(out, func(a, b SnapshotFile) int { return b.Taken.Compare(a.Taken) })
	return out, nil
}

// Retention says how many snapshots Prune keeps: the newest one of each of
// the Daily most recent days that have one, and likewise for Monthly. Those
// taken before an update are all kept as long as their day's is.
type Retention struct {
	Daily, Monthly int
}

// DefaultRetention is 14 daily and 12 monthly snapshots.
var DefaultRetention = Retention{Daily: 14, Monthly: 12}

// staleTmpAge is how old a leftover .tmp file (from a crash mid-snapshot)
// must be before Prune removes it, so a snapshot running right now in
// another process is left alone.
const staleTmpAge = 24 * time.Hour

// Prune deletes the snapshots in dir that r doesn't keep, and stale
// temporary files. It only ever touches files named like snapshots. It
// returns the paths it removed.
func Prune(dir string, r Retention, now time.Time) ([]string, error) {
	snaps, err := ListSnapshots(dir, now.Location())
	if err != nil {
		return nil, err
	}
	var removed []string
	keep := Keep(snaps, r)
	for _, s := range snaps {
		if keep[s.Path] {
			continue
		}
		if err := os.Remove(s.Path); err != nil {
			return removed, err
		}
		removed = append(removed, s.Path)
	}

	making, err := unfinished(dir)
	if err != nil {
		return removed, err
	}
	for _, e := range making {
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) < staleTmpAge {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if err := os.Remove(p); err != nil {
			return removed, err
		}
		removed = append(removed, p)
	}
	return removed, nil
}

// Keep returns the paths of the snapshots r retains. snaps must be newest
// first, as ListSnapshots returns them.
func Keep(snaps []SnapshotFile, r Retention) map[string]bool {
	keep := map[string]bool{}
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	bucket := func(n int, key func(time.Time) string) {
		seen := map[string]bool{}
		for _, s := range snaps {
			k := key(s.Taken)
			if seen[k] {
				continue
			}
			if len(seen) == n {
				return
			}
			seen[k] = true
			keep[s.Path] = true
		}
	}
	bucket(r.Daily, day)
	bucket(r.Monthly, func(t time.Time) string { return t.Format("2006-01") })
	days := map[string]bool{}
	for _, s := range snaps {
		if keep[s.Path] {
			days[day(s.Taken)] = true
		}
	}
	for _, s := range snaps {
		if s.BeforeUpdate && days[day(s.Taken)] {
			keep[s.Path] = true
		}
	}
	return keep
}

// Making reports whether a snapshot in dir is being made, or was when
// something crashed less than a day ago: it may name what the database no
// longer does.
func Making(dir string) (bool, error) {
	making, err := unfinished(dir)
	return len(making) > 0, err
}

func unfinished(dir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	return slices.DeleteFunc(entries, func(e os.DirEntry) bool {
		name, ok := strings.CutSuffix(e.Name(), ".tmp")
		return !ok || !snapshotName.MatchString(name)
	}), err
}
