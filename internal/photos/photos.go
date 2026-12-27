// Package photos keeps the pictures people add, for whichever section
// they are added in: small JPEGs in a folder, under names that say
// nothing. What one is of, and what is said about it, is in that section's
// tables.
package photos

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"image/jpeg"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/words"
)

var (
	// ErrImage is returned for a file that isn't a picture the app can
	// read.
	ErrImage = errors.New("not a picture the app can read")
	// ErrTooBig is returned for one that would take too much memory.
	ErrTooBig = errors.New("too large a picture")
)

// Path is where the app serves them.
const Path = "/photos/"

// Files is the folder they're in.
type Files struct {
	Dir string

	mu sync.Mutex // held to look at a file's age and then delete or renew it
}

// A File is a picture that's kept.
type File struct {
	Name string
	W, H int
}

// URL is the picture's address, and Thumb that of a small square one.
func (f File) URL() string   { return Path + f.Name }
func (f File) Thumb() string { return Path + thumb(f.Name) }

// Markdown shows the picture in a text of the export, from where root is
// the way to its folder.
func (f File) Markdown(root, caption string) string {
	if caption == "" {
		caption = "Photo"
	}
	return "![" + words.MarkdownLabel(caption) + "](" + root + Path + f.Name + ")"
}

// names are those Save gives: random, so that an address says nothing.
var names = regexp.MustCompile(`^[a-z2-7]{26}(-t)?\.jpg$`)

const thumbSuffix = "-t.jpg"

func thumb(name string) string { return strings.TrimSuffix(name, ".jpg") + thumbSuffix }

// Save keeps a picture: made small, upright, and without anything else
// its file said, such as where it was taken.
func (s *Files) Save(from io.Reader) (File, error) {
	photo, small, size, err := shrink(from)
	if err != nil {
		return File{}, err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return File{}, err
	}
	f := File{Name: strings.ToLower(rand.Text()) + ".jpg", W: size.X, H: size.Y}
	if err := errors.Join(put(s.Dir, f.Name, photo), put(s.Dir, thumb(f.Name), small)); err != nil {
		s.Drop(f)
		return File{}, err
	}
	return f, nil
}

// File is the picture kept under name, for something to have. It counts as
// new, so that Prune leaves it alone while that's being saved.
func (s *Files) File(name string) (File, error) {
	if !names.MatchString(name) || strings.HasSuffix(name, thumbSuffix) {
		return File{}, fs.ErrNotExist
	}
	if err := s.renew(name, thumb(name)); err != nil {
		return File{}, err
	}
	f, err := os.Open(filepath.Join(s.Dir, name)) // #nosec G703 -- it matched names
	if err != nil {
		return File{}, err
	}
	defer f.Close()
	cfg, err := jpeg.DecodeConfig(f)
	return File{Name: name, W: cfg.Width, H: cfg.Height}, err
}

// Renew makes the pictures in a folder as good as new, for Prune to leave
// them a day: the database may be about to be another one again.
func Renew(dir string) error {
	files, err := kept(dir)
	for _, f := range files {
		if now := os.Chtimes(filepath.Join(dir, f.Name()), time.Time{}, time.Now()); !errors.Is(now, fs.ErrNotExist) {
			err = errors.Join(err, now)
		}
	}
	return err
}

func (s *Files) renew(names ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range names {
		if err := os.Chtimes(filepath.Join(s.Dir, name), time.Time{}, time.Now()); err != nil {
			return err
		}
	}
	return nil
}

// writing are the names of those that are being written.
var writing = regexp.MustCompile(`^[a-z2-7]{26}(-t)?\.jpg\.\d+\.tmp$`)

// put writes a picture under another name, of its own, and gives it the
// one it's to have once it's all on the disk, so that whoever finds one
// finds all of it, also when two write the same.
func put(dir, name string, body []byte) error {
	f, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(f.Name()) // at worst it takes up space
		return err
	}
	// Best effort, as for a snapshot: not every filesystem can.
	if d, err := os.Open(dir); err == nil { // #nosec G304 -- the folder they're in
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// Drop deletes pictures that were saved for something that then wasn't.
// One that anything was ever written about stays, because taking it off a
// recipe can be undone.
func (s *Files) Drop(files ...File) {
	for _, f := range files {
		for _, name := range f.Files() {
			_ = os.Remove(filepath.Join(s.Dir, name)) // at worst it takes up space
		}
	}
}

// ServeHTTP serves a picture. One never changes, so browsers may keep it.
func (s *Files) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, Path)
	if !names.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	if _, err := fs.Stat(os.DirFS(s.Dir), name); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFileFS(w, r, os.DirFS(s.Dir), name) // #nosec G703 -- it matched names
}

