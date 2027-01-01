package cooking

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// A Kitchen is what whoever suggests a recipe should know.
type Kitchen struct {
	Tastes    []Taste     // the household's first, then by person; never, avoid, loves
	Guests    []Guest     // by name
	Stock     []StockItem // by tier, then category and name
	Equipment []Equipment // what there is first
	Notes     []HouseNote
	Icons     []Icon // the house's own, by name
}

// A Taste is what someone won't eat, or loves.
type Taste struct {
	User     int64 // 0: the whole household, or Guest
	Guest    string
	Who      string // the person's name, or the guest's
	Strength string // one of Strengths
	Subject  string
	Note     string
}

// A StockItem is something the kitchen usually has.
type StockItem struct {
	Name     string
	Category string
	Tier     string // one of Tiers
	Note     string
	Out      bool // none right now
}

// Equipment is a tool the kitchen has, or that it's worth knowing it
// doesn't.
type Equipment struct {
	Name string
	Have bool
	Note string
}

// A HouseNote is how something is done here.
type HouseNote struct{ Topic, Text string }

var (
	Strengths = []string{"never", "avoid", "loves"} // avoid: unless they ask for it
	Tiers     = []string{"always", "usually", "sometimes"}
)

// Kitchen returns everything in it.
func (s *Store) Kitchen(ctx context.Context) (Kitchen, error) {
	return house.Read(ctx, s.House, func(tx *sql.Tx) (Kitchen, error) {
		var k Kitchen
		var err error
		if k.Tastes, err = tastes(ctx, tx, `WHERE t.guest_id IS NULL`); err != nil {
			return k, err
		}
		if k.Guests, err = guests(ctx, tx); err != nil {
			return k, err
		}
		if k.Stock, err = db.Collect(ctx, tx, func(r *sql.Rows, i *StockItem) error {
			return r.Scan(&i.Name, &i.Category, &i.Tier, &i.Note, &i.Out)
		}, `SELECT name, category, tier, note, out FROM cooking_stock
			ORDER BY CASE tier WHEN 'always' THEN 0 WHEN 'usually' THEN 1 ELSE 2 END, category COLLATE NOCASE, folded`); err != nil {
			return k, err
		}
		if k.Equipment, err = db.Collect(ctx, tx, func(r *sql.Rows, e *Equipment) error {
			return r.Scan(&e.Name, &e.Have, &e.Note)
		}, `SELECT name, have, note FROM cooking_equipment ORDER BY have DESC, folded`); err != nil {
			return k, err
		}
		k.Notes, err = db.Collect(ctx, tx, func(r *sql.Rows, n *HouseNote) error {
			return r.Scan(&n.Topic, &n.Text)
		}, `SELECT topic, text FROM cooking_house_notes ORDER BY folded`)
		if err != nil {
			return k, err
		}
		set, err := icons(ctx, tx)
		k.Icons = set.own
		return k, err
	})
}

// Never returns what someone here must not be given, for saying again
// wherever recipes are read or written. Guests aren't here unless they're
// coming, which only whoever asks knows.
func (s *Store) Never(ctx context.Context) ([]Taste, error) {
	return tastes(ctx, s.House.DB, `WHERE t.strength = 'never' AND t.guest_id IS NULL`)
}

func tastes(ctx context.Context, q db.Querier, where string) ([]Taste, error) {
	return db.Collect(ctx, q, func(r *sql.Rows, t *Taste) error {
		return r.Scan(&t.User, &t.Guest, &t.Who, &t.Strength, &t.Subject, &t.Note)
	}, `SELECT coalesce(t.user_id, 0), coalesce(g.name, ''), coalesce(u.display_name, g.name, ''), t.strength, t.subject, t.note
		FROM cooking_tastes t LEFT JOIN users u ON u.id = t.user_id LEFT JOIN cooking_guests g ON g.id = t.guest_id `+where+`
		ORDER BY coalesce(t.user_id, 0), CASE t.strength WHEN 'never' THEN 0 WHEN 'avoid' THEN 1 ELSE 2 END, t.folded`) // #nosec G202 -- the callers' constants
}

