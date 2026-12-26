package notes

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/words"
)

// A Photo is a picture someone added to a note. It's of the note, not of
// one of its versions.
type Photo struct {
	ID, Note int64
	photos.File
	Caption string
	By      string // who added it; "": nobody is named
	At      time.Time
}

// Page is where the photo is to look at.
func (p Photo) Page() string { return fmt.Sprintf("%s/photos/%d", noteURL(p.Note), p.ID) }

// pictures are the photos a condition on p picks, oldest first.
func pictures(ctx context.Context, q db.Querier, where string, args ...any) ([]Photo, error) {
	return db.Collect(ctx, q, func(r *sql.Rows, p *Photo) error {
		var at string
		err := r.Scan(&p.ID, &p.Note, &p.Name, &p.W, &p.H, &p.Caption, &p.By, &at)
		p.At, _ = time.Parse(time.RFC3339, at) // db.Time wrote it
		return err
	}, `SELECT p.id, p.note_id, p.file, p.width, p.height, p.caption, coalesce(u.display_name, ''), p.created_at
		FROM notes_photos p LEFT JOIN users u ON u.id = p.user_id WHERE `+where+` ORDER BY p.id`, args...) // #nosec G202 -- the caller's constant
}

// Photo is a photo of a note.
func (s *Store) Photo(ctx context.Context, note, id int64) (Photo, error) {
	return photo(ctx, s.House.DB, note, id)
}

func photo(ctx context.Context, q db.Querier, note, id int64) (Photo, error) {
	ps, err := pictures(ctx, q, `p.id = ? AND p.note_id = ?`, id, note)
	if err == nil && len(ps) == 0 {
		err = house.ErrNotFound
	}
	if err != nil {
		return Photo{}, err
	}
	return ps[0], nil
}

// AddPhotos adds pictures to a note.
func (s *Store) AddPhotos(ctx context.Context, by house.By, id int64, files []photos.File) (action int64, err error) {
	return s.onPhotos(ctx, by, "note.photo.add", id, func(a *house.Act) error {
		for _, f := range files {
			if _, err := a.ExecContext(ctx, `INSERT INTO notes_photos (note_id, file, width, height, user_id, created_at) VALUES (?, ?, ?, ?, nullif(?, 0), ?)`,
				id, f.Name, f.W, f.H, a.By.User, db.Time(a.At)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Caption changes what is said about a photo, from what it was: if
// someone else changed it since, it's refused with house.ErrChanged.
func (s *Store) Caption(ctx context.Context, by house.By, id, of int64, was, caption string) (action int64, err error) {
	caption = words.Line(caption)
	return s.onPhotos(ctx, by, "note.photo.edit", id, func(a *house.Act) error {
		p, err := photo(ctx, a, id, of)
		if err != nil || p.Caption == caption {
			return err
		}
		if p.Caption != was {
			return house.ErrChanged
		}
		_, err = a.ExecContext(ctx, `UPDATE notes_photos SET caption = ? WHERE id = ?`, caption, of)
		return err
	})
}

// RemovePhoto takes a photo off its note. The file stays, for an undo.
func (s *Store) RemovePhoto(ctx context.Context, by house.By, id, of int64) (action int64, err error) {
	return s.onPhotos(ctx, by, "note.photo.remove", id, func(a *house.Act) error {
		if _, err := photo(ctx, a, id, of); err != nil {
			return err
		}
		_, err := a.ExecContext(ctx, `DELETE FROM notes_photos WHERE id = ?`, of)
		return err
	})
}

func (s *Store) onPhotos(ctx context.Context, by house.By, kind string, id int64, do func(a *house.Act) error) (int64, error) {
	return s.House.Do(ctx, by, kind, "", func(a *house.Act) error {
		n, err := note(ctx, a, id, 0)
		if err != nil {
			return err
		}
		a.Subject = n.Title
		return do(a)
	})
}

func (s *pages) photoAdd(w http.ResponseWriter, r *http.Request) {
	to, sent := noteURL(noteID(r))+"#photos", s.sent.Of(r)
	sent.Lock()
	defer sent.Unlock()
	if sent.Saved {
		s.did(w, r, sent.Action, nil, to)
		return
	}
	files, err := s.SavePhotos(r, "photos")
	if err == nil && len(files) == 0 {
		err = house.Invalid("photos", "error.photo_none")
	}
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	sent.Action, err = s.AddPhotos(r.Context(), s.By(r), noteID(r), files)
	if sent.Saved = err == nil; !sent.Saved {
		s.Photos.Drop(files...)
	}
	s.did(w, r, sent.Action, err, to)
}

// photoPage is a photo to look at, and what can be done with it.
type photoPage struct {
	Photo
	On string // when it was added
}

func photoID(r *http.Request) int64 {
	id, _ := web.PathID(r, "photo")
	return id
}

func (s *pages) photoOpen(w http.ResponseWriter, r *http.Request) {
	n, err := s.Note(r.Context(), noteID(r), 0)
	var d photoPage
	if err == nil {
		d.Photo, err = s.Photo(r.Context(), n.ID, photoID(r))
	}
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	p := s.Printer(r)
	d.On = p.Date(fuzzy.DayOf(d.At.In(s.Today(r).Location())))
	s.Render(w, r, http.StatusOK, "notes/photo", &web.Page{
		Title: p.T("photo.of", n.Title), Tab: home, Data: d, Back: &web.Link{URL: noteURL(n.ID), Label: n.Title},
	})
}

// photoSave removes a photo, if that's the button tapped, or else saves
// its caption.
func (s *pages) photoSave(w http.ResponseWriter, r *http.Request) {
	id, of := noteID(r), photoID(r)
	if r.PostForm.Has("remove") {
		action, err := s.RemovePhoto(r.Context(), s.By(r), id, of)
		s.did(w, r, action, err, noteURL(id))
		return
	}
	_, err := s.Photo(r.Context(), id, of)
	var action int64
	if was, caption := r.PostForm.Get("was"), r.PostForm.Get("caption"); err == nil && caption != was { // or it would undo what someone else wrote meanwhile
		action, err = s.Caption(r.Context(), s.By(r), id, of, was, caption)
	}
	s.did(w, r, action, err, noteURL(id))
}
