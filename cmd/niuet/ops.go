package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mechie/niuet/internal/backup"
	"github.com/mechie/niuet/internal/cooking"
	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/export"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/sections"
	"github.com/mechie/niuet/internal/web"
)

// migrateWithSnapshot applies pending migrations, first taking a snapshot
// unless the database is new. If the snapshot fails, nothing is migrated. If
// no migration applies, its snapshot goes: the database is as it was, and a
// container that starts again and again would leave one each time.
func migrateWithSnapshot(ctx context.Context, cfg config, d *sql.DB, log *slog.Logger) ([]db.Migration, error) {
	pending, err := db.Pending(ctx, d, db.Migrations)
	if err != nil || len(pending) == 0 {
		return nil, err
	}
	current, err := db.SchemaVersion(ctx, d)
	if err != nil {
		return nil, err
	}
	var before string
	if current > 0 {
		before, err = db.SnapshotBeforeUpdate(ctx, d, cfg.BackupDir, time.Now())
		if err != nil {
			return nil, fmt.Errorf("snapshot before migrating: %w", err)
		}
		log.Info("snapshot before migrating", "path", before)
	}
	applied, err := db.Migrate(ctx, d, db.Migrations)
	for _, m := range applied {
		log.Info("migration applied", "name", m.Name)
	}
	if len(applied) == 0 && before != "" { // it failed, or another did it first
		if rmErr := os.Remove(before); rmErr != nil {
			log.Warn("snapshot of a migration that did nothing", "err", rmErr)
		}
	}
	return applied, err
}

func migrate(ctx context.Context, cfg config, log *slog.Logger, stdout io.Writer) error {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	if err := db.MovedAside(cfg.dbPath()); err != nil {
		return err
	}
	d, err := db.Open(ctx, cfg.dbPath())
	if err != nil {
		return err
	}
	defer d.Close()
	applied, err := migrateWithSnapshot(ctx, cfg, d, log)
	for _, m := range applied {
		fmt.Fprintln(stdout, "applied", m.Name)
	}
	if err == nil && len(applied) == 0 {
		fmt.Fprintln(stdout, "up to date")
	}
	return err
}

func snapshot(ctx context.Context, cfg config, stdout io.Writer) error {
	// A snapshot of nothing is a mistake (wrong NIUET_DATA_DIR), not a
	// backup.
	d, err := openExisting(ctx, cfg.dbPath())
	if err != nil {
		return err
	}
	defer d.Close()
	now := time.Now()
	path, err := db.Snapshot(ctx, d, cfg.BackupDir, now)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, path)
	removed, err := db.Prune(cfg.BackupDir, db.DefaultRetention, now)
	for _, p := range removed {
		fmt.Fprintln(stdout, "pruned", p)
	}
	copied, deleted, failed := backup.Photos(ctx, cfg.BackupDir, cfg.photosDir())
	if copied > 0 {
		fmt.Fprintln(stdout, "copied", copied, "photo files to", backup.PhotosIn(cfg.BackupDir))
	}
	if deleted > 0 {
		fmt.Fprintln(stdout, "pruned", deleted, "photo files")
	}
	return errors.Join(err, failed)
}

func exportCmd(ctx context.Context, cfg config, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), `usage: niuet export [-o FILE]

Writes a zip of everything in the house: recipes with their versions and
cooks, the kitchen, lists and notes as Markdown, the photos, and all the
data as JSON. It goes to standard output unless -o names a new file. The app
can be running.
`)
	}
	name := fs.String("o", "", "the file to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return flag.ErrHelp
	}
	d, err := openExisting(ctx, cfg.dbPath())
	if err != nil {
		return err
	}
	defer d.Close()
	write := func(w io.Writer) error {
		return export.Write(ctx, w, &house.House{DB: d}, &photos.Files{Dir: cfg.photosDir()}, web.Exports(sections.All()), version)
	}
	if *name == "" {
		return write(stdout)
	}
	// Stopped halfway, it leaves no half of a file. There's none to leave
	// on stdout, where a write can wait for whoever reads it, and stopping
	// has to work all the same.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	f, err := os.OpenFile(*name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- the operator's own flag
	if err != nil {
		return err
	}
	if err := errors.Join(write(f), f.Close()); err != nil {
		return errors.Join(err, os.Remove(*name)) // which says so if half of one stays
	}
	fmt.Fprintln(stdout, *name)
	return nil
}

func importCmd(ctx context.Context, cfg config, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), `usage: niuet import [-check] FILE

Adds the recipes in FILE, with their versions, cooks and notes, and what it
says of the kitchen: all of it, or nothing if any of it is wrong. FILE is
JSON as docs/self-hosting.md describes, or - for standard input. The people
it names must have opened the app before. The app can be running, and its
history undoes the import in one step.
`)
	}
	check := fs.Bool("check", false, "say what it would do, and change nothing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return flag.ErrHelp
	}
	file := io.Reader(os.Stdin)
	if name := fs.Arg(0); name != "-" {
		f, err := os.Open(name) // #nosec G304 G703 -- the operator's own argument
		if err != nil {
			return err
		}
		defer f.Close()
		file = f
	}
	d, err := openExisting(ctx, cfg.dbPath())
	if err != nil {
		return err
	}
	defer d.Close()
	h := &house.House{DB: d}
	app, err := web.New(web.Config{House: h, Photos: &photos.Files{Dir: cfg.photosDir()}, Sections: sections.All()})
	if err != nil {
		return err
	}
	did, err := (&cooking.Store{House: h}).Import(ctx, file, *check)
	var in *cooking.ImportError
	if errors.As(err, &in) {
		return fmt.Errorf("nothing was imported: %s: %w", in.In, app.Explain(in.Err))
	}
	if err != nil {
		return err
	}
	said := did.Text()
	switch {
	case !did.Changes():
		said += "nothing to change: it was already so\n"
	case *check:
		said += "nothing was changed: without -check it will be\n"
	}
	if _, err = io.WriteString(stdout, said); err != nil && did.Action != 0 {
		err = fmt.Errorf("it was imported, but what it did couldn't be written: %w", err)
	}
	return err
}

