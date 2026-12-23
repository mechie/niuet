package backup

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/db/dbtest"
)

func newNightly(t *testing.T, clock *time.Time) *Nightly {
	t.Helper()
	d := dbtest.Migrated(t)
	return &Nightly{
		DB: d, Dir: t.TempDir(), Hour: 3, Min: 30,
		Retention: db.Retention{Daily: 3, Monthly: 0},
		Log:       slog.New(slog.DiscardHandler),
		Now:       func() time.Time { return *clock },
	}
}

func count(t *testing.T, n *Nightly) int {
	t.Helper()
	snaps, err := db.ListSnapshots(n.Dir, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	return len(snaps)
}

func TestNightly(t *testing.T) {
	t.Parallel()
	clock := time.Date(2026, 10, 24, 14, 0, 0, 0, time.UTC)
	n := newNightly(t, &clock)

	n.Start(t.Context())
	if got := count(t, n); got != 1 {
		t.Fatalf("no catch-up snapshot at start: %d", got)
	}
	if want := time.Date(2026, 10, 25, 3, 30, 0, 0, time.UTC); !n.next.Equal(want) {
		t.Errorf("next %v, want %v", n.next, want)
	}

	// Restarting soon after doesn't take another.
	clock = clock.Add(time.Hour)
	n.Start(t.Context())
	if got := count(t, n); got != 1 {
		t.Errorf("restart took another snapshot: %d", got)
	}

	clock = time.Date(2026, 10, 25, 3, 29, 0, 0, time.UTC)
	n.Tick(t.Context())
	if got := count(t, n); got != 1 {
		t.Errorf("ran early: %d", got)
	}
	// Five nights; retention 3 days.
	for d := range 5 {
		clock = time.Date(2026, 10, 25+d, 3, 30, 20, 0, time.UTC)
		n.Tick(t.Context())
		n.Tick(t.Context()) // a second tick in the same minute does nothing
	}
	if got := count(t, n); got != 3 {
		t.Errorf("%d snapshots after pruning, want 3", got)
	}
}

// Starting catches up only when the newest snapshot is a day old. Pruning
// keeps one a day, so the newest one's time tells whether it did.
func TestStartCatchesUp(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 10, 24, 14, 0, 0, 0, time.UTC)
	for after, want := range map[time.Duration]bool{
		time.Hour: false, 24*time.Hour - time.Second: false, 24 * time.Hour: true, 48 * time.Hour: true,
	} {
		clock := first
		n := newNightly(t, &clock)
		n.Start(t.Context())
		clock = first.Add(after)
		n.Start(t.Context())
		snaps, err := db.ListSnapshots(n.Dir, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		if took := snaps[0].Taken.Equal(clock); took != want {
			t.Errorf("started %v after the last snapshot: took one %v, want %v", after, took, want)
		}
	}
}

func TestNightlyAfterSleep(t *testing.T) {
	t.Parallel()
	clock := time.Date(2026, 10, 24, 14, 0, 0, 0, time.UTC)
	n := newNightly(t, &clock)
	n.Start(t.Context())
	// The host slept through two scheduled runs: one snapshot on waking.
	clock = time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)
	n.Tick(t.Context())
	n.Tick(t.Context())
	if got := count(t, n); got != 2 {
		t.Errorf("%d snapshots, want 2", got)
	}
	if want := time.Date(2026, 10, 28, 3, 30, 0, 0, time.UTC); !n.next.Equal(want) {
		t.Errorf("next %v, want %v", n.next, want)
	}
}