// A KitchenChange adds, changes or removes one thing in the kitchen, by
// its name.
type KitchenChange interface {
	apply(context.Context, *house.Act) (Changed, error)
}

// Changed says what a KitchenChange did.
type Changed struct {
	Kind     string // of action: "stock.move"; "" when there was nothing to change
	Name     string // what it did it to, as it's kept
	Was      string // what it was called, if that changed
	Who      string // whose taste, or "everyone"
	Out      bool   // it was added, but they're out of it
	From, To string // the tier or the strength it moved between
	// Like are other things whose name has this one's words, when it added
	// one: "miso" beside "white miso".
	Like []string
}

// An UnknownError is a change to something the kitchen doesn't have. It
// is house.ErrNotFound.
type UnknownError struct {
	Name string
	Like []string // what it may mean
}

func (e *UnknownError) Error() string { return e.Name + ": not in the kitchen" }
func (e *UnknownError) Unwrap() error { return house.ErrNotFound }

// UpdateKitchen makes changes as one action: all of them, or none.
func (s *Store) UpdateKitchen(ctx context.Context, by house.By, changes ...KitchenChange) (did []Changed, action int64, err error) {
	action, err = s.House.Do(ctx, by, "kitchen.update", "", func(a *house.Act) error {
		var names []string
		n := 0
		for _, c := range changes {
			d, err := c.apply(ctx, a)
			if err != nil {
				return err
			}
			did = append(did, d)
			if d.Kind != "" {
				if !slices.Contains(names, d.Name) {
					names = append(names, d.Name)
				}
				if a.Kind = d.Kind; n > 0 {
					a.Kind = "kitchen.update"
				}
				n++
			}
		}
		a.Subject = strings.Join(names, ", ")
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return did, action, nil
}

// The Set changes add what isn't there when they say enough of it, as
// each says, and don't rename it: a change to a name nothing has is an
// UnknownError. Only makes them just add, or just change.

// Only is which of the two a change is for: what an assistant says of
// something may be new or not, and a form knows.
type Only int

const (
	Either  Only = iota
	OnlyNew      // refused when it's there
	OnlyOld      // an UnknownError when it isn't
)

func (o Only) check(id int64, name string, like []string) error {
	switch {
	case o == OnlyNew && id != 0:
		return invalid("name", "cooking.error.taken", name)
	case o == OnlyOld && id == 0:
		return &UnknownError{name, like}
	}
	return nil
}

// SetTaste adds a taste, with its Strength, or changes the one its person
// has of the same subject. The person is by ID; 0 is the household. A
// guest is by name, and added if they're new and so is the taste.
type SetTaste struct {
	User     int64
	Guest    string // "": User's
	Subject  string
	Strength string  // "": as it was
	Rename   string  // "": as it was
	Note     *string // nil: as it was
	Only     Only
}

// RemoveTaste takes one away.
type RemoveTaste struct {
	User    int64
	Guest   string // "": User's
	Subject string
}

// SetStock adds something to the stock, with its Tier, or changes it.
type SetStock struct {
	Name     string
	Tier     string // "": as it was
	Rename   string // "": as it was
	Category *string
	Note     *string
	Out      *bool
	Only     Only
}

// RemoveStock takes something out of the stock for good.
type RemoveStock struct{ Name string }

// SetEquipment adds a tool, with whether they Have it, or changes it.
type SetEquipment struct {
	Name   string
	Rename string
	Have   *bool // nil: as it was
	Note   *string
	Only   Only
}

type RemoveEquipment struct{ Name string }

// SetHouseNote writes what's said about a topic.
type SetHouseNote struct {
	Topic, Rename, Text string
	Was                 *string // the text it's changed from; nil: any
	Only                Only
}

// A RewrittenError is a new text for a house note that someone else has
// given another one since.
type RewrittenError struct{ Now string }

func (e *RewrittenError) Error() string { return "the note says something else now" }
func (e *RewrittenError) Unwrap() error { return house.ErrChanged }

type RemoveHouseNote struct{ Topic string }

// named finds, among a table's names, the one that is name but for
// accents and capitals, and those that have all its words.
func named(ctx context.Context, a *house.Act, name, query string, args ...any) (id int64, is string, like []string, err error) {
	if name = line(name); name == "" {
		return 0, "", nil, invalid("name", "cooking.error.name")
	}
	type row struct {
		id   int64
		name string
	}
	all, err := db.Collect(ctx, a, func(r *sql.Rows, v *row) error { return r.Scan(&v.id, &v.name) }, query, args...)
	if err != nil {
		return 0, "", nil, err
	}
	for _, r := range all {
		if words.Key(r.name) == words.Key(name) {
			return r.id, r.name, nil, nil
		}
		// One without words ("🍋") is like nothing.
		if n, m := words.Of(name), words.Of(r.name); len(n) > 0 && len(m) > 0 && (words.Named(name, m) || words.Named(r.name, n)) {
			like = append(like, r.name)
		}
	}
	return 0, name, like, nil
}

// to is what a field becomes: as it was, unless it's given.
func to(was, now string) string {
	if now = line(now); now != "" {
		return now
	}
	return was
}

// renamed is the old name, if the new one is another.
func renamed(was, now string) string {
	if was == now {
		return ""
	}
	return was
}

func toPtr(was string, now *string) string {
	if now == nil {
		return was
	}
	return line(*now)
}

// taken refuses a name that a row other than id has.
func taken(ctx context.Context, a *house.Act, id int64, name, query string, args ...any) error {
	other, is, _, err := named(ctx, a, name, query, args...)
	if err == nil && other != 0 && other != id {
		return invalid("name", "cooking.error.taken", is)
	}
	return err
}

// change runs an UPDATE and says kind if it changed the row. It must have
// "WHERE id = ?" last.
func (d *Changed) change(ctx context.Context, a *house.Act, kind string, same bool, query string, args ...any) error {
	if same {
		return nil
	}
	d.Kind = kind
	_, err := a.ExecContext(ctx, query, args...)
	return err
}

const tasteNames = `SELECT id, subject FROM cooking_tastes WHERE coalesce(user_id, 0) = ? AND coalesce(guest_id, 0) = ? ORDER BY id`

func (c SetTaste) apply(ctx context.Context, a *house.Act) (Changed, error) {
	o, err := ownerOf(ctx, a, c.User, c.Guest, c.Strength != "" && c.Rename == "" && c.Only != OnlyOld)
	if err != nil {
		return Changed{}, err
	}
	id, name, like, err := named(ctx, a, c.Subject, tasteNames, o.user, o.guest)
	if err == nil {
		err = c.Only.check(id, name, like)
	}
	if err != nil {
		return Changed{}, err
	}
	if c.Strength != "" && !slices.Contains(Strengths, c.Strength) {
		return Changed{}, invalid("strength", "error.choice")
	}
	if id == 0 {
		if c.Strength == "" || c.Rename != "" {
			return Changed{}, &UnknownError{name, like}
		}
		d := Changed{Kind: "taste.add", Name: name, Who: o.says, To: c.Strength, Like: like}
		_, err := a.ExecContext(ctx, `INSERT INTO cooking_tastes (user_id, guest_id, strength, subject, folded, note) VALUES (?, ?, ?, ?, ?, ?)`, null(o.user), null(o.guest), c.Strength, d.Name, words.Key(d.Name), toPtr("", c.Note))
		return d, err
	}
	var was Taste
	if err := a.QueryRowContext(ctx, `SELECT strength, subject, note FROM cooking_tastes WHERE id = ?`, id).Scan(&was.Strength, &was.Subject, &was.Note); err != nil {
		return Changed{}, err
	}
	now := Taste{Strength: to(was.Strength, c.Strength), Subject: to(was.Subject, c.Rename), Note: toPtr(was.Note, c.Note)}
	if err := taken(ctx, a, id, now.Subject, tasteNames, o.user, o.guest); err != nil {
		return Changed{}, err
	}
	d := Changed{Name: now.Subject, Was: renamed(was.Subject, now.Subject), Who: o.says}
	if now.Strength != was.Strength {
		d.From, d.To = was.Strength, now.Strength
	}
	return d, d.change(ctx, a, "taste.edit", now == was,
		`UPDATE cooking_tastes SET strength = ?, subject = ?, folded = ?, note = ? WHERE id = ?`, now.Strength, now.Subject, words.Key(now.Subject), now.Note, id)
}

func (c RemoveTaste) apply(ctx context.Context, a *house.Act) (Changed, error) {
	o, err := ownerOf(ctx, a, c.User, c.Guest, false)
	if err != nil {
		return Changed{}, err
	}
	d, err := remove(ctx, a, "taste.remove", c.Subject, `DELETE FROM cooking_tastes WHERE id = ?`, tasteNames, o.user, o.guest)
	d.Who = o.says
	return d, err
}

// remove deletes the row that has name.
func remove(ctx context.Context, a *house.Act, kind, name, del, names string, args ...any) (Changed, error) {
	id, name, like, err := named(ctx, a, name, names, args...)
	if err != nil {
		return Changed{}, err
	}
	if id == 0 {
		return Changed{}, &UnknownError{name, like}
	}
	_, err = a.ExecContext(ctx, del, id)
	return Changed{Kind: kind, Name: name}, err
}

const stockNames = `SELECT id, name FROM cooking_stock ORDER BY id`

func (c SetStock) apply(ctx context.Context, a *house.Act) (Changed, error) {
	id, name, like, err := named(ctx, a, c.Name, stockNames)
	if err == nil {
		err = c.Only.check(id, name, like)
	}
	if err != nil {
		return Changed{}, err
	}
	if c.Tier != "" && !slices.Contains(Tiers, c.Tier) {
		return Changed{}, invalid("tier", "error.choice")
	}
	if id == 0 {
		if c.Tier == "" || c.Rename != "" {
			return Changed{}, &UnknownError{name, like}
		}
		d := Changed{Kind: "stock.add", Name: name, To: c.Tier, Out: c.Out != nil && *c.Out, Like: like}
		_, err := a.ExecContext(ctx, `INSERT INTO cooking_stock (name, folded, category, tier, note, out) VALUES (?, ?, ?, ?, ?, ?)`,
			d.Name, words.Key(d.Name), toPtr("", c.Category), c.Tier, toPtr("", c.Note), d.Out)
		return d, err
	}
	var was StockItem
	if err := a.QueryRowContext(ctx, `SELECT name, category, tier, note, out FROM cooking_stock WHERE id = ?`, id).Scan(&was.Name, &was.Category, &was.Tier, &was.Note, &was.Out); err != nil {
		return Changed{}, err
	}
	now := StockItem{Name: to(was.Name, c.Rename), Category: toPtr(was.Category, c.Category), Tier: to(was.Tier, c.Tier), Note: toPtr(was.Note, c.Note), Out: was.Out}
	if c.Out != nil {
		now.Out = *c.Out
	}
	if err := taken(ctx, a, id, now.Name, stockNames); err != nil {
		return Changed{}, err
	}
	d := Changed{Name: now.Name, Was: renamed(was.Name, now.Name)}
	kind := "stock.edit"
	if now.Tier != was.Tier {
		kind, d.From, d.To = "stock.move", was.Tier, now.Tier
	}
	switch { // says more than a move
	case now.Out && !was.Out:
		kind = "stock.out"
	case was.Out && !now.Out:
		kind = "stock.back"
	}
	return d, d.change(ctx, a, kind, now == was,
		`UPDATE cooking_stock SET name = ?, folded = ?, category = ?, tier = ?, note = ?, bought = CASE WHEN out = ?6 THEN bought END, out = ?6 WHERE id = ?`, now.Name, words.Key(now.Name), now.Category, now.Tier, now.Note, now.Out, id)
}

func (c RemoveStock) apply(ctx context.Context, a *house.Act) (Changed, error) {
	return remove(ctx, a, "stock.remove", c.Name, `DELETE FROM cooking_stock WHERE id = ?`, stockNames)
}

const equipmentNames = `SELECT id, name FROM cooking_equipment ORDER BY id`

func (c SetEquipment) apply(ctx context.Context, a *house.Act) (Changed, error) {
	id, name, like, err := named(ctx, a, c.Name, equipmentNames)
	if err == nil {
		err = c.Only.check(id, name, like)
	}
	if err != nil {
		return Changed{}, err
	}
	if id == 0 {
		if c.Have == nil || c.Rename != "" {
			return Changed{}, &UnknownError{name, like}
		}
		d := Changed{Kind: "equipment.add", Name: name, Like: like}
		_, err := a.ExecContext(ctx, `INSERT INTO cooking_equipment (name, folded, have, note) VALUES (?, ?, ?, ?)`, d.Name, words.Key(d.Name), *c.Have, toPtr("", c.Note))
		return d, err
	}
	var was Equipment
	if err := a.QueryRowContext(ctx, `SELECT name, have, note FROM cooking_equipment WHERE id = ?`, id).Scan(&was.Name, &was.Have, &was.Note); err != nil {
		return Changed{}, err
	}
	now := Equipment{Name: to(was.Name, c.Rename), Have: was.Have, Note: toPtr(was.Note, c.Note)}
	if c.Have != nil {
		now.Have = *c.Have
	}
	if err := taken(ctx, a, id, now.Name, equipmentNames); err != nil {
		return Changed{}, err
	}
	d := Changed{Name: now.Name, Was: renamed(was.Name, now.Name)}
	return d, d.change(ctx, a, "equipment.edit", now == was, `UPDATE cooking_equipment SET name = ?, folded = ?, have = ?, note = ? WHERE id = ?`, now.Name, words.Key(now.Name), now.Have, now.Note, id)
}

func (c RemoveEquipment) apply(ctx context.Context, a *house.Act) (Changed, error) {
	return remove(ctx, a, "equipment.remove", c.Name, `DELETE FROM cooking_equipment WHERE id = ?`, equipmentNames)
}

const noteTopics = `SELECT id, topic FROM cooking_house_notes ORDER BY id`

func (c SetHouseNote) apply(ctx context.Context, a *house.Act) (Changed, error) {
	id, name, like, err := named(ctx, a, c.Topic, noteTopics)
	if err == nil {
		err = c.Only.check(id, name, like)
	}
	if err != nil {
		return Changed{}, err
	}
	was := HouseNote{Topic: name}
	if id == 0 && c.Rename != "" {
		return Changed{}, &UnknownError{name, like}
	}
	if id != 0 {
		if err := a.QueryRowContext(ctx, `SELECT text FROM cooking_house_notes WHERE id = ?`, id).Scan(&was.Text); err != nil {
			return Changed{}, err
		}
	}
	now := HouseNote{Topic: to(was.Topic, c.Rename), Text: was.Text}
	if t := text(c.Text); t != "" {
		if id != 0 && c.Was != nil && was.Text != text(*c.Was) && was.Text != t {
			return Changed{}, &RewrittenError{was.Text}
		}
		now.Text = t
	}
	if now.Text == "" {
		return Changed{}, invalid("text", "cooking.error.note")
	}
	if err := taken(ctx, a, id, now.Topic, noteTopics); err != nil {
		return Changed{}, err
	}
	d := Changed{Name: now.Topic, Was: renamed(was.Topic, now.Topic)}
	if id == 0 {
		d.Kind, d.Like = "house_note.add", like
		_, err := a.ExecContext(ctx, `INSERT INTO cooking_house_notes (topic, folded, text) VALUES (?, ?, ?)`, now.Topic, words.Key(now.Topic), now.Text)
		return d, err
	}
	return d, d.change(ctx, a, "house_note.edit", now == was, `UPDATE cooking_house_notes SET topic = ?, folded = ?, text = ? WHERE id = ?`, now.Topic, words.Key(now.Topic), now.Text, id)
}

func (c RemoveHouseNote) apply(ctx context.Context, a *house.Act) (Changed, error) {
	return remove(ctx, a, "house_note.remove", c.Topic, `DELETE FROM cooking_house_notes WHERE id = ?`, noteTopics)
}