// Named are the pictures a text names, such as a stored row.
func Named(text string) []File {
	var out []File
	for _, name := range mentioned.FindAllString(text, -1) {
		out = append(out, File{Name: name})
	}
	return out
}

// mentioned finds their names.
var mentioned = regexp.MustCompile(`\b[a-z2-7]{26}\.jpg\b`)

// Files are the names of what's kept of a picture.
func (f File) Files() []string { return []string{f.Name, thumb(f.Name)} }

// Open opens one of a picture's Files.
func (s *Files) Open(name string) (*os.File, error) {
	if !names.MatchString(name) {
		return nil, fs.ErrNotExist
	}
	return os.Open(filepath.Join(s.Dir, name)) // #nosec G304 -- it matched names
}

// Prune deletes pictures nothing ever had, such as ones shared to the app
// and never said what of, a day after they came or were last looked at. It
// also deletes those that something had and no undo can bring back. It
// returns how many files it deleted.
func (s *Files) Prune(ctx context.Context, d *sql.DB, now time.Time) (int, error) {
	files, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	had, err := Had(ctx, d)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range files {
		if had[f.Name()] || !names.MatchString(f.Name()) && !writing.MatchString(f.Name()) {
			continue
		}
		gone, err := s.expire(f.Name(), now.Add(-24*time.Hour))
		if err != nil {
			return n, err
		}
		if gone {
			n++
		}
	}
	return n, nil
}

// RenewUndoable gives those that only an undo could bring back a day from now, for
// a backup that names one to copy it if that undo is about to be forgotten.
func (s *Files) RenewUndoable(ctx context.Context, d *sql.DB) error {
	undoable, err := Had(ctx, d)
	if err != nil {
		return err
	}
	has, err := inRows(ctx, d, nil)
	if err != nil {
		return err
	}
	for name := range undoable {
		if has[name] {
			continue
		}
		if now := s.renew(name); !errors.Is(now, fs.ErrNotExist) {
			err = errors.Join(err, now)
		}
	}
	return err
}

// Had is the files of the pictures that something has, or had and an undo
// can bring back: those that the household's rows and the change log name.
// d may be a snapshot from before some of the tables.
func Had(ctx context.Context, d *sql.DB) (map[string]bool, error) {
	return inRows(ctx, d, []string{`SELECT coalesce(before, '') || coalesce(after, '') AS row FROM change_log`})
}

// inRows is the files of the pictures that the household's rows name, or
// those that these queries give as row.
func inRows(ctx context.Context, d *sql.DB, in []string) (map[string]bool, error) {
	tx, err := d.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}) // none goes from one to the other meanwhile
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, t := range db.Audited() {
		cols, err := db.Columns(ctx, tx, t)
		if err != nil {
			return nil, err
		}
		if len(cols) == 0 {
			continue
		}
		in = append(in, `SELECT `+db.RowJSON("t", cols)+` AS row FROM `+db.QuoteIdent(t)+` t`)
	}
	rows, err := db.Collect(ctx, tx, func(r *sql.Rows, row *string) error { return r.Scan(row) },
		`SELECT row FROM (`+strings.Join(in, " UNION ALL ")+`) WHERE row LIKE '%.jpg%'`)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, row := range rows {
		for _, f := range Named(row) {
			out[f.Name], out[thumb(f.Name)] = true, true
		}
	}
	return out, nil
}

// expire deletes a file that's older than a time.
func (s *Files) expire(name string, before time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	file := filepath.Join(s.Dir, name)
	fi, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) || err == nil && fi.ModTime().After(before) {
		return false, nil // gone already, or something may be about to have it
	}
	if err != nil {
		return false, err
	}
	return true, os.Remove(file) // #nosec G703 -- a name from the folder
}

