package lists

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// An Update is changes to several lists. Lists and items go by name, as
// they're spoken of.
type Update struct {
	Create                    []string // lists; those that exist stay as they are
	Add, Tick, Untick, Remove []On
	Remind                    []ToRemind
	Forget                    []On // reminders, and not the items
	Move                      []Move
}

// ToRemind is a reminder for some items, for whoever has the name For.
type ToRemind struct {
	On
	Reminder
	For string
}

// On is some items of a list.
type On struct {
	List  string
	Items []string
}

// A Move is items going from one list to another.
type Move struct {
	From, To string
	Items    []string
}

// Done is one thing an Update did, or found done.
type Done struct {
	List string // as it's called
	Kind string // of action; "": it was so already
	Item string // as it's written; "": the list itself
	From string // the list a moved one was on
	When string // when it's to do, if that's what was done
	Like []string
	// Thing is what's in the kitchen's stock again with a tick, or out
	// again without it; "": nothing.
	Thing string
}

// An UnknownError is a change to a list or an item that isn't there. It
// is house.ErrNotFound.
type UnknownError struct {
	Name string
	List string   // the item's; "": it's a list
	Has  []string // what there is: every list, or the items it may mean
}

func (e *UnknownError) Error() string { return e.Name + ": not there" }
func (e *UnknownError) Unwrap() error { return house.ErrNotFound }

