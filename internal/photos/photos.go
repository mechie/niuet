// Package photos keeps the pictures people add, for whichever section
// they are added in: small JPEGs in a folder, under names that say
// nothing. Which recipe or cook one is of, and what is said about it, is
// in that section's tables.
package photos

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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
type Files struct{ Dir string }

// A File is a picture that's kept.
type File struct {
	Name string
	W, H int
}

// URL is the picture's address, and Thumb that of a small square one.
func (f File) URL() string   { return Path + f.Name }
func (f File) Thumb() string { return Path + thumb(f.Name) }

// names are those Save gives: random, so that an address says nothing.
var names = regexp.MustCompile(`^[a-z2-7]{26}(-t)?\.jpg$`)

func thumb(name string) string { return strings.TrimSuffix(name, ".jpg") + "-t.jpg" }

// Save keeps a picture: made small, upright, and without anything else
// its file said, such as where it was taken.
func (s *Files) Save(body []byte) (File, error) {
	photo, small, size, err := shrink(body)
	if err != nil {
		return File{}, err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return File{}, err
	}
	f := File{Name: strings.ToLower(rand.Text()) + ".jpg", W: size.X, H: size.Y}
	if err := errors.Join(s.write(f.Name, photo), s.write(thumb(f.Name), small)); err != nil {
		s.Drop(f)
		return File{}, err
	}
	return f, nil
}

func (s *Files) write(name string, body []byte) error {
	f, err := os.OpenFile(filepath.Join(s.Dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- a name Save made
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	return errors.Join(err, f.Sync(), f.Close())
}

// Drop deletes pictures that were saved for something that then wasn't.
// One that anything was ever written about stays, because taking it off a
// recipe can be undone.
func (s *Files) Drop(files ...File) {
	for _, f := range files {
		for _, name := range []string{f.Name, thumb(f.Name)} {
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

// Copy puts what's in the folder from and not in to there: photos are
// added and never change, so a backup of them only grows. It returns how
// many files it copied.
func Copy(to, from string) (int, error) {
	files, err := os.ReadDir(from)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range files {
		if !names.MatchString(f.Name()) || !f.Type().IsRegular() {
			continue
		}
		if _, err := os.Stat(filepath.Join(to, f.Name())); err == nil {
			continue
		}
		body, err := os.ReadFile(filepath.Join(from, f.Name())) // #nosec G304 -- it matched names
		if err != nil {
			return n, err
		}
		if err := os.MkdirAll(to, 0o700); err != nil {
			return n, err
		}
		tmp := filepath.Join(to, f.Name()+".tmp")
		if err := os.WriteFile(tmp, body, 0o600); err != nil { // #nosec G703 -- as above
			return n, err
		}
		if err := os.Rename(tmp, filepath.Join(to, f.Name())); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