// Copy puts what's in the folder from and not in to there, or there but
// not whole: photos are added and never change. One it can't copy doesn't
// stop it. It returns how many files it copied.
func Copy(to, from string) (int, error) {
	files, err := kept(from)
	if err != nil {
		return 0, err
	}
	n := 0
	var failed []error
	for _, f := range files {
		same, err := whole(to, f)
		if err == nil && !same {
			if err = copyFile(to, from, f.Name()); err == nil {
				n++
			}
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) { // or it was deleted meanwhile
			failed = append(failed, err)
		}
	}
	return n, errors.Join(failed...)
}

func copyFile(to, from, name string) error {
	body, err := os.ReadFile(filepath.Join(from, name)) // #nosec G304 -- it matched names
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	return put(to, name, body)
}

// Shown are the pictures that something has now: each section says in the
// file column of its _photos table what it has. The database may be from
// before any of them.
func Shown(ctx context.Context, q db.Querier) ([]File, error) { return files(ctx, q, false) }

// files are those, and with had also those that something had and an undo
// can bring back, which are in the change log.
func files(ctx context.Context, q db.Querier, had bool) ([]File, error) {
	tables, err := db.Collect(ctx, q, func(r *sql.Rows, s *string) error { return r.Scan(s) }, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name LIKE '%!_photos' ESCAPE '!' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []File
	for _, t := range tables {
		query, args := `SELECT file FROM `+db.QuoteIdent(t)+` ORDER BY id`, []any(nil)
		if had {
			query, args = `SELECT file FROM `+db.QuoteIdent(t)+` UNION
				SELECT coalesce(before, after) ->> '$.file' FROM change_log WHERE table_name = ? ORDER BY file`, []any{t}
		}
		files, err := db.Collect(ctx, q, func(r *sql.Rows, f *File) error { return r.Scan(&f.Name) }, query, args...)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	return out, nil
}

// Missing are the files of the pictures that something has, or had and an
// undo can bring back, that aren't in dir.
func Missing(ctx context.Context, d *sql.DB, dir string) ([]string, error) {
	files, err := files(ctx, d, true)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range files {
		for _, name := range f.Files() {
			if fi, err := os.Stat(filepath.Join(dir, name)); errors.Is(err, fs.ErrNotExist) || err == nil && (fi.Size() == 0 || !fi.Mode().IsRegular()) {
				out = append(out, name)
			} else if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// Trim deletes the copies in to of pictures that are no longer in the
// folder from and that nothing kept needs, which needed says when there are
// any. It returns how many it deleted.
func Trim(to, from string, needed func() (map[string]bool, error)) (int, error) {
	files, err := kept(to)
	if err != nil {
		return 0, err
	}
	if _, err := os.Stat(from); err != nil {
		return 0, nil // more likely lost than emptied
	}
	var gone []string
	for _, f := range files {
		if _, err := os.Stat(filepath.Join(from, f.Name())); errors.Is(err, fs.ErrNotExist) {
			gone = append(gone, f.Name())
		} else if err != nil {
			return 0, err
		}
	}
	if len(gone) == 0 {
		return 0, nil
	}
	need, err := needed()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, name := range gone {
		if need[name] {
			continue
		}
		err := os.Remove(filepath.Join(to, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue // another backup under way deleted it
		}
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Uncopied is how many of the pictures in the folder from were there
// before a time and still aren't in to.
func Uncopied(to, from string, before time.Time) (int, error) {
	files, err := kept(from)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range files {
		same, err := whole(to, f)
		if err != nil {
			return n, err
		}
		if fi, err := f.Info(); !same && err == nil && fi.ModTime().Before(before) {
			n++
		}
	}
	return n, nil
}

// kept are the pictures in a folder, which may not be there yet.
func kept(dir string) (out []fs.DirEntry, err error) {
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	for _, f := range files {
		if names.MatchString(f.Name()) && f.Type().IsRegular() {
			out = append(out, f)
		}
	}
	return out, err
}

// whole says whether a folder has a picture, all of it: one that was cut
// short is replaced, and never replaces a longer one. One that was deleted
// since its folder was read is done with.
func whole(dir string, f fs.DirEntry) (bool, error) {
	want, err := f.Info()
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	got, err := os.Stat(filepath.Join(dir, f.Name()))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && got.Mode().IsRegular() && got.Size() >= want.Size(), err
}
