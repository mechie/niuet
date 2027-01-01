package cooking

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// Saved says what a change to a recipe did.
type Saved struct {
	Action  int64 // undoes it; 0: there was nothing to change
	Recipe  int64
	Version int // the newest now
}

// A DuplicateError refuses a recipe that looks like one already there.
type DuplicateError struct{ Like []Named }

// Named is a recipe by its number and title.
type Named struct {
	ID    int64
	Title string
}

func (e *DuplicateError) Error() string { return fmt.Sprintf("like %v", e.Like) }

// Add saves a new recipe. One with the title or the link of another is
// refused with a DuplicateError, unless again says it's meant.
func (s *Store) Add(ctx context.Context, by house.By, d Details, c Content, again bool) (Saved, error) {
	out, _, err := s.add(ctx, by, d, c, func(Named) bool { return again }, nil)
	return out, err
}

// add is Add, and the recipe as it was saved. known says of each recipe it
// looks like whether that's all right, and contains is what an assistant
// says is in it.
func (s *Store) add(ctx context.Context, by house.By, d Details, c Content, known func(Named) bool, contains []Suggestion) (out Saved, now Recipe, err error) {
	if d, err = d.clean(); err != nil {
		return Saved{}, now, err
	}
	if c, err = c.clean(); err != nil {
		return Saved{}, now, err
	}
	out.Version = 1
	out.Action, err = s.House.Do(ctx, by, "recipe.add", d.Title, func(a *house.Act) error {
		like, err := like(ctx, a, d)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(like, func(n Named) bool { return !known(n) }) {
			return &DuplicateError{Like: like}
		}
		res, err := a.ExecContext(ctx, `INSERT INTO cooking_recipes (title, status) VALUES (?, ?)`, d.Title, d.Status)
		if err != nil {
			return err
		}
		if out.Recipe, err = res.LastInsertId(); err != nil {
			return err
		}
		if err := saveDetails(ctx, a, out.Recipe, d); err != nil {
			return err
		}
		if err := saveVersion(ctx, a, out.Recipe, Version{Number: 1, Content: c}); err != nil {
			return err
		}
		if err := suggest(ctx, a, out.Recipe, 1, contains); err != nil {
			return err
		}
		now, err = load(ctx, a, out.Recipe, 0)
		return err
	})
	if err != nil {
		return Saved{}, Recipe{}, err
	}
	return out, now, nil
}

// like finds the recipes d could be a second copy of.
func like(ctx context.Context, q db.Querier, d Details) ([]Named, error) {
	all, err := db.Collect(ctx, q, func(r *sql.Rows, v *struct {
		Named
		source string
	}) error {
		return r.Scan(&v.ID, &v.Title, &v.source)
	}, `SELECT id, title, source FROM cooking_recipes ORDER BY id`)
	var out []Named
	for _, r := range all {
		if words.Key(r.Title) == words.Key(d.Title) || link(d.Source) != "" && link(r.source) == link(d.Source) {
			out = append(out, r.Named)
		}
	}
	return out, err
}

// link is a web address without what can differ in two links to one page,
// or "" if source isn't one.
func link(source string) string {
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return ""
	}
	query := u.RawQuery
	if q, err := url.ParseQuery(query); err == nil { // not with a ; in it
		for k := range q {
			if strings.HasPrefix(k, "utm_") {
				q.Del(k)
			}
		}
		query = q.Encode()
	}
	path := strings.Split(strings.TrimSuffix(u.EscapedPath(), "/"), "/") // a %2F in it isn't a /
	for i, p := range path {
		p, _ = url.PathUnescape(p)
		path[i] = url.PathEscape(p)
	}
	return strings.TrimPrefix(strings.ToLower(u.Host), "www.") + strings.Join(path, "/") + "?" + query
}

// Edit changes a recipe: change alters the current details and content in
// place. A status it empties is what the recipe is out of the archive. A change to the content makes a new version, saved with reason;
// base is the version it started from, and if someone has saved another
// since, Edit is refused with house.ErrChanged, unless it says the same as
// that one, details too: a save sent twice is one. Changing only details
// takes no base (0).
func (s *Store) Edit(ctx context.Context, by house.By, recipe int64, base int, reason string, change func(*Details, *Content)) (Saved, error) {
	out, _, _, err := s.edit(ctx, by, recipe, base, reason, func(d *Details, c *Content) error {
		change(d, c)
		return nil
	}, nil)
	return out, err
}

