package cooking

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/ncruces/go-sqlite3"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
)

// A Photo is a picture someone added to a recipe, or to one cook of it.
type Photo struct {
	ID int64
	photos.File
	Cook    int64 // 0: of the recipe
	Caption string
	Who     string // "": nobody is named
	At      time.Time
}

const photoColumns = `p.id, p.file, p.width, p.height, coalesce(p.cook_id, 0), p.caption, coalesce(u.display_name, ''), p.created_at`

func scanPhoto(r interface{ Scan(...any) error }, p *Photo, more ...any) error {
	var at string
	err := r.Scan(append([]any{&p.ID, &p.Name, &p.W, &p.H, &p.Cook, &p.Caption, &p.Who, &at}, more...)...)
	p.At = parseTime(at)
	return err
}

// pictures are the photos a condition on p picks, oldest first.
func pictures(ctx context.Context, q db.Querier, where string, args ...any) ([]Photo, error) {
	return db.Collect(ctx, q, func(r *sql.Rows, p *Photo) error { return scanPhoto(r, p) },
		`SELECT `+photoColumns+` FROM cooking_photos p LEFT JOIN users u ON u.id = p.user_id WHERE `+where+` ORDER BY p.id`, args...) // #nosec G202 -- the caller's constant
}

// Photo is the photo with an ID, the recipe it's of, and whether it's
// that one's cover.
func (s *Store) Photo(ctx context.Context, id int64) (p Photo, of Named, cover bool, err error) {
	return loadPhoto(ctx, s.House.DB, id)
}

func loadPhoto(ctx context.Context, q db.Querier, id int64) (p Photo, of Named, cover bool, err error) {
	ps, err := db.Collect(ctx, q, func(r *sql.Rows, p *Photo) error { return scanPhoto(r, p, &of.ID, &of.Title, &cover) },
		`SELECT `+photoColumns+`, r.id, r.title, r.cover_id IS p.id FROM cooking_photos p JOIN cooking_recipes r ON r.id = p.recipe_id
			LEFT JOIN users u ON u.id = p.user_id WHERE p.id = ?`, id)
	if err == nil && len(ps) == 0 {
		err = house.ErrNotFound
	}
	if err != nil {
		return p, of, false, err
	}
	return ps[0], of, cover, nil
}

// errPhotoTaken is returned for a picture something already has.
var errPhotoTaken = errors.New("a photo that is already somewhere")

// AddPhotos adds pictures to a recipe, or to a cook of it; 0: none.
func (s *Store) AddPhotos(ctx context.Context, by house.By, recipe, cook int64, files []photos.File) (action int64, err error) {
	return s.House.Do(ctx, by, "photo.add", "", func(a *house.Act) error {
		var err error
		if a.Subject, err = title(ctx, a, recipe); err != nil {
			return err
		}
		return addPhotos(ctx, a, recipe, cook, files)
	})
}

// addPhotos adds pictures to a recipe, or to a cook of it. The first is
// the cover of a recipe without one, unless its drawing was picked.
func addPhotos(ctx context.Context, a *house.Act, recipe, cook int64, files []photos.File) error {
	for _, f := range files {
		res, err := a.ExecContext(ctx, `INSERT INTO cooking_photos (recipe_id, cook_id, file, width, height, user_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			recipe, null(cook), f.Name, f.W, f.H, null(a.By.User), stamp(a))
		if errors.Is(err, sqlite3.CONSTRAINT_UNIQUE) {
			return errPhotoTaken
		}
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := a.ExecContext(ctx, `UPDATE cooking_recipes SET cover_id = ?1 WHERE id = ?2 AND cover_id IS NULL AND drawn = 0`, id, recipe); err != nil {
			return err
		}
	}
	return nil
}

// Caption changes what is said about a photo, from what it was: if someone
// else changed it since, it's refused with house.ErrChanged.
func (s *Store) Caption(ctx context.Context, by house.By, photo int64, was, caption string) (action int64, err error) {
	caption = line(caption)
	return s.onPhoto(ctx, by, "photo.edit", photo, func(a *house.Act, _ int64) error {
		var now string
		if err := a.QueryRowContext(ctx, `SELECT caption FROM cooking_photos WHERE id = ?`, photo).Scan(&now); err != nil {
			return err
		}
		if now == caption {
			return nil
		}
		if now != was {
			return house.ErrChanged
		}
		_, err := a.ExecContext(ctx, `UPDATE cooking_photos SET caption = ? WHERE id = ?`, caption, photo)
		return err
	})
}

// Cover shows a photo in place of its recipe's drawing, or the drawing
// again.
func (s *Store) Cover(ctx context.Context, by house.By, photo int64, on bool) (action int64, err error) {
	return s.onPhoto(ctx, by, "photo.cover", photo, func(a *house.Act, recipe int64) error {
		if !on {
			_, err := a.ExecContext(ctx, `UPDATE cooking_recipes SET cover_id = NULL, drawn = 1 WHERE cover_id = ?`, photo)
			return err
		}
		_, err := a.ExecContext(ctx, `UPDATE cooking_recipes SET cover_id = ?1, drawn = 0 WHERE id = ?2 AND cover_id IS NOT ?1`, photo, recipe)
		return err
	})
}

// RemovePhoto takes a photo off its recipe.
func (s *Store) RemovePhoto(ctx context.Context, by house.By, photo int64) (action int64, err error) {
	return s.onPhoto(ctx, by, "photo.remove", photo, func(a *house.Act, _ int64) error {
		return removePhotos(ctx, a, `id = ?`, photo)
	})
}

func (s *Store) onPhoto(ctx context.Context, by house.By, kind string, photo int64, do func(a *house.Act, recipe int64) error) (int64, error) {
	return s.House.Do(ctx, by, kind, "", func(a *house.Act) error {
		_, of, _, err := loadPhoto(ctx, a, photo)
		if err != nil {
			return err
		}
		a.Subject = of.Title
		return do(a, of.ID)
	})
}

// removePhotos removes the photos a condition picks. The files stay, for
// an undo.
func removePhotos(ctx context.Context, a *house.Act, where string, arg int64) error {
	_, err := a.ExecContext(ctx, `UPDATE cooking_recipes SET cover_id = NULL WHERE cover_id IN (SELECT id FROM cooking_photos WHERE `+where+`)`, arg) // #nosec G202 -- the caller's constant
	if err != nil {
		return err
	}
	_, err = a.ExecContext(ctx, `DELETE FROM cooking_photos WHERE `+where, arg) // #nosec G202 -- the caller's constant
	return err
}
