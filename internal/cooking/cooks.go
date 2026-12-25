package cooking

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
)

// CookLog is what someone writes down about a cook.
type CookLog struct {
	Version int // the one they made; 0: the newest
	On      fuzzy.Date
	By      []int64 // who cooked
	Changes string
	Notes   string
	// What each person thought of it. Nobody has two.
	Ratings []Rating
	// before is, when nobody gave the day, the one it would have been a
	// moment ago: the same told again after midnight.
	before fuzzy.Date
}

func (l CookLog) clean() (CookLog, error) {
	on, err := fuzzy.Parse(string(l.On))
	if err != nil {
		return l, invalid("on", "cooking.error.date")
	}
	l.On = on
	l.Changes, l.Notes = text(l.Changes), text(l.Notes)
	for i, r := range l.Ratings {
		if r.Score < 1 || r.Score > 10 || slices.ContainsFunc(l.Ratings[:i], func(o Rating) bool { return o.User == r.User }) {
			return l, invalid("rating", "cooking.error.rating")
		}
	}
	return l, nil
}

// LogCook records a cook of a recipe. A queued recipe stops being one: it
// becomes a keeper if it was rated four stars or more, and one to retry
// otherwise.
func (s *Store) LogCook(ctx context.Context, by house.By, recipe int64, l CookLog) (cook, action int64, err error) {
	done, err := s.logCook(ctx, by, recipe, l, false)
	return done.cook.ID, done.action, err
}

// logged is what logging a cook did: the cook, and its recipe just before
// and after.
type logged struct {
	action   int64
	cook     Cook
	was, now Recipe
}

// logCook is LogCook. With once, one that's there already is left as it is,
// for the same said again: action is 0, and cook is that one.
func (s *Store) logCook(ctx context.Context, by house.By, recipe int64, l CookLog, once bool) (out logged, err error) {
	if l, err = l.clean(); err != nil {
		return logged{}, err
	}
	out.action, err = s.House.Do(ctx, by, "cook.log", "", func(a *house.Act) error {
		r, err := load(ctx, a, recipe, 0)
		if err != nil {
			return err
		}
		a.Subject, out.was = r.Title, r
		if l.Version == 0 {
			l.Version = r.Current
		}
		if once {
			if out.cook, err = told(ctx, a, recipe, l); out.cook.ID != 0 || err != nil {
				return err
			}
		}
		res, err := a.ExecContext(ctx, `INSERT INTO cooking_cooks (revision_id, created_at) SELECT id, ? FROM cooking_revisions WHERE recipe_id = ? AND number = ?`,
			stamp(a), recipe, l.Version)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return cmpErr(err, house.ErrNotFound)
		}
		cook, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if err := saveCook(ctx, a, cook, l); err != nil {
			return err
		}
		if r.Status == Queued {
			status := ToRetry
			if average(l.Ratings) >= 8 {
				status = Keeper
			}
			if _, err := a.ExecContext(ctx, `UPDATE cooking_recipes SET status = ? WHERE id = ?`, status, recipe); err != nil {
				return err
			}
		}
		if out.cook, err = loadCook(ctx, a, cook); err != nil {
			return err
		}
		out.now, err = load(ctx, a, recipe, 0)
		return err
	})
	if err != nil {
		return logged{}, err
	}
	return out, nil
}

// retry is how long after a call the same one is taken for it again.
const retry = 10 * time.Minute

// told finds the cook that l tells of again, if any. Two in one month can be
// two, unless they're told together.
func told(ctx context.Context, a *house.Act, recipe int64, l CookLog) (Cook, error) {
	same, err := cooks(ctx, a, `v.recipe_id = ?1 AND v.number = ?2 AND (coalesce(c.cooked_on, '') = ?3 AND length(c.cooked_on) = 10
			OR coalesce(c.cooked_on, '') IN (?3, ?4) AND c.created_at >= ?5)`,
		recipe, l.Version, string(l.On), string(cmp.Or(l.before, l.On)), db.Time(a.At.Add(-retry)))
	if err != nil {
		return Cook{}, err
	}
	for _, c := range same {
		if c.Changes == l.Changes && c.Notes == l.Notes && c.by(l.By) {
			return c, nil
		}
	}
	return Cook{}, nil
}

func cmpErr(err, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
}

// average is the mean score, or 0 with none.
func average(rs []Rating) float64 {
	if len(rs) == 0 {
		return 0
	}
	sum := 0
	for _, r := range rs {
		sum += int(r.Score)
	}
	return float64(sum) / float64(len(rs))
}

// Cook returns one cook.
func (s *Store) Cook(ctx context.Context, id int64) (Cook, error) {
	return house.Read(ctx, s.House, func(tx *sql.Tx) (Cook, error) { return loadCook(ctx, tx, id) })
}

