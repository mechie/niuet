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

// A Guest is someone who visits. Their tastes count only when they're
// coming.
type Guest struct {
	Name   string
	Tastes []Taste // never, avoid, loves
}

// SetGuest adds a guest, or renames one. SetTaste adds the one it's for too.
type SetGuest struct {
	Name   string
	Rename string // "": as it was
	Only   Only
}

// RemoveGuest takes one away, with their tastes.
type RemoveGuest struct{ Name string }

const guestNames = `SELECT id, name FROM cooking_guests ORDER BY id`

func guests(ctx context.Context, q db.Querier) ([]Guest, error) {
	all, err := db.Collect(ctx, q, func(r *sql.Rows, g *Guest) error { return r.Scan(&g.Name) }, `SELECT name FROM cooking_guests ORDER BY folded`)
	if err != nil {
		return nil, err
	}
	ts, err := tastes(ctx, q, `WHERE t.guest_id IS NOT NULL`)
	for _, t := range ts {
		i := slices.IndexFunc(all, func(g Guest) bool { return g.Name == t.Guest })
		all[i].Tastes = append(all[i].Tastes, t)
	}
	return all, err
}

// newGuest adds one. Someone who lives here isn't a guest, and two people
// by one name would have their limits mixed up.
func newGuest(ctx context.Context, a *house.Act, name string) (id int64, err error) {
	if err := visits(ctx, a, name); err != nil {
		return 0, err
	}
	err = a.QueryRowContext(ctx, `INSERT INTO cooking_guests (name, folded) VALUES (?, ?) RETURNING id`, name, words.Key(name)).Scan(&id)
	return id, err
}

func visits(ctx context.Context, a *house.Act, name string) error {
	people, err := db.Collect(ctx, a, func(r *sql.Rows, n *string) error { return r.Scan(n) }, `SELECT display_name FROM users`)
	if err == nil && slices.ContainsFunc(people, func(n string) bool { return words.Key(n) == words.Key(name) }) {
		return invalid("name", "cooking.error.lives_here", name)
	}
	return err
}

func (c SetGuest) apply(ctx context.Context, a *house.Act) (Changed, error) {
	id, name, like, err := named(ctx, a, c.Name, guestNames)
	if err == nil {
		err = c.Only.check(id, name, like)
	}
	if err != nil {
		return Changed{}, err
	}
	if id == 0 {
		if c.Rename != "" {
			return Changed{}, &UnknownError{name, like}
		}
		_, err := newGuest(ctx, a, name)
		return Changed{Kind: "guest.add", Name: name, Like: like}, err
	}
	now := to(name, c.Rename)
	if err := taken(ctx, a, id, now, guestNames); err != nil {
		return Changed{}, err
	}
	if now != name {
		if err := visits(ctx, a, now); err != nil {
			return Changed{}, err
		}
	}
	d := Changed{Name: now, Was: renamed(name, now)}
	return d, d.change(ctx, a, "guest.edit", now == name, `UPDATE cooking_guests SET name = ?, folded = ? WHERE id = ?`, now, words.Key(now), id)
}

func (c RemoveGuest) apply(ctx context.Context, a *house.Act) (Changed, error) {
	id, name, like, err := named(ctx, a, c.Name, guestNames)
	if err != nil {
		return Changed{}, err
	}
	if id == 0 {
		return Changed{}, &UnknownError{name, like}
	}
	for _, q := range []string{`DELETE FROM cooking_tastes WHERE guest_id = ?`, `DELETE FROM cooking_guests WHERE id = ?`} {
		if _, err := a.ExecContext(ctx, q, id); err != nil {
			return Changed{}, err
		}
	}
	return Changed{Kind: "guest.remove", Name: name}, nil
}

// An owner is who a taste is of.
type owner struct {
	user, guest int64  // 0 and 0: everyone here
	says        string // to assistants
}

// ownerOf finds who a taste is of: a guest by name, or else a person by ID
// or 0. A guest who isn't there is added with add, and otherwise an
// UnknownError.
func ownerOf(ctx context.Context, a *house.Act, user int64, guest string, add bool) (owner, error) {
	if guest == "" {
		if user == 0 {
			return owner{says: "everyone"}, nil
		}
		o := owner{user: user}
		return o, one(a.QueryRowContext(ctx, `SELECT display_name FROM users WHERE id = ?`, user), &o.says)
	}
	id, name, like, err := named(ctx, a, guest, guestNames)
	if err != nil {
		return owner{}, err
	}
	if id != 0 {
		return owner{guest: id, says: name + ", a guest"}, nil
	}
	if !add {
		return owner{}, &UnknownError{name, like}
	}
	o := owner{says: name + ", a new guest"}
	if len(like) > 0 {
		o.says += "; there's also " + strings.Join(like, " and ")
	}
	o.guest, err = newGuest(ctx, a, name)
	return o, err
}
