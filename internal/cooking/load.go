package cooking

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
)

// Recipe returns a recipe as version has it; 0 is its newest.
func (s *Store) Recipe(ctx context.Context, id int64, version int) (Recipe, error) {
	return house.Read(ctx, s.House, func(tx *sql.Tx) (Recipe, error) {
		r, err := load(ctx, tx, id, version)
		if err != nil {
			return r, err
		}
		if r.Notes, err = db.Collect(ctx, tx, func(r *sql.Rows, n *Note) error {
			var at string
			err := r.Scan(&n.ID, &n.Who, &n.Text, &at)
			n.At = parseTime(at)
			return err
		}, `SELECT n.id, coalesce(u.display_name, ''), n.text, n.created_at FROM cooking_recipe_notes n LEFT JOIN users u ON u.id = n.user_id WHERE n.recipe_id = ? ORDER BY n.id`, id); err != nil {
			return r, err
		}
		if r.Photos, err = pictures(ctx, tx, `p.recipe_id = ? AND p.cook_id IS NULL`, id); err != nil {
			return r, err
		}
		if r.Contents, err = contents(ctx, tx, id, r.Version); err != nil {
			return r, err
		}
		r.Cooks, err = cooks(ctx, tx, `v.recipe_id = ?`, id)
		return r, err
	})
}

// Versions returns every version of a recipe, newest first.
func (s *Store) Versions(ctx context.Context, recipe int64) ([]Version, error) {
	return house.Read(ctx, s.House, func(tx *sql.Tx) ([]Version, error) {
		if _, err := title(ctx, tx, recipe); err != nil {
			return nil, err
		}
		return versions(ctx, tx, `v.recipe_id = ?`, recipe)
	})
}

// load reads a recipe without its notes and cooks.
func load(ctx context.Context, q db.Querier, id int64, version int) (Recipe, error) {
	r := Recipe{ID: id}
	var toppings string
	if err := one(q.QueryRowContext(ctx, `SELECT title, status, source, coalesce(dish_vessel, ''), coalesce(dish_food, ''), coalesce(dish_colour, ''), coalesce(dish_toppings, '[]'),
			(SELECT max(number) FROM cooking_revisions WHERE recipe_id = r.id), coalesce(p.file, ''), coalesce(p.width, 0), coalesce(p.height, 0)
		FROM cooking_recipes r LEFT JOIN cooking_photos p ON p.id = r.cover_id WHERE r.id = ?`, id),
		&r.Title, &r.Status, &r.Source, &r.Dish.Vessel, &r.Dish.Food, &r.Dish.Colour, &toppings, &r.Current, &r.Cover.Name, &r.Cover.W, &r.Cover.H); err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(toppings), &r.Dish.Toppings); err != nil {
		return r, err
	}
	var err error
	if r.Tags, err = tags(ctx, q, id); err != nil {
		return r, err
	}
	if version == 0 {
		version = r.Current
	}
	vs, err := versions(ctx, q, `v.recipe_id = ? AND v.number = ?`, id, version)
	if err != nil {
		return r, err
	}
	if len(vs) == 0 {
		return r, house.ErrNotFound
	}
	r.Version = vs[0]
	return r, nil
}

// Note is the comment with an ID, and the recipe it's on.
func (s *Store) Note(ctx context.Context, id int64) (n Note, on Named, err error) {
	n.ID = id
	err = one(s.House.DB.QueryRowContext(ctx, `SELECT n.text, r.id, r.title FROM cooking_recipe_notes n JOIN cooking_recipes r ON r.id = n.recipe_id WHERE n.id = ?`, id),
		&n.Text, &on.ID, &on.Title)
	return n, on, err
}

func tags(ctx context.Context, q db.Querier, recipe int64) ([]Tag, error) {
	return db.Collect(ctx, q, func(r *sql.Rows, t *Tag) error { return r.Scan(&t.Kind, &t.Name) },
		`SELECT kind, name FROM cooking_tags WHERE recipe_id = ? ORDER BY id`, recipe)
}