func loadCook(ctx context.Context, q querier, id int64) (Cook, error) {
	cs, err := cooks(ctx, q, `c.id = ?`, id)
	if err != nil {
		return Cook{}, err
	}
	if len(cs) == 0 {
		return Cook{}, house.ErrNotFound
	}
	return cs[0], nil
}

// EditCook replaces everything written down about a cook. A Version of 0
// leaves it with the one it has.
func (s *Store) EditCook(ctx context.Context, by house.By, cook int64, l CookLog) (action int64, err error) {
	if l, err = l.clean(); err != nil {
		return 0, err
	}
	return s.House.Do(ctx, by, "cook.edit", "", func(a *house.Act) error {
		c, err := loadCook(ctx, a, cook)
		if err != nil {
			return err
		}
		if a.Subject, err = title(ctx, a, c.Recipe); err != nil {
			return err
		}
		if l.Version != 0 {
			res, err := a.ExecContext(ctx, `UPDATE cooking_cooks SET revision_id = v.id FROM cooking_revisions v WHERE cooking_cooks.id = ? AND v.recipe_id = ? AND v.number = ?`, cook, c.Recipe, l.Version)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n == 0 {
				return cmpErr(err, house.ErrNotFound)
			}
		}
		return saveCook(ctx, a, cook, l)
	})
}

// Rate sets what someone thought of a cook; 0 takes it back. A user of 0
// is a rating nobody is named for.
func (s *Store) Rate(ctx context.Context, by house.By, cook, user int64, score Score) (action int64, err error) {
	return s.House.Do(ctx, by, "cook.rate", "", func(a *house.Act) error {
		c, err := loadCook(ctx, a, cook)
		if err != nil {
			return err
		}
		if a.Subject, err = title(ctx, a, c.Recipe); err != nil {
			return err
		}
		c.Ratings = slices.DeleteFunc(c.Ratings, func(r Rating) bool { return r.User == user })
		if score != 0 {
			c.Ratings = append(c.Ratings, Rating{User: user, Score: score})
		} else {
			a.Kind = "cook.unrate"
		}
		l, err := CookLog{Ratings: c.Ratings}.clean()
		if err != nil {
			return err
		}
		return saveRatings(ctx, a, cook, l.Ratings)
	})
}

// DeleteCook removes a cook and its ratings.
func (s *Store) DeleteCook(ctx context.Context, by house.By, cook int64) (action int64, err error) {
	return s.House.Do(ctx, by, "cook.delete", "", func(a *house.Act) error {
		c, err := loadCook(ctx, a, cook)
		if err != nil {
			return err
		}
		if a.Subject, err = title(ctx, a, c.Recipe); err != nil {
			return err
		}
		for _, q := range []string{
			`DELETE FROM cooking_ratings WHERE cook_id = ?`,
			`DELETE FROM cooking_cook_people WHERE cook_id = ?`,
			`DELETE FROM cooking_cooks WHERE id = ?`,
		} {
			if _, err := a.ExecContext(ctx, q, cook); err != nil {
				return err
			}
		}
		return nil
	})
}

// saveCook writes l, but for its version, over what the cook has.
func saveCook(ctx context.Context, a *house.Act, cook int64, l CookLog) error {
	if _, err := a.ExecContext(ctx, `UPDATE cooking_cooks SET cooked_on = ?, changes = ?, notes = ? WHERE id = ?`,
		l.On.Null(), l.Changes, l.Notes, cook); err != nil {
		return err
	}
	by := list(l.By)
	if _, err := a.ExecContext(ctx, `DELETE FROM cooking_cook_people WHERE cook_id = ? AND user_id NOT IN (SELECT value FROM json_each(?))`, cook, by); err != nil {
		return err
	}
	if _, err := a.ExecContext(ctx, `INSERT INTO cooking_cook_people (cook_id, user_id) SELECT ?, value FROM json_each(?) WHERE true ON CONFLICT DO NOTHING`, cook, by); err != nil {
		return err
	}
	return saveRatings(ctx, a, cook, l.Ratings)
}

func saveRatings(ctx context.Context, a *house.Act, cook int64, rs []Rating) error {
	users := make([]int64, len(rs))
	for i, r := range rs {
		users[i] = r.User
		if _, err := a.ExecContext(ctx, `INSERT INTO cooking_ratings (cook_id, user_id, score) VALUES (?, ?, ?)
				ON CONFLICT (cook_id, coalesce(user_id, 0)) DO UPDATE SET score = excluded.score`, cook, null(r.User), r.Score); err != nil {
			return err
		}
	}
	_, err := a.ExecContext(ctx, `DELETE FROM cooking_ratings WHERE cook_id = ? AND coalesce(user_id, 0) NOT IN (SELECT value FROM json_each(?))`, cook, list(users))
	return err
}
