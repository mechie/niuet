package cooking

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// Contents is what's in a version of a recipe that someone may have to
// know of. It goes by the ingredients as they're written, and never says
// that a recipe is safe.
type Contents struct {
	// Checked is whether a person has said yes or no to all of it.
	Checked bool
	Has     []Contained // what someone here never eats first
}

// Contained is one thing in a recipe.
type Contained struct {
	Icon
	From  string  // the ingredient; "": a person added it
	Sure  bool    // a person said so
	Never []Taste // what someone here never eats that it could be
}

// said is what's written down of an icon on a version.
type said struct{ says, because string }

// An iconSet is the house's icons, and what the people here never eat.
type iconSet struct {
	own    []Icon
	hidden []string
	never  map[string][]Taste // by icon
}

func icons(ctx context.Context, q db.Querier) (set iconSet, err error) {
	if set.own, err = db.Collect(ctx, q, func(r *sql.Rows, i *Icon) error {
		var list string
		if err := r.Scan(&i.Code, &i.Name, &i.Drawing, &list); err != nil {
			return err
		}
		return json.Unmarshal([]byte(list), &i.Words)
	}, `SELECT CAST(id AS TEXT), name, drawing, words FROM cooking_icons ORDER BY folded`); err != nil {
		return set, err
	}
	if set.hidden, err = db.Collect(ctx, q, func(r *sql.Rows, code *string) error { return r.Scan(code) }, `SELECT icon FROM cooking_hidden_icons`); err != nil {
		return set, err
	}
	never, err := tastes(ctx, q, `WHERE t.strength = 'never' AND t.guest_id IS NULL`)
	set.never = map[string][]Taste{}
	for _, t := range never {
		for _, code := range set.read(t.Subject) {
			set.never[code] = append(set.never[code], t)
		}
	}
	return set, err
}

// read is what an ingredient's words say is in it.
func (set iconSet) read(name string) []string {
	in := words.Of(name)
	out := read(name)
	for _, i := range set.own {
		if i.names(in) {
			out = append(out, i.Code)
		}
	}
	return out
}

// of is what's in a version: what was said of it, and what the words of
// its ingredients say otherwise. One the house has hidden is left out, but
// if someone never eats it.
func (set iconSet) of(ingredients []Ingredient, says map[string]said, checked bool) Contents {
	from := map[string][]string{}
	for _, g := range ingredients {
		for _, code := range set.read(noted(g.Name, g.Note)) {
			if !slices.Contains(from[code], g.Name) {
				from[code] = append(from[code], g.Name)
			}
		}
	}
	c := Contents{Checked: checked}
	for _, i := range set.all() {
		s, ok := says[i.Code]
		because := cmp.Or(s.because, strings.Join(from[i.Code], ", "))
		if s.says == "no" || !ok && because == "" || slices.Contains(set.hidden, i.Code) && set.never[i.Code] == nil {
			continue
		}
		c.Has = append(c.Has, Contained{Icon: i, From: because, Sure: s.says == "yes", Never: set.never[i.Code]})
		c.Checked = c.Checked && s.says == "yes"
	}
	slices.SortStableFunc(c.Has, func(a, b Contained) int { return min(len(b.Never), 1) - min(len(a.Never), 1) })
	return c
}

// all are the icons there are, hidden ones too.
func (set iconSet) all() []Icon {
	var out []Icon
	for _, code := range Icons {
		out = append(out, Icon{Code: code})
	}
	return append(out, set.own...)
}

// shown are those to pick from.
func (set iconSet) shown() []Icon {
	return slices.DeleteFunc(set.all(), func(i Icon) bool { return slices.Contains(set.hidden, i.Code) })
}

// named finds an icon by its word, or by the name of one of the house's.
func (set iconSet) named(name string) (Icon, bool) {
	all := set.all()
	i := slices.IndexFunc(all, func(i Icon) bool {
		return i.Code == name && !i.Own() || i.Own() && words.Key(i.Name) == words.Key(name)
	})
	if i < 0 {
		return Icon{}, false
	}
	return all[i], true
}

// OwnIcons are the ones the house added, by name, and hidden the words of
// the others it doesn't want.
func (s *Store) OwnIcons(ctx context.Context) (own []Icon, hidden []string, err error) {
	set, err := house.Read(ctx, s.House, func(tx *sql.Tx) (iconSet, error) { return icons(ctx, tx) })
	return set.own, set.hidden, err
}

// contents is what's in a version of a recipe.
func contents(ctx context.Context, q db.Querier, recipe int64, v Version) (Contents, error) {
	set, err := icons(ctx, q)
	if err != nil {
		return Contents{}, err
	}
	says, checked, err := decided(ctx, q, recipe, v.Number)
	if err != nil {
		return Contents{}, err
	}
	return set.of(v.Ingredients, says, checked), nil
}