// openExisting opens the database at path, which db.Open would create if
// it were missing.
func openExisting(ctx context.Context, path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil { // #nosec G703 -- the operator's own flag or config
		return nil, err
	}
	return db.Open(ctx, path)
}

func restore(ctx context.Context, cfg config, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), `usage: niuet restore [-force] SNAPSHOT

Verifies SNAPSHOT (a path, or a file name in the backup folder) and makes it
the live database. The current database and its -wal/-shm files are moved
into a replaced-<time> folder in the data folder, not deleted. Remote MCP
sign-in codes in SNAPSHOT expire at once. Photos the data folder lacks come
from the backup folder. Stop the app first; -force skips
the check that nothing has the database open, for one too broken to ask.
`)
	}
	force := fs.Bool("force", false, "restore even if the database looks in use, or is too broken to tell")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return flag.ErrHelp
	}
	snap := fs.Arg(0)
	if !strings.ContainsRune(snap, filepath.Separator) {
		snap = filepath.Join(cfg.BackupDir, snap)
	}
	aside, err := db.Restore(ctx, snap, cfg.dbPath(), *force, time.Now())
	if aside != "" {
		fmt.Fprintln(stdout, "previous database moved to", aside)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, "restored", snap, "to", cfg.dbPath())
	// Those only the previous database names stay a day, or going back to it
	// would find them gone.
	renewed := photos.Renew(cfg.photosDir())
	n, copied := photos.Copy(cfg.photosDir(), backup.PhotosIn(cfg.BackupDir))
	if n > 0 {
		fmt.Fprintln(stdout, "copied", n, "photo files to", cfg.photosDir())
	}
	nowhere := "neither in %s nor in the backup"
	if copied != nil { // the backup may have them
		nowhere = "not in %s"
	}
	return errors.Join(renewed, copied, lacking(ctx, cfg, stdout, fmt.Sprintf(nowhere, cfg.photosDir())))
}

// lacking says which photos of the restored database's are nowhere, as it's
// called, for them to be looked for in another backup.
func lacking(ctx context.Context, cfg config, stdout io.Writer, nowhere string) error {
	d, err := openExisting(ctx, cfg.dbPath())
	if err != nil {
		return err
	}
	defer d.Close()
	missing, err := photos.Missing(ctx, d, cfg.photosDir())
	if err != nil || len(missing) == 0 {
		return err
	}
	for _, name := range missing {
		fmt.Fprintln(stdout, "missing", name)
	}
	return fmt.Errorf("the database is restored, but %d photo files it names are %s", len(missing), nowhere)
}

func healthcheck(ctx context.Context, cfg config) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{}} // never through a proxy
	host := "127.0.0.1"
	if path, ok := strings.CutPrefix(cfg.Addr, "unix:"); ok {
		client = &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "unix", path)
			},
		}}
		host = "niuet"
	} else {
		addr, service, _ := net.SplitHostPort(cfg.Addr)
		port, err := net.DefaultResolver.LookupPort(ctx, "tcp", service) // "http", say, which a URL can't have
		if err != nil {
			return err
		}
		if ip := net.ParseIP(addr); addr != "" && (ip == nil || !ip.IsUnspecified()) { // else every address
			host = addr
		} else if ip != nil && ip.To4() == nil {
			host = "::1"
		}
		host = net.JoinHostPort(host, strconv.Itoa(port))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, (&url.URL{Scheme: "http", Host: host, Path: "/healthz"}).String(), nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// The body names the failing checks; Docker keeps it in the
		// container's health log. Why they fail is in the app's log.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("healthz: %s: %s (the app's log says why)", resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}

// chores keeps the query planner's statistics fresh, and forgets expired
// sign-ins, what can no longer be undone and photos nothing has, at startup
// and every day after.
func chores(ctx context.Context, d *sql.DB, app *web.App, log *slog.Logger) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		if err := db.Optimize(ctx, d); err != nil && ctx.Err() == nil {
			log.Warn("refreshing the query planner's statistics", "err", err)
		}
		if err := app.PruneConnections(ctx); err != nil && ctx.Err() == nil {
			log.Warn("forgetting expired sign-ins", "err", err)
		}
		// By the clock, as those have nothing to do with what was last done: one
		// shared to the app and left there is no action.
		if n, err := app.Photos.Prune(ctx, d, time.Now()); err != nil && ctx.Err() == nil {
			log.Warn("deleting photos nothing has", "err", err)
		} else if n > 0 {
			log.Info("deleted photos nothing has", "files", n)
		}
		if app.UndoDays > 0 {
			latest, err := app.House.Latest(ctx)
			n := 0
			if err == nil {
				err = app.Photos.RenewUndoable(ctx, d) // before, as this may be stopped anywhere
			}
			if err == nil {
				n, err = app.House.Forget(ctx, latest.AddDate(0, 0, -app.UndoDays))
			}
			if err != nil && ctx.Err() == nil {
				log.Warn("forgetting what can no longer be undone", "err", err)
			} else if n > 0 {
				log.Info("forgot what can no longer be undone", "actions", n)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