// edit is Edit, and the recipe just before and after: read later, it could
// have someone else's change too. A change that fails saves nothing.
// contains is what an assistant says is in it.
func (s *Store) edit(ctx context.Context, by house.By, recipe int64, base int, reason string, change func(*Details, *Content) error, contains []Suggestion) (out Saved, was, now Recipe, err error) {
	out.Recipe = recipe
	out.Action, err = s.House.Do(ctx, by, "recipe.details", "", func(a *house.Act) error {
		r, err := load(ctx, a, recipe, 0)
		if err != nil {
			return err
		}
		was, out.Version = r, r.Current
		d, c := r.Details, r.Version.Content
		d.Tags, d.Dish.Toppings = slices.Clone(d.Tags), slices.Clone(d.Dish.Toppings)
		c.Ingredients, c.Steps = slices.Clone(c.Ingredients), slices.Clone(c.Steps)
		if err := change(&d, &c); err != nil {
			return err
		}
		if d.Status == "" {
			if d.Status = r.Status; r.Status == Archived {
				if d.Status, err = unarchived(ctx, a, recipe); err != nil {
					return err
				}
			}
		}
		if d, err = d.clean(); err != nil {
			return err
		}
		if c, err = c.clean(); err != nil {
			return err
		}
		if base != 0 && base != r.Current {
			if !reflect.DeepEqual(c, r.Version.Content) || !d.same(r.Details) {
				return house.ErrChanged
			}
			d = r.Details // the kinds of its tags too, which may be from since
		}
		a.Subject = d.Title
		switch {
		case d.Status == r.Status:
		case d.Status == Archived:
			a.Kind = "recipe.archive"
		case r.Status == Archived:
			a.Kind = "recipe.unarchive"
		}
		if err := saveDetails(ctx, a, recipe, d); err != nil {
			return err
		}
		if !reflect.DeepEqual(c, r.Version.Content) {
			if base == 0 {
				return house.ErrChanged
			}
			a.Kind = "recipe.edit"
			if out.Version, err = a.Next(ctx, "cooking_revisions", "recipe_id", recipe); err != nil {
				return err
			}
			if err := saveVersion(ctx, a, recipe, Version{Number: out.Version, Content: c, Reason: line(reason)}); err != nil {
				return err
			}
		}
		if err := suggest(ctx, a, recipe, out.Version, contains); err != nil {
			return err
		}
		now, err = load(ctx, a, recipe, 0)
		return err
	})
	if err != nil {
		return Saved{}, was, Recipe{}, err
	}
	return out, was, now, nil
}

// Restore makes an earlier version the current one again, as a new copy
// of it. One it's the same as already changes nothing.
func (s *Store) Restore(ctx context.Context, by house.By, recipe int64, version int) (Saved, error) {
	out := Saved{Recipe: recipe}
	var err error
	out.Action, err = s.House.Do(ctx, by, "recipe.restore", "", func(a *house.Act) error {
		if version < 1 {
			return house.ErrNotFound
		}
		r, err := load(ctx, a, recipe, version)
		if err != nil {
			return err
		}
		now, err := load(ctx, a, recipe, 0)
		if err != nil {
			return err
		}
		a.Subject, out.Version = r.Title, r.Current
		if reflect.DeepEqual(r.Version.Content, now.Version.Content) {
			return nil
		}
		if out.Version, err = a.Next(ctx, "cooking_revisions", "recipe_id", recipe); err != nil {
			return err
		}
		return saveVersion(ctx, a, recipe, Version{Number: out.Version, Content: r.Version.Content, Restores: version})
	})
	if err != nil {
		return Saved{}, err
	}
	return out, nil
}

