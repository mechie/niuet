package cooking

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/words"
)

// A Query picks recipes: those that match everything it asks. The zero
// Query is every recipe that isn't archived.
type Query struct {
	Text    string   // words in the title, the ingredients, the tags or the source
	Title   string   // or else words in the title, however long it takes
	With    []string // ingredients it has
	Without []string // ingredients it doesn't, or can do without
	Tags    []string // it has all of these
	Status  []Status // it has one of these; none: any but archived
	Rating  Score    // it's rated this or more
	Within  int      // it takes this many minutes or fewer; 0: any time
	// LeaveOut are icons, by their Code, for what isn't to be in it, nor
	// maybe in it.
	LeaveOut []string
	// NotSince leaves out what was cooked on this date or after.
	NotSince fuzzy.Date
}

// A Summary is what a list of recipes shows of one, as its newest version
// has it.
type Summary struct {
	ID int64
	Details
	Version       int
	Active, Total int
	Cooks         int
	LastCooked    fuzzy.Date // "": never, or not known
	// Rating is the average, in half stars, of the newest version anyone
	// rated, which is Rated; 0: none. An older one's doesn't count, since
	// the recipe has changed.
	Rating float64
	Rated  int
	Cover  photos.File // its Name is "" for none
	// Checked is whether a person has checked what's in it. Only a Query
	// that leaves something out looks.
	Checked bool
}

// Find returns the recipes q picks, those last written or cooked first. A
// household has hundreds, so it reads them all and matches here, where
// accents and plurals can be told apart.
func (s *Store) Find(ctx context.Context, q Query) ([]Summary, error) {
	all, err := house.Read(ctx, s.House, func(tx *sql.Tx) ([]found, error) {
		all, err := summaries(ctx, tx)
		if err == nil && len(q.LeaveOut) > 0 {
			all, err = leaveOut(ctx, tx, all, q.LeaveOut)
		}
		return all, err
	})
	if err != nil {
		return nil, err
	}

	// One left blank asks for nothing.
	blank := func(w string) bool { return len(words.Of(w)) == 0 }
	q.With, q.Without = slices.DeleteFunc(slices.Clone(q.With), blank), slices.DeleteFunc(slices.Clone(q.Without), blank)
	q.Tags = slices.DeleteFunc(slices.Clone(q.Tags), func(w string) bool { return strings.TrimSpace(w) == "" })
	has := func(in [][]string, what string) bool {
		return slices.ContainsFunc(in, func(name []string) bool { return words.Named(what, name) })
	}
	var out []Summary
	for _, f := range all {
		if len(q.Status) == 0 && f.Status == Archived || len(q.Status) > 0 && !slices.Contains(q.Status, f.Status) ||
			f.Rating < float64(q.Rating) ||
			q.NotSince != "" && f.LastCooked != "" && !f.LastCooked.Before(q.NotSince) {
			continue
		}
		if slices.ContainsFunc(q.With, func(w string) bool { return !has(f.ingredients, w) }) ||
			slices.ContainsFunc(q.Without, func(w string) bool { return has(f.required, w) }) ||
			slices.ContainsFunc(q.Tags, func(w string) bool {
				return !slices.ContainsFunc(f.Tags, func(t Tag) bool { return words.Key(t.Name) == words.Key(w) })
			}) {
			continue
		}
		text := words.Of(f.Title, f.Source)
		for _, t := range f.Tags {
			text = append(text, words.Of(t.Name)...)
		}
		slow := q.Within > 0 && (f.Total == 0 || f.Total > q.Within)
		if !slow && words.Typed(q.Text, slices.Concat(append(f.ingredients, text)...)) || q.Title != "" && words.Typed(q.Title, words.Of(f.Title)) {
			out = append(out, f.Summary)
		}
	}
	return out, nil
}

// found is a recipe with what Find looks at.
type found struct {
	Summary
	ingredients [][]string // each one's words
	required    [][]string // but for the optional ones
}

