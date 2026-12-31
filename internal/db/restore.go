package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
)

// ErrInUse means another connection has the database open: the app is
// running.
var ErrInUse = errors.New("the database is in use: stop the app first")

// Restore replaces the database at dbPath with a copy of snapshot. The
// snapshot is verified first, and the copy is ready before it takes the
// database's place. Nothing is deleted: the current database and
// its -wal/-shm files are moved into a replaced-<time> folder next to it,
// whose path is returned. It refuses with ErrInUse while another
// connection has the database open, and when it can't tell because the
// database doesn't open; force skips that check. Remote MCP's sign-in codes in the snapshot
// expire at once: one exchanged since would work again.
func Restore(ctx context.Context, snapshot, dbPath string, force bool, now time.Time) (string, error) {
	if err := Verify(ctx, snapshot); err != nil {
		return "", err
	}
	if !force {
		if err := alone(ctx, dbPath); err != nil {
			return "", err
		}
	}

	tmp := dbPath + tmpSuffix
	drop := func() {
		for _, p := range []string{tmp, tmp + "-wal", tmp + "-shm"} {
			os.Remove(p)
		}
	}
	if err := copyDB(ctx, snapshot, tmp); errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("another restore is under way, or one was cut short: if none is, delete %s first", tmp)
	} else if err != nil {
		return "", err
	}
	err := expireCodes(ctx, tmp, now)
	if err == nil {
		err = Verify(ctx, tmp)
	}
	if err == nil {
		// Reading a database in WAL mode leaves these behind, empty: closing
		// it after the codes had put everything in the file itself.
		for _, p := range []string{tmp + "-wal", tmp + "-shm"} {
			os.Remove(p)
		}
		err = syncFile(tmp)
	}
	if err != nil {
		drop()
		return "", err
	}

	aside, err := moveIn(ctx, tmp, dbPath, force, now)
	if err != nil {
		drop()
	}
	return aside, err
}

// asidePrefix starts the name of the folder a restore moves the current
// database into.
const asidePrefix = "replaced-"

// tmpSuffix ends the name of the copy a restore gets ready.
const tmpSuffix = ".restore.tmp"

// MovedAside is an error when there's no database at dbPath but a folder
// beside it holds the one a restore moved aside, the newest if several do: a
// restore killed just then leaves that, and opening dbPath would start an
// empty house.
func MovedAside(dbPath string) error {
	if _, err := os.Stat(dbPath); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	dir, name := filepath.Split(dbPath)
	files, err := os.ReadDir(filepath.Clean(dir))
	if err != nil {
		return err
	}
	for _, f := range slices.Backward(files) { // by name, so by time
		aside := filepath.Join(dir, f.Name())
		if !f.IsDir() || !strings.HasPrefix(f.Name(), asidePrefix) {
			continue
		}
		_, err := os.Lstat(filepath.Join(aside, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("there's no database at %s, and can't tell if a restore moved it: %w", dbPath, err)
		}
		return fmt.Errorf("there's no database at %s, but a restore moved one into %s: "+
			"if it was cut short and none is running, delete %s and run it again, or move that folder's files back; "+
			"to start anew, move the folder elsewhere", dbPath, aside, dbPath+tmpSuffix)
	}
	return nil
}

// moveIn puts the copy at tmp in the database's place, which it moves aside,
// or back if the copy can't take its place.
// Making the copy took a while: the app may have started since.
func moveIn(ctx context.Context, tmp, dbPath string, force bool, now time.Time) (aside string, err error) {
	if !force {
		if err := alone(ctx, dbPath); err != nil {
			return "", err
		}
	}
	dir := filepath.Dir(dbPath)
	var moved []string
	defer func() {
		if err == nil || aside == "" {
			return
		}
		// The database goes last: without its -wal it would open as it was
		// before what that holds.
		for _, p := range slices.Backward(moved) {
			if back := os.Rename(filepath.Join(aside, filepath.Base(p)), p); back != nil {
				err = errors.Join(err, back)
				return
			}
		}
		os.Remove(aside)
		aside = ""
	}()
	for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if aside == "" {
			aside = filepath.Join(dir, asidePrefix+now.UTC().Format(snapshotLayout))
			if err := os.Mkdir(aside, 0o700); err != nil {
				return "", err
			}
		}
		if err := os.Rename(p, filepath.Join(aside, filepath.Base(p))); err != nil {
			return aside, fmt.Errorf("move %s aside: %w", p, err)
		}
		moved = append(moved, p)
	}
	if err := os.Rename(tmp, dbPath); err != nil {
		return aside, err
	}
	_ = syncFile(dir)
	return aside, nil
}

// alone is ErrInUse when another connection has the database at path open.
// Its -wal and -shm files don't say: a crash leaves them, and so does
// having read the database with the app stopped. Only a connection on its
// own can turn WAL mode off, which also puts what they hold into the
// database.
func alone(ctx context.Context, path string) error {
	var beside bool
	for _, p := range []string{path + "-wal", path + "-shm"} {
		if _, err := os.Stat(p); err == nil {
			beside = true
		}
	}
	if _, err := os.Stat(path); err != nil || !beside {
		return nil
	}
	d, err := driver.Open(dsn(path, "mode=rw&_pragma=busy_timeout(1000)"))
	if err != nil {
		return err
	}
	defer d.Close()
	var mode string
	err = d.QueryRowContext(ctx, `PRAGMA journal_mode = DELETE`).Scan(&mode)
	if errors.Is(err, sqlite3.BUSY) {
		return ErrInUse
	}
	if err != nil {
		return fmt.Errorf("can't tell whether the current database is in use (-force replaces it anyway): %w", err)
	}
	return nil
}

// expireCodes ends the unredeemed remote MCP sign-in codes in the
// database at path, if it has them (older schemas don't).
func expireCodes(ctx context.Context, path string, now time.Time) error {
	d, err := Open(ctx, path)
	if err != nil {
		return err
	}
	defer d.Close()
	var has int
	if err := d.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'oauth_codes'`).Scan(&has); err != nil || has == 0 {
		return err
	}
	_, err = d.ExecContext(ctx, `UPDATE oauth_codes SET expires_at = min(expires_at, ?)`, Time(now))
	return err
}

// copyDB writes a copy of the database at src to dst, which it makes: one
// that's there is somebody else's. SQLite makes the copy, so it has what is
// still in src's -wal, as in the one a restore moved aside after a crash.
// If it fails, it leaves none.
func copyDB(ctx context.Context, src, dst string) error {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err = out.Close(); err == nil {
		err = vacuumInto(ctx, src, dst)
	}
	if err != nil {
		os.Remove(dst)
	}
	return err
}

func vacuumInto(ctx context.Context, src, dst string) error {
	d, err := driver.Open(dsn(src, "mode=ro"))
	if err != nil {
		return err
	}
	defer d.Close()
	_, err = d.ExecContext(ctx, `VACUUM INTO ?`, dst)
	return err
}