func TestNextAfterDST(t *testing.T) {
	t.Parallel()
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	n := &Nightly{Hour: 3, Min: 30}
	// Clocks go back on 2026-11-01; the run is still at 03:30 local.
	got := n.nextAfter(time.Date(2026, 10, 31, 4, 0, 0, 0, loc))
	if want := time.Date(2026, 11, 1, 3, 30, 0, 0, loc); !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// In Santiago 2026-09-06 starts at 1:00: there's no 0:30 that day.
func TestNextAfterMissingMidnight(t *testing.T) {
	t.Parallel()
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	n := &Nightly{Hour: 0, Min: 30}
	at := time.Date(2026, 9, 5, 23, 45, 0, 0, loc)
	if got, want := n.nextAfter(at), time.Date(2026, 9, 7, 0, 30, 0, 0, loc); !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseClock(t *testing.T) {
	t.Parallel()
	if h, m, err := ParseClock("03:30"); err != nil || h != 3 || m != 30 {
		t.Errorf("got %d:%d %v", h, m, err)
	}
	for _, bad := range []string{"25:00", "03:60", "0330", ""} {
		if _, _, err := ParseClock(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Photos are copied along with each snapshot, once.
func TestNightlyPhotos(t *testing.T) {
	t.Parallel()
	clock := time.Date(2026, 10, 24, 3, 30, 0, 0, time.UTC)
	n := newNightly(t, &clock)
	n.Photos = t.TempDir()
	var logs bytes.Buffer
	n.Log = slog.New(slog.NewTextHandler(&logs, nil))
	logged := func(want string) {
		t.Helper()
		var got string
		for line := range strings.Lines(logs.String()) {
			if _, about, ok := strings.Cut(line, " msg="); ok && strings.Contains(about, "photos") {
				got += about
			}
		}
		logs.Reset()
		if got != want {
			t.Errorf("logged %q, want %q", got, want)
		}
	}
	if copied, deleted, err := Photos(n.Dir, n.Photos, clock); copied+deleted != 0 || err != nil { // and no snapshots
		t.Errorf("%d copied and %d deleted of none: %v", copied, deleted, err)
	}
	const photo = "abcdefghijklmnopqrstuvwxyz.jpg"
	if err := os.WriteFile(filepath.Join(n.Photos, photo), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	n.Start(t.Context())
	if got, err := os.ReadFile(filepath.Join(n.Dir, "photos", photo)); string(got) != "x" {
		t.Errorf("the copy: %q (%v)", got, err)
	}
	logged("\"photos copied\" files=1 deleted=0\n")

	// Once it's gone and so is every snapshot from when it was there.
	if err := os.Remove(filepath.Join(n.Photos, photo)); err != nil {
		t.Fatal(err)
	}
	copied := func() bool {
		_, err := os.Stat(filepath.Join(n.Dir, "photos", photo))
		return err == nil
	}
	old := clock.AddDate(-1, 0, 0)
	if err := os.Chtimes(filepath.Join(n.Dir, "photos", photo), old, old); err != nil {
		t.Fatal(err)
	}
	first, err := db.ListSnapshots(n.Dir, time.UTC)
	if err != nil || len(first) != 1 {
		t.Fatal(first, err)
	}
	older := filepath.Join(n.Dir, "niuet-20251101-033000Z.sqlite3")
	if err := os.WriteFile(older, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, deleted, err := Photos(n.Dir, n.Photos, clock); deleted != 0 || err != nil || !copied() {
		t.Errorf("deleted %d (%v) that a snapshot may name", deleted, err)
	}
	if err := os.Remove(older); err != nil {
		t.Fatal(err)
	}
	clock = clock.AddDate(0, 0, 1)
	n.Tick(t.Context())
	if copied() {
		t.Error("the copy is still there")
	}
	logged("\"photos copied\" files=0 deleted=1\n")
	clock = clock.AddDate(0, 0, 1)
	n.Tick(t.Context())
	logged("")
	n.Photos = filepath.Join(n.Photos, photo) // no folder
	if err := os.WriteFile(n.Photos, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	clock = clock.AddDate(0, 0, 1)
	n.Tick(t.Context())
	if !strings.Contains(logs.String(), "copying photos failed") {
		t.Error("it says nothing when they can't be copied")
	}
}