func summaries(ctx context.Context, tx *sql.Tx) ([]found, error) {
	at := map[int64]int{}
	all, err := db.Collect(ctx, tx, func(r *sql.Rows, f *found) error {
		var toppings string
		if err := r.Scan(&f.ID, &f.Title, &f.Status, &f.Source, &f.Dish.Vessel, &f.Dish.Food, &f.Dish.Colour, &toppings,
			&f.Version, &f.Active, &f.Total, &f.Cooks, &f.LastCooked, &f.Rated, &f.Rating, &f.Cover.Name); err != nil {
			return err
		}
		at[f.ID] = len(at)
		return json.Unmarshal([]byte(toppings), &f.Dish.Toppings)
	}, `WITH cooks AS (SELECT v.recipe_id, v.number, c.* FROM cooking_cooks c JOIN cooking_revisions v ON v.id = c.revision_id),
		scores AS (SELECT c.recipe_id, c.number, avg(g.score) AS score, row_number() OVER (PARTITION BY c.recipe_id ORDER BY c.number DESC) AS nth
			FROM cooking_ratings g JOIN cooks c ON c.id = g.cook_id GROUP BY c.recipe_id, c.number)
		SELECT r.id, r.title, r.status, r.source, coalesce(r.dish_vessel, ''), coalesce(r.dish_food, ''), coalesce(r.dish_colour, ''), coalesce(r.dish_toppings, '[]'),
			v.number, coalesce(v.active_minutes, 0), coalesce(v.total_minutes, 0),
			(SELECT count(*) FROM cooks c WHERE c.recipe_id = r.id),
			coalesce((SELECT max(cooked_on) FROM cooks c WHERE c.recipe_id = r.id), ''),
			coalesce(s.number, 0), coalesce(s.score, 0.0), coalesce(p.file, '')
		FROM cooking_recipes r
		JOIN cooking_revisions v ON v.recipe_id = r.id AND v.number = (SELECT max(number) FROM cooking_revisions WHERE recipe_id = r.id)
		LEFT JOIN cooking_photos p ON p.id = r.cover_id
		LEFT JOIN scores s ON s.recipe_id = r.id AND s.nth = 1
		ORDER BY max(v.created_at, coalesce((SELECT max(created_at) FROM cooks c WHERE c.recipe_id = r.id), '')) DESC, r.id DESC`)
	if err != nil {
		return nil, err
	}
	if _, err := db.Collect(ctx, tx, func(r *sql.Rows, t *Tag) error {
		var id int64
		err := r.Scan(&id, &t.Kind, &t.Name)
		all[at[id]].Tags = append(all[at[id]].Tags, *t)
		return err
	}, `SELECT recipe_id, kind, name FROM cooking_tags ORDER BY id`); err != nil {
		return nil, err
	}
	if _, err := db.Collect(ctx, tx, func(r *sql.Rows, name *string) error {
		var id int64
		var optional bool
		if err := r.Scan(&id, name, &optional); err != nil {
			return err
		}
		f := &all[at[id]]
		f.ingredients = append(f.ingredients, words.Of(*name))
		if !optional {
			f.required = append(f.required, words.Of(*name))
		}
		return nil
	}, `SELECT v.recipe_id, i.name, i.optional FROM cooking_ingredients i JOIN cooking_revisions v ON v.id = i.revision_id
		WHERE v.number = (SELECT max(number) FROM cooking_revisions WHERE recipe_id = v.recipe_id)`); err != nil {
		return nil, err
	}
	return all, nil
}

// leaveOut is those of all that have none of these icons, not even as a
// suggestion, and whether each is Checked.
func leaveOut(ctx context.Context, tx *sql.Tx, all []found, codes []string) ([]found, error) {
	set, err := icons(ctx, tx)
	if err != nil {
		return nil, err
	}
	set.hidden = slices.DeleteFunc(set.hidden, func(code string) bool { return slices.Contains(codes, code) })
	type version struct {
		ingredients []Ingredient
		says        map[string]said
		checked     bool
	}
	in := map[int64]*version{}
	for _, f := range all {
		in[f.ID] = &version{says: map[string]said{}}
	}
	const newest = ` v.number = (SELECT max(number) FROM cooking_revisions WHERE recipe_id = v.recipe_id)`
	if _, err := db.Collect(ctx, tx, func(r *sql.Rows, checked *bool) error {
		var id int64
		err := r.Scan(&id, checked)
		in[id].checked = *checked
		return err
	}, `SELECT v.recipe_id, v.checked FROM cooking_revisions v WHERE`+newest); err != nil {
		return nil, err
	}
	if _, err := db.Collect(ctx, tx, func(r *sql.Rows, g *Ingredient) error {
		var id int64
		err := r.Scan(&id, &g.Name, &g.Note)
		in[id].ingredients = append(in[id].ingredients, *g)
		return err
	}, `SELECT v.recipe_id, i.name, i.note FROM cooking_ingredients i JOIN cooking_revisions v ON v.id = i.revision_id WHERE`+newest); err != nil {
		return nil, err
	}
	if _, err := db.Collect(ctx, tx, func(r *sql.Rows, s *said) error {
		var id int64
		var code string
		err := r.Scan(&id, &code, &s.says, &s.because)
		in[id].says[code] = *s
		return err
	}, `SELECT v.recipe_id, c.icon, c.says, c.because FROM cooking_contains c JOIN cooking_revisions v ON v.id = c.revision_id WHERE`+newest); err != nil {
		return nil, err
	}
	var out []found
	for _, f := range all {
		v := in[f.ID]
		c := set.of(v.ingredients, v.says, v.checked)
		if !slices.ContainsFunc(c.Has, func(i Contained) bool { return slices.Contains(codes, i.Code) }) {
			f.Checked = c.Checked
			out = append(out, f)
		}
	}
	return out, nil
}
