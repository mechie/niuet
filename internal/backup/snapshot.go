// Package backup takes the nightly snapshot of the database.
package backup

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/photos"
)

// Nightly takes a snapshot every day at a set local time and prunes old
// ones. It also takes one at startup if the newest snapshot is more than a
// day old, so a host that was off at the scheduled time doesn't skip days.
type Nightly struct {
	DB        *sql.DB
	Dir       string
	Photos    string // the folder they're in; "": none are kept
	Hour, Min int
	Retention db.Retention
	Log       *slog.Logger
	Now       func() time.Time // time.Now if nil

	next time.Time
}

// ParseClock parses "HH:MM".
func ParseClock(s string) (hour, min int, err error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, 0, fmt.Errorf("time of day %q: want HH:MM", s)
	}
	return t.Hour(), t.Minute(), nil
}

// Run checks once a minute whether a snapshot is due, until ctx is done.
// Checking by wall clock rather than sleeping until the next run copes with
// the host sleeping and with daylight-saving changes.
func (n *Nightly) Run(ctx context.Context) {
	n.Start(ctx)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.Tick(ctx)
		}
	}
}

// Start takes a catch-up snapshot if needed and schedules the next one.
func (n *Nightly) Start(ctx context.Context) {
	now := n.now()
	snaps, err := db.ListSnapshots(n.Dir, now.Location())
	if err != nil {
		n.Log.Error("snapshot: list backups", "dir", n.Dir, "err", err)
	}
	if err == nil && (len(snaps) == 0 || now.Sub(snaps[0].Taken) >= 24*time.Hour) {
		n.run(ctx, now)
	}
	n.next = n.nextAfter(now)
	n.Log.Info("snapshot: next run", "at", n.next.Format(time.RFC3339))
}

func (n *Nightly) Tick(ctx context.Context) {
	now := n.now()
	if now.Before(n.next) {
		return
	}
	n.run(ctx, now)
	n.next = n.nextAfter(now)
}

func (n *Nightly) run(ctx context.Context, now time.Time) {
	path, err := db.Snapshot(ctx, n.DB, n.Dir, now)
	if err != nil {
		n.Log.Error("snapshot failed", "err", err)
		return
	}
	n.Log.Info("snapshot written", "path", path)
	removed, err := db.Prune(n.Dir, n.Retention, now)
	for _, p := range removed {
		n.Log.Info("snapshot pruned", "path", p)
	}
	if err != nil {
		n.Log.Error("snapshot prune failed", "err", err)
	}
	if n.Photos == "" {
		return
	}
	copied, deleted, err := Photos(n.Dir, n.Photos, now)
	if err != nil {
		n.Log.Error("copying photos failed", "err", err)
	}
	if copied+deleted > 0 {
		n.Log.Info("photos copied", "files", copied, "deleted", deleted)
	}
}

// Photos copies the new photos in the folder from to the backup folder dir,
// and deletes its copies of those no snapshot there can need. It returns
// how many files it copied and deleted.
func Photos(dir, from string, now time.Time) (copied, deleted int, err error) {
	if copied, err = photos.Copy(PhotosIn(dir), from); err != nil {
		return copied, 0, err
	}
	snaps, err := db.ListSnapshots(dir, now.Location())
	if err != nil || len(snaps) == 0 {
		return copied, 0, err
	}
	deleted, err = photos.Trim(PhotosIn(dir), from, snaps[len(snaps)-1].Taken, now)
	return copied, deleted, err
}

func (n *Nightly) nextAfter(t time.Time) time.Time {
	// Where clocks skip midnight, tomorrow at 0:30 can come out as tonight
	// at 23:30: look on until it's later.
	for day := t.Day(); ; day++ {
		if next := time.Date(t.Year(), t.Month(), day, n.Hour, n.Min, 0, 0, t.Location()); next.After(t) {
			return next
		}
	}
}

func (n *Nightly) now() time.Time {
	if n.Now != nil {
		return n.Now()
	}
	return time.Now()
}

// PhotosIn is where a backup folder has the photos.
func PhotosIn(dir string) string { return filepath.Join(dir, "photos") }