// versions reads the versions a condition on v picks, newest first. It
// takes more than one query, so q is a transaction.
func versions(ctx context.Context, q db.Querier, where string, args ...any) ([]Version, error) {
	ids := map[int64]int{}
	out, err := db.Collect(ctx, q, func(r *sql.Rows, v *Version) error {
		var id int64
		var steps, at string
		if err := r.Scan(&id, &v.Number, &v.Yield.Low, &v.Yield.High, &v.Yield.Unit, &v.Active, &v.Total, &steps, &v.Tips, &v.Author, &v.Reason, &v.Restores, &at); err != nil {
			return err
		}
		ids[id] = len(ids)
		v.Ingredients, v.At = []Ingredient{}, parseTime(at)
		return json.Unmarshal([]byte(steps), &v.Steps)
	}, `SELECT v.id, v.number, coalesce(v.yield_low, 0), coalesce(v.yield_high, 0), v.yield_unit, coalesce(v.active_minutes, 0), coalesce(v.total_minutes, 0),
			v.steps, v.tips, coalesce(u.display_name, ''), v.reason, coalesce(o.number, 0), v.created_at
		FROM cooking_revisions v LEFT JOIN users u ON u.id = v.author_id LEFT JOIN cooking_revisions o ON o.id = v.restores_id
		WHERE `+where+` ORDER BY v.number DESC`, args...) // #nosec G202 -- the caller's constant
	if err != nil {
		return nil, err
	}
	_, err = db.Collect(ctx, q, func(r *sql.Rows, g *Ingredient) error {
		var id int64
		if err := r.Scan(&id, &g.Section, &g.Name, &g.Amount.Text, &g.Amount.Low, &g.Amount.High, &g.Amount.Unit, &g.Note, &g.Optional, &g.Fixed, &g.WhyFixed); err != nil {
			return err
		}
		v := &out[ids[id]]
		v.Ingredients = append(v.Ingredients, *g)
		return nil
	}, `SELECT v.id, i.section, i.name, i.amount, coalesce(i.low, 0), coalesce(i.high, 0), i.unit, i.note, i.optional, i.fixed, i.why_fixed
		FROM cooking_ingredients i JOIN cooking_revisions v ON v.id = i.revision_id WHERE `+where+` ORDER BY v.id, i.position`, args...) // #nosec G202 -- as above
	return out, err
}

// cooks reads the cooks a condition on c (a cook) and v (its version)
// picks, latest first and those with no date last. q is a transaction, as
// for versions.
func cooks(ctx context.Context, q db.Querier, where string, args ...any) ([]Cook, error) {
	const from = ` FROM cooking_cooks c JOIN cooking_revisions v ON v.id = c.revision_id `
	at := map[int64]int{}
	out, err := db.Collect(ctx, q, func(r *sql.Rows, c *Cook) error {
		err := r.Scan(&c.ID, &c.Recipe, &c.Version, &c.On, &c.Changes, &c.Notes)
		at[c.ID] = len(at)
		return err
	}, `SELECT c.id, v.recipe_id, v.number, coalesce(c.cooked_on, ''), c.changes, c.notes`+from+`WHERE `+where+` ORDER BY c.cooked_on DESC, c.id DESC`, args...) // #nosec G202 -- the caller's constant
	if err != nil {
		return nil, err
	}
	if _, err := db.Collect(ctx, q, func(r *sql.Rows, u *house.User) error {
		var cook int64
		if err := r.Scan(&cook, &u.ID, &u.Name); err != nil {
			return err
		}
		c := &out[at[cook]]
		c.By = append(c.By, *u)
		return nil
	}, `SELECT c.id, u.id, u.display_name`+from+`JOIN cooking_cook_people p ON p.cook_id = c.id JOIN users u ON u.id = p.user_id WHERE `+where+` ORDER BY u.id`, args...); err != nil { // #nosec G202 -- as above
		return nil, err
	}
	_, err = db.Collect(ctx, q, func(r *sql.Rows, v *Rating) error {
		var cook int64
		if err := r.Scan(&cook, &v.User, &v.Who, &v.Score); err != nil {
			return err
		}
		c := &out[at[cook]]
		c.Ratings = append(c.Ratings, *v)
		return nil
	}, `SELECT c.id, coalesce(u.id, 0), coalesce(u.display_name, ''), g.score`+from+`JOIN cooking_ratings g ON g.cook_id = c.id LEFT JOIN users u ON u.id = g.user_id WHERE `+where+` ORDER BY u.id`, args...) // #nosec G202 -- as above
	if err != nil {
		return nil, err
	}
	ps, err := pictures(ctx, q, `p.cook_id IN (SELECT c.id`+from+`WHERE `+where+`)`, args...)
	for _, p := range ps {
		c := &out[at[p.Cook]]
		c.Photos = append(c.Photos, p)
	}
	return out, err
}