// A Suggestion is an icon an assistant says goes on a recipe.
type Suggestion struct{ Icon, Because string }

// suggest writes down what an assistant says is in a version, for a person
// to check. What a person has said of it stands.
func suggest(ctx context.Context, a *house.Act, recipe int64, version int, all []Suggestion) error {
	if len(all) == 0 {
		return nil
	}
	set, err := icons(ctx, a)
	if err != nil {
		return err
	}
	for _, s := range all {
		icon, ok := set.named(s.Icon)
		if !ok {
			return invalid("contains", "cooking.error.icon", s.Icon)
		}
		if err := say(ctx, a, recipe, version, icon.Code, said{"maybe", line(s.Because)}); err != nil {
			return err
		}
	}
	return nil
}

// say writes one down. A "maybe" gives way to what a person said.
func say(ctx context.Context, a *house.Act, recipe int64, version int, code string, s said) error {
	_, err := a.ExecContext(ctx, `INSERT INTO cooking_contains (revision_id, icon, says, because)
		SELECT id, ?3, ?4, ?5 FROM cooking_revisions WHERE recipe_id = ?1 AND number = ?2
		ON CONFLICT DO UPDATE SET says = excluded.says, because = excluded.because
			WHERE (excluded.says <> 'maybe' OR says = 'maybe') AND (says <> excluded.says OR because <> excluded.because)`,
		recipe, version, code, s.says, s.because)
	return err
}

// Check writes down that a person has looked at what's in a version: yes
// are the icons it has, of those the page showed and any they added. An
// icon that wasn't shown is still to check.
func (s *Store) Check(ctx context.Context, by house.By, recipe int64, version int, shown, yes []string) (action int64, err error) {
	return s.House.Do(ctx, by, "recipe.check", "", func(a *house.Act) error {
		r, err := load(ctx, a, recipe, version)
		if err != nil {
			return err
		}
		a.Subject = r.Title
		set, err := icons(ctx, a)
		if err != nil {
			return err
		}
		says, _, err := decided(ctx, a, recipe, r.Version.Number)
		if err != nil {
			return err
		}
		for _, i := range set.all() {
			now := said{"no", ""}
			switch {
			case slices.Contains(yes, i.Code):
				now.says = "yes"
			case !slices.Contains(shown, i.Code):
				continue
			}
			for _, c := range set.of(r.Version.Ingredients, says, false).Has {
				if c.Code == i.Code {
					now.because = c.From
				}
			}
			if err := say(ctx, a, recipe, r.Version.Number, i.Code, now); err != nil {
				return err
			}
		}
		_, err = a.ExecContext(ctx, `UPDATE cooking_revisions SET checked = 1 WHERE recipe_id = ? AND number = ? AND checked = 0`, recipe, r.Version.Number)
		return err
	})
}

// decided is what's written down of what's in a version, by icon, and
// whether a person has checked it.
func decided(ctx context.Context, q db.Querier, recipe int64, version int) (says map[string]said, checked bool, err error) {
	if err := one(q.QueryRowContext(ctx, `SELECT checked FROM cooking_revisions WHERE recipe_id = ? AND number = ?`, recipe, version), &checked); err != nil {
		return nil, false, err
	}
	says = map[string]said{}
	_, err = db.Collect(ctx, q, func(r *sql.Rows, x *said) error {
		var code string
		err := r.Scan(&code, &x.says, &x.because)
		says[code] = *x
		return err
	}, `SELECT c.icon, c.says, c.because FROM cooking_contains c JOIN cooking_revisions v ON v.id = c.revision_id WHERE v.recipe_id = ? AND v.number = ?`, recipe, version)
	return says, checked, err
}

// carry gives a new version what was said of the one it's made from, which
// was number was: all of it if its ingredients are the same, but for the
// amounts. If not, a person has to look again, and what they said it had
// is a suggestion, unless what it was in has gone.
func carry(ctx context.Context, a *house.Act, recipe int64, was, now int, c Content) error {
	old, err := load(ctx, a, recipe, was)
	if err != nil {
		return err
	}
	says, checked, err := decided(ctx, a, recipe, was)
	if err != nil {
		return err
	}
	same := slices.Equal(reads(old.Version.Ingredients), reads(c.Ingredients))
	for _, code := range slices.Sorted(maps.Keys(says)) {
		s := says[code]
		if !same {
			if s.says == "no" || opens(s.because, old.Version.Ingredients) && !speaks(s.because, c.Ingredients) {
				continue
			}
			s.says = "maybe"
		}
		if err := say(ctx, a, recipe, now, code, s); err != nil {
			return err
		}
	}
	if same && checked {
		_, err = a.ExecContext(ctx, `UPDATE cooking_revisions SET checked = 1 WHERE recipe_id = ? AND number = ?`, recipe, now)
	}
	return err
}