// Delete removes a recipe and everything about it, for good but for an
// undo.
func (s *Store) Delete(ctx context.Context, by house.By, recipe int64) (action int64, err error) {
	return s.House.Do(ctx, by, "recipe.delete", "", func(a *house.Act) error {
		var err error
		if a.Subject, err = title(ctx, a, recipe); err != nil {
			return err
		}
		if err := removePhotos(ctx, a, `recipe_id = ?`, recipe); err != nil {
			return err
		}
		const versions, cooks = `(SELECT id FROM cooking_revisions WHERE recipe_id = ?1)`, `(SELECT c.id FROM cooking_cooks c JOIN cooking_revisions v ON v.id = c.revision_id WHERE v.recipe_id = ?1)`
		for _, from := range []string{
			`cooking_ratings WHERE cook_id IN ` + cooks,
			`cooking_cook_people WHERE cook_id IN ` + cooks,
			`cooking_cooks WHERE revision_id IN ` + versions,
			`cooking_ingredients WHERE revision_id IN ` + versions,
			`cooking_contains WHERE revision_id IN ` + versions,
			`cooking_recipe_notes WHERE recipe_id = ?1`,
			`cooking_tags WHERE recipe_id = ?1`,
		} {
			if _, err := a.ExecContext(ctx, `DELETE FROM `+from, recipe); err != nil { // #nosec G202 -- the constants above
				return err
			}
		}
		// Each version points at the one before.
		ids, err := db.Collect(ctx, a, func(r *sql.Rows, id *int64) error { return r.Scan(id) },
			`SELECT id FROM cooking_revisions WHERE recipe_id = ? ORDER BY number DESC`, recipe)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := a.ExecContext(ctx, `DELETE FROM cooking_revisions WHERE id = ?`, id); err != nil {
				return err
			}
		}
		_, err = a.ExecContext(ctx, `DELETE FROM cooking_recipes WHERE id = ?`, recipe)
		return err
	})
}

// AddNote adds a comment to a recipe, by whoever adds it.
func (s *Store) AddNote(ctx context.Context, by house.By, recipe int64, note string) (action int64, err error) {
	return s.House.Do(ctx, by, "recipe.note", "", func(a *house.Act) error {
		var err error
		if a.Subject, err = title(ctx, a, recipe); err != nil {
			return err
		}
		return insertNote(ctx, a, recipe, note)
	})
}

func insertNote(ctx context.Context, a *house.Act, recipe int64, note string) error {
	if note = text(note); note == "" {
		return invalid("text", "cooking.error.note")
	}
	_, err := a.ExecContext(ctx, `INSERT INTO cooking_recipe_notes (recipe_id, user_id, text, created_at) VALUES (?, ?, ?, ?)`,
		recipe, null(a.By.User), note, stamp(a))
	return err
}

// EditNote changes a comment's text from was; "" removes it. If someone has
// changed it since, it's refused with house.ErrChanged.
func (s *Store) EditNote(ctx context.Context, by house.By, note int64, was, to string) (action int64, err error) {
	return s.House.Do(ctx, by, "recipe.note.edit", "", func(a *house.Act) error {
		var now string
		if err := one(a.QueryRowContext(ctx, `SELECT r.title, n.text FROM cooking_recipe_notes n JOIN cooking_recipes r ON r.id = n.recipe_id WHERE n.id = ?`, note), &a.Subject, &now); err != nil {
			return err
		}
		if to = text(to); now != was && now != to {
			return house.ErrChanged
		}
		if to == "" {
			a.Kind = "recipe.note.delete"
			_, err := a.ExecContext(ctx, `DELETE FROM cooking_recipe_notes WHERE id = ?`, note)
			return err
		}
		_, err := a.ExecContext(ctx, `UPDATE cooking_recipe_notes SET text = ? WHERE id = ?`, to, note)
		return err
	})
}

// one scans a row that has to be there.
func one(row *sql.Row, dest ...any) error {
	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return house.ErrNotFound
	}
	return err
}

func title(ctx context.Context, q db.Querier, recipe int64) (string, error) {
	var t string
	return t, one(q.QueryRowContext(ctx, `SELECT title FROM cooking_recipes WHERE id = ?`, recipe), &t)
}