// Update makes changes as one action: all of them, or none.
func (s *Store) Update(ctx context.Context, by house.By, u Update) (did []Done, action int64, err error) {
	action, err = s.House.Do(ctx, by, "lists.update", "", func(a *house.Act) error {
		if did, err = s.apply(ctx, a, u); err != nil {
			return err
		}
		var names, abouts []string
		var last Done
		one := true // every change is to an item, and of one kind
		for _, d := range did {
			if d.Kind != "" {
				last = d
			}
			switch {
			case d.Kind == "":
			case d.Item == "":
				one = false
				a.Kind, names, abouts = d.Kind, append(names, d.List), append(abouts, d.List)
			default:
				one = one && (len(names) == 0 || a.Kind == d.Kind)
				a.Kind, names, abouts = d.Kind, append(names, d.Item), append(abouts, about(d.Item, d.List))
			}
		}
		if len(names) > 1 {
			if abouts = names; !one {
				a.Kind = "lists.update"
			}
		}
		a.Subject = strings.Join(abouts, ", ")
		if len(names) == 1 && last.Thing != "" {
			a.Kind, a.Subject = stockKind(last.Kind == "item.tick"), last.Thing
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return did, action, nil
}

func (s *Store) apply(ctx context.Context, a *house.Act, u Update) (did []Done, err error) {
	for _, name := range u.Create {
		open, err := lists(ctx, a, inUse)
		if err != nil {
			return nil, err
		}
		l, isNew, err := newList(ctx, a, name)
		if err != nil {
			return nil, err
		}
		d := Done{List: l.Name}
		switch {
		case isNew:
			d.Kind = "list.add"
			for _, o := range open {
				if alike(o.Name, name) {
					d.Like = append(d.Like, o.Name)
				}
			}
		case l.Archived:
			d.Kind = "list.unarchive"
		}
		did = append(did, d)
	}
	for _, on := range u.Add {
		l, err := known(ctx, a, on.List)
		if err != nil {
			return nil, err
		}
		for _, text := range on.Items {
			i, isNew, err := addItem(ctx, a, l.ID, text, 0)
			if err != nil {
				return nil, err
			}
			d := Done{List: l.Name, Item: i.Text}
			if isNew {
				d.Kind = "item.add"
			} else if i.Ticked {
				d.Kind = "item.untick"
			}
			did = append(did, d)
		}
	}
	each := func(ons []On, kind string, do func(Item) (changed bool, thing string, err error)) error {
		for _, on := range ons {
			l, err := known(ctx, a, on.List)
			if err != nil {
				return err
			}
			for _, text := range on.Items {
				i, err := knownItem(ctx, a, l, text)
				if err != nil {
					return err
				}
				changed, thing, err := do(i)
				if err != nil {
					return err
				}
				d := Done{List: l.Name, Item: i.Text, Thing: thing}
				if changed {
					d.Kind = kind
				}
				did = append(did, d)
			}
		}
		return nil
	}
	ticked := func(on bool) func(Item) (bool, string, error) {
		return func(i Item) (bool, string, error) {
			thing, err := s.tickStock(ctx, a, i, on, a.At)
			return i.Ticked != on, thing, err
		}
	}
	if err := each(u.Tick, "item.tick", ticked(true)); err != nil {
		return nil, err
	}
	if err := each(u.Untick, "item.untick", ticked(false)); err != nil {
		return nil, err
	}
	for _, r := range u.Remind {
		if r.User, err = called(ctx, a, a.By, r.For); err != nil {
			return nil, err
		}
		if err := each([]On{r.On}, "item.remind", func(i Item) (bool, string, error) { return true, "", remind(ctx, a, i, r.Reminder) }); err != nil {
			return nil, err
		}
		for i := len(did) - len(r.Items); i < len(did); i++ {
			l, err := known(ctx, a, r.List)
			if err != nil {
				return nil, err
			}
			it, err := knownItem(ctx, a, l, did[i].Item)
			if err != nil {
				return nil, err
			}
			did[i].When = it.Reminder.plain(it.Ticked)
		}
	}
	if err := each(u.Forget, "item.unremind", func(i Item) (bool, string, error) { return i.Reminder != nil, "", forgetReminder(ctx, a, i.ID) }); err != nil {
		return nil, err
	}
	for _, m := range u.Move {
		moved, err := m.apply(ctx, a)
		if err != nil {
			return nil, err
		}
		did = append(did, moved...)
	}
	err = each(u.Remove, "item.remove", func(i Item) (bool, string, error) { return true, "", removeItem(ctx, a, i) })
	return did, err
}

func (m Move) apply(ctx context.Context, a *house.Act) (did []Done, err error) {
	from, err := known(ctx, a, m.From)
	if err != nil {
		return nil, err
	}
	to, err := known(ctx, a, m.To)
	if err != nil {
		return nil, err
	}
	for _, text := range m.Items {
		i, err := knownItem(ctx, a, from, text)
		if err != nil {
			return nil, err
		}
		if from.ID == to.ID {
			did = append(did, Done{List: to.Name, Item: i.Text})
			continue
		}
		there, err := itemsOf(ctx, a, to.ID)
		if err != nil {
			return nil, err
		}
		if other := pick(there, itemText, i.Text); other.ID != 0 {
			err = merge(ctx, a, i, other, to.ID)
		} else {
			err = moveItem(ctx, a, i, to.ID)
		}
		if err != nil {
			return nil, err
		}
		did = append(did, Done{List: to.Name, Kind: "item.move", Item: i.Text, From: from.Name})
	}
	return did, nil
}

// merge moves an item to a list that has it too. That one stays, since a
// phone may have a tick for it that's still to be sent, and is to do if
// either was, for whoever wanted the item if only that one was. It's what
// was last put there, if the item was, and has the item's reminder if it has
// none.
func merge(ctx context.Context, a *house.Act, i, other Item, to int64) error {
	var put, by sql.NullInt64
	if err := a.QueryRowContext(ctx, `SELECT put, added_by FROM lists_items WHERE id = ?`, i.ID).Scan(&put, &by); err != nil {
		return err
	}
	if i.Reminder != nil && i.Reminder.Day != "" && other.Reminder == nil {
		if _, err := a.ExecContext(ctx, `UPDATE lists_reminders SET item_id = ? WHERE item_id = ?`, other.ID, i.ID); err != nil {
			return err
		}
	}
	if err := removeItem(ctx, a, i); err != nil {
		return err
	}
	if other.Ticked && !i.Ticked {
		if err := tick(ctx, a, other, false, a.At); err != nil {
			return err
		}
		if err := moveItem(ctx, a, other, to); err != nil { // to the end, as if added again
			return err
		}
		if _, err := a.ExecContext(ctx, `UPDATE lists_items SET added_by = ? WHERE id = ?`, by, other.ID); err != nil {
			return err
		}
	}
	if !put.Valid {
		return nil
	}
	_, err := a.ExecContext(ctx, `UPDATE lists_items SET put = max(coalesce(put, 0), ?) WHERE id = ?`, put.Int64, other.ID)
	return err
}

func itemText(i Item) string { return i.Text }

// alike reports whether one of two names has all the other's words. One
// without any ("🍋") is like no other.
func alike(a, b string) bool {
	x, y := words.Of(a), words.Of(b)
	return len(x) > 0 && len(y) > 0 && (words.Named(a, y) || words.Named(b, x))
}

// known finds a list in use by its name.
func known(ctx context.Context, q db.Querier, name string) (List, error) {
	all, err := lists(ctx, q, inUse)
	if err != nil {
		return List{}, err
	}
	name = words.Line(name)
	l := pick(all, func(l List) string { return l.Name }, name)
	if l.ID != 0 {
		return l, nil
	}
	// The closest first.
	slices.SortStableFunc(all, func(a, b List) int {
		switch x, y := alike(a.Name, name), alike(b.Name, name); {
		case x == y:
			return 0
		case x:
			return -1
		}
		return 1
	})
	e := &UnknownError{Name: name}
	for _, l := range all {
		e.Has = append(e.Has, l.Name)
	}
	return List{}, e
}

// knownItem finds an item of a list by what it says.
func knownItem(ctx context.Context, q db.Querier, l List, text string) (Item, error) {
	all, err := itemsOf(ctx, q, l.ID)
	if err != nil {
		return Item{}, err
	}
	text = words.Line(text)
	i := pick(all, itemText, text)
	if i.ID != 0 {
		return i, nil
	}
	e := &UnknownError{Name: text, List: l.Name}
	for _, i := range all {
		if alike(i.Text, text) {
			e.Has = append(e.Has, i.Text)
		}
	}
	return Item{}, e
}