// opens is whether a reason starts with one of these ingredients, or some of
// its name: "curry paste, often has shrimp" is of the green curry paste.
// "May have shrimp" can be of any.
func opens(because string, of []Ingredient) bool {
	first, _, _ := strings.Cut(because, ",")
	return len(words.Of(first)) > 0 && slices.ContainsFunc(of, func(g Ingredient) bool { return words.Named(first, words.Of(g.Name)) })
}

// speaks is whether a reason has a word of any of these ingredients.
func speaks(because string, of []Ingredient) bool {
	said := words.Of(because)
	return slices.ContainsFunc(of, func(g Ingredient) bool {
		return slices.ContainsFunc(words.Of(g.Name), func(w string) bool { return !slices.Contains(small, w) && words.Named(w, said) })
	})
}

// small words say nothing of which ingredient it is.
var small = []string{"a", "al", "amb", "and", "d", "de", "del", "el", "en", "for", "i", "in", "l", "la", "of", "per", "the", "with"}

// reads are what's read of ingredients to tell what's in them, whatever
// their order.
func reads(gs []Ingredient) []string {
	var out []string
	for _, g := range gs {
		name := noted(g.Name, g.Note)
		// The same words can be read otherwise: "butter / vegan butter".
		out = append(out, words.Key(name)+": "+strings.Join(read(name), " "))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

const iconNames = `SELECT id, name FROM cooking_icons ORDER BY id`

// SaveIcon adds an icon of the house's own, or changes the one whose
// number is its Code.
func (s *Store) SaveIcon(ctx context.Context, by house.By, i Icon) (action int64, err error) {
	return s.House.Do(ctx, by, "icon.add", "", func(a *house.Act) error {
		if i.Name = line(i.Name); i.Name == "" {
			return invalid("name", "cooking.error.name")
		}
		if !slices.Contains(Drawings, i.Drawing) {
			return invalid("drawing", "error.choice")
		}
		var look []string
		for _, w := range i.Words {
			if w = line(w); w != "" && words.Key(w) != words.Key(i.Name) && !slices.ContainsFunc(look, func(o string) bool { return words.Key(o) == words.Key(w) }) {
				look = append(look, w)
			}
		}
		a.Subject = i.Name
		if slices.Contains(Icons, words.Key(i.Name)) {
			return invalid("name", "cooking.error.taken", i.Name)
		}
		id, _ := strconv.ParseInt(i.Code, 10, 64)
		if err := taken(ctx, a, id, i.Name, iconNames); err != nil {
			return err
		}
		if i.Code == "" {
			_, err := a.ExecContext(ctx, `INSERT INTO cooking_icons (name, folded, drawing, words) VALUES (?, ?, ?, ?)`, i.Name, words.Key(i.Name), i.Drawing, list(look))
			return err
		}
		a.Kind = "icon.edit"
		if err := one(a.QueryRowContext(ctx, `SELECT id FROM cooking_icons WHERE id = ?`, id), &id); err != nil {
			return err
		}
		_, err := a.ExecContext(ctx, `UPDATE cooking_icons SET name = ?, folded = ?, drawing = ?, words = ? WHERE id = ?`, i.Name, words.Key(i.Name), i.Drawing, list(look), id)
		return err
	})
}

// RemoveIcon takes one of the house's own away, and off every recipe.
func (s *Store) RemoveIcon(ctx context.Context, by house.By, id int64) (action int64, err error) {
	return s.House.Do(ctx, by, "icon.remove", "", func(a *house.Act) error {
		if err := one(a.QueryRowContext(ctx, `SELECT name FROM cooking_icons WHERE id = ?`, id), &a.Subject); err != nil {
			return err
		}
		if _, err := a.ExecContext(ctx, `DELETE FROM cooking_contains WHERE icon = ?`, strconv.FormatInt(id, 10)); err != nil {
			return err
		}
		_, err := a.ExecContext(ctx, `DELETE FROM cooking_icons WHERE id = ?`, id)
		return err
	})
}

// ShowIcons sets which of the icons every house has are shown in this one.
func (s *Store) ShowIcons(ctx context.Context, by house.By, shown []string) (action int64, err error) {
	return s.House.Do(ctx, by, "icon.show", "", func(a *house.Act) error {
		for _, code := range Icons {
			q := `INSERT INTO cooking_hidden_icons (icon) VALUES (?) ON CONFLICT DO NOTHING`
			if slices.Contains(shown, code) {
				q = `DELETE FROM cooking_hidden_icons WHERE icon = ?`
			}
			if _, err := a.ExecContext(ctx, q, code); err != nil {
				return err
			}
		}
		return nil
	})
}