// sameTags is want with one spelling and kind for a tag: the one other
// recipes have. One the recipe had and now has as another kind was put
// right: the others get that kind too.
func sameTags(ctx context.Context, a *house.Act, recipe int64, had, want []Tag) ([]Tag, error) {
	type tag struct {
		id int64
		Tag
	}
	others, err := db.Collect(ctx, a, func(r *sql.Rows, t *tag) error { return r.Scan(&t.id, &t.Kind, &t.Name) },
		`SELECT id, kind, name FROM cooking_tags WHERE recipe_id <> ? ORDER BY id`, recipe)
	if err != nil {
		return nil, err
	}
	var out []Tag
	for _, t := range want {
		key := words.Key(t.Name)
		right := slices.ContainsFunc(had, func(h Tag) bool { return words.Key(h.Name) == key && h.Kind != t.Kind })
		first := true
		for _, o := range others {
			if words.Key(o.Name) != key {
				continue
			}
			if first {
				first, t.Name = false, o.Name
				if !right {
					t.Kind = o.Kind
				}
			}
			if right && o.Kind != t.Kind {
				if _, err := a.ExecContext(ctx, `UPDATE cooking_tags SET kind = ? WHERE id = ?`, t.Kind, o.id); err != nil {
					return nil, err
				}
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// saveDetails writes a recipe's details over what it has.
func saveDetails(ctx context.Context, a *house.Act, recipe int64, d Details) error {
	var vessel, food, colour, toppings any
	if !d.Dish.plain() {
		vessel, food, colour, toppings = d.Dish.Vessel, d.Dish.Food, d.Dish.Colour, list(d.Dish.Toppings)
	}
	if _, err := a.ExecContext(ctx, `UPDATE cooking_recipes SET title = ?, status = ?, source = ?,
			dish_vessel = ?, dish_food = ?, dish_colour = ?, dish_toppings = ? WHERE id = ?`,
		d.Title, d.Status, d.Source, vessel, food, colour, toppings, recipe); err != nil {
		return err
	}
	had, err := tags(ctx, a, recipe)
	if err != nil {
		return err
	}
	want, err := sameTags(ctx, a, recipe, had, d.Tags)
	if err != nil {
		return err
	}
	for _, t := range had {
		if !slices.Contains(want, t) {
			if _, err := a.ExecContext(ctx, `DELETE FROM cooking_tags WHERE recipe_id = ? AND name = ?`, recipe, t.Name); err != nil {
				return err
			}
		}
	}
	for _, t := range want {
		if !slices.Contains(had, t) {
			if _, err := a.ExecContext(ctx, `INSERT INTO cooking_tags (recipe_id, kind, name) VALUES (?, ?, ?)`, recipe, t.Kind, t.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// saveVersion adds v to a recipe, after the version before it.
func saveVersion(ctx context.Context, a *house.Act, recipe int64, v Version) error {
	res, err := a.ExecContext(ctx, `INSERT INTO cooking_revisions (recipe_id, number, previous_id, restores_id,
			yield_low, yield_high, yield_unit, active_minutes, total_minutes, steps, tips, author_id, reason, created_at)
		VALUES (?1, ?2, (SELECT id FROM cooking_revisions WHERE recipe_id = ?1 ORDER BY number DESC LIMIT 1),
			(SELECT id FROM cooking_revisions WHERE recipe_id = ?1 AND number = ?3), ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13)`,
		recipe, v.Number, v.Restores, null(v.Yield.Low), null(v.Yield.High), v.Yield.Unit, null(v.Active), null(v.Total),
		list(v.Steps), v.Tips, null(a.By.User), v.Reason, stamp(a))
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	// An import gives its own numbers, which count like any other.
	if _, err := a.ExecContext(ctx, `INSERT INTO version_numbers (table_name, parent_id, highest)
			VALUES ('cooking_revisions', ?, ?) ON CONFLICT DO UPDATE SET highest = max(highest, excluded.highest)`, recipe, v.Number); err != nil {
		return err
	}
	for i, g := range v.Ingredients {
		if _, err := a.ExecContext(ctx, `INSERT INTO cooking_ingredients
				(revision_id, position, section, name, amount, low, high, unit, note, optional, fixed, why_fixed)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, i+1, g.Section, g.Name, g.Amount.Text, null(g.Amount.Low), null(g.Amount.High), g.Amount.Unit, g.Note, g.Optional, g.Fixed, g.WhyFixed); err != nil {
			return err
		}
	}
	was := v.Restores
	if was == 0 {
		if err := a.QueryRowContext(ctx, `SELECT coalesce(max(number), 0) FROM cooking_revisions WHERE recipe_id = ? AND number < ?`, recipe, v.Number).Scan(&was); err != nil || was == 0 {
			return err
		}
	}
	return carry(ctx, a, recipe, was, v.Number, v.Content)
}

// list is a JSON array of vs.
func list[T string | int64](vs []T) string {
	b, _ := json.Marshal(append([]T{}, vs...)) // these always marshal
	return string(b)
}
