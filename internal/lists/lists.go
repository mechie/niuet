// Package lists is the shared lists: the shopping, and whatever else two
// people tick off together.
package lists

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/words"
)

// A Store reads and changes the section's data.
type Store struct {
	House *house.House
	// Stock hears of what's ticked, as bought; the zero Stock: nobody does.
	Stock web.Stock
}

// A List is one list, without its items.
type List struct {
	ID       int64
	Name     string
	Archived bool
	// ShopOrder: it goes as the shop does, and not as things were added.
	ShopOrder bool
	Open      int // items still to do
}

// An Item is a line of a list.
type Item struct {
	ID     int64
	List   int64
	Text   string
	By     string // who added it, or put it back; "": the app itself
	Ticked bool
	// Reminder is when it's to do; nil: whenever.
	Reminder *Reminder
}

const listQuery = `SELECT l.id, l.name, l.archived, l.shop_order, (SELECT count(*) FROM lists_items i WHERE i.list_id = l.id AND i.ticked_at IS NULL)
	FROM lists_lists l `

func lists(ctx context.Context, q db.Querier, where string, args ...any) ([]List, error) {
	return db.Collect(ctx, q, func(r *sql.Rows, l *List) error {
		return r.Scan(&l.ID, &l.Name, &l.Archived, &l.ShopOrder, &l.Open)
	}, listQuery+where, args...)
}

// inUse are the lists that aren't archived.
const inUse = `WHERE NOT l.archived ORDER BY l.id`

// Lists returns the lists in use, or the archived ones, oldest first.
func (s *Store) Lists(ctx context.Context, archived bool) ([]List, error) {
	return lists(ctx, s.House.DB, `WHERE l.archived = ? ORDER BY l.id`, archived)
}

// List returns one list with its items: those still to do in their order,
// then the ticked ones, the last ticked first.
func (s *Store) List(ctx context.Context, id int64) (List, []Item, error) {
	var l List
	all, err := house.Read(ctx, s.House, func(tx *sql.Tx) (all []Item, err error) {
		if l, err = list(ctx, tx, id); err != nil {
			return nil, err
		}
		return shown(ctx, tx, l, s.House.Today)
	})
	return l, all, err
}

func itemsOf(ctx context.Context, q db.Querier, list int64) ([]Item, error) {
	return items(ctx, q, `WHERE i.list_id = ?`, list)
}

// split parts a list's items into those still to do and the ticked ones.
func split(all []Item) (open, ticked []Item) {
	i := slices.IndexFunc(all, func(i Item) bool { return i.Ticked })
	if i < 0 {
		i = len(all)
	}
	return all[:i], all[i:]
}

func list(ctx context.Context, q db.Querier, id int64) (List, error) {
	return the(lists(ctx, q, `WHERE l.id = ?`, id))
}

func items(ctx context.Context, q db.Querier, where string, args ...any) ([]Item, error) {
	return db.Collect(ctx, q, func(row *sql.Rows, i *Item) error {
		var has bool
		var r Reminder
		err := row.Scan(&i.ID, &i.List, &i.Text, &i.By, &i.Ticked, &has, &r.Day, &r.Time, &r.Zone, &r.Every, &r.Unit, &r.Fixed, &r.since, &r.User, &r.Who)
		if has {
			i.Reminder = &r
		}
		return err
	}, `SELECT i.id, i.list_id, i.text, coalesce(u.display_name, ''), i.ticked_at IS NOT NULL,
			r.id IS NOT NULL, coalesce(r.day, ''), coalesce(r.time, ''), coalesce(r.zone, ''), coalesce(r.every, 0), coalesce(r.unit, ''), coalesce(r.fixed, 0),
			coalesce(r.since, ''), coalesce(r.user_id, 0), coalesce(w.display_name, '')
		FROM lists_items i LEFT JOIN users u ON u.id = i.added_by LEFT JOIN lists_reminders r ON r.item_id = i.id LEFT JOIN users w ON w.id = r.user_id `+where+`
		ORDER BY i.ticked_at IS NOT NULL, i.ticked_at DESC, i.position, i.id`, args...)
}

// item returns one of a list's.
func item(ctx context.Context, q db.Querier, list, id int64) (Item, error) {
	return the(items(ctx, q, `WHERE i.list_id = ? AND i.id = ?`, list, id))
}

// the is the one row found, or house.ErrNotFound.
func the[T any](found []T, err error) (T, error) {
	if err == nil && len(found) == 0 {
		err = house.ErrNotFound
	}
	if err != nil {
		var none T
		return none, err
	}
	return found[0], nil
}

// Item returns one of a list's items.
func (s *Store) Item(ctx context.Context, list, id int64) (Item, error) {
	return item(ctx, s.House.DB, list, id)
}

// named finds the list called name, but for accents and capitals; the ID
// is 0 when there's none.
func named(ctx context.Context, q db.Querier, name string) (List, error) {
	all, err := lists(ctx, q, `ORDER BY l.id`)
	if err != nil {
		return List{}, err
	}
	name = words.Line(name)
	return pick(all, func(l List) string { return l.Name }, name), nil
}

// pick is the one of all that text names, by its words.Key as the tables
// keep it.
func pick[T any](all []T, is func(T) string, text string) T {
	i := slices.IndexFunc(all, func(v T) bool { return words.Key(is(v)) == words.Key(text) })
	if i < 0 {
		var none T
		return none
	}
	return all[i]
}

// NewList makes a list and returns its ID. One that already has the name
// is brought back if it's archived, and otherwise left as it is.
func (s *Store) NewList(ctx context.Context, by house.By, name string) (id, action int64, err error) {
	name = words.Line(name)
	action, err = s.House.Do(ctx, by, "list.add", name, func(a *house.Act) error {
		l, _, err := newList(ctx, a, name)
		id, a.Subject = l.ID, l.Name
		if l.Archived {
			a.Kind = "list.unarchive"
		}
		return err
	})
	if err != nil {
		return 0, 0, err
	}
	return id, action, nil
}

// newList returns the list called name as it was, and whether it's new.
func newList(ctx context.Context, a *house.Act, name string) (l List, isNew bool, err error) {
	if name = words.Line(name); name == "" {
		return l, false, house.Invalid("name", "lists.error.name")
	}
	if l, err = named(ctx, a, name); err != nil {
		return l, false, err
	}
	if l.ID != 0 {
		_, err = a.ExecContext(ctx, `UPDATE lists_lists SET archived = 0 WHERE id = ?`, l.ID)
		return l, false, err
	}
	l.Name = name
	err = a.QueryRowContext(ctx, `INSERT INTO lists_lists (name, folded) VALUES (?, ?) RETURNING id`, name, words.Key(name)).Scan(&l.ID)
	return l, true, err
}

// Rename calls a list something else.
func (s *Store) Rename(ctx context.Context, by house.By, id int64, name string) (int64, error) {
	name = words.Line(name)
	return s.House.Do(ctx, by, "list.rename", name, func(a *house.Act) error {
		if _, err := list(ctx, a, id); err != nil {
			return err
		}
		if name == "" {
			return house.Invalid("name", "lists.error.name")
		}
		if other, err := named(ctx, a, name); err != nil {
			return err
		} else if other.ID != 0 && other.ID != id {
			return house.Invalid("name", "lists.error.taken", other.Name)
		}
		_, err := a.ExecContext(ctx, `UPDATE lists_lists SET name = ?, folded = ? WHERE id = ?`, name, words.Key(name), id)
		return err
	})
}

// on does something to a list, under its name.
func (s *Store) on(ctx context.Context, by house.By, kind string, id int64, statements ...string) (int64, error) {
	return s.House.Do(ctx, by, kind, "", func(a *house.Act) error {
		l, err := list(ctx, a, id)
		if err != nil {
			return err
		}
		a.Subject = l.Name
		for _, q := range statements {
			if _, err := a.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// Archive puts a list away, with what's on it.
func (s *Store) Archive(ctx context.Context, by house.By, id int64) (int64, error) {
	return s.on(ctx, by, "list.archive", id, `UPDATE lists_lists SET archived = 1 WHERE id = ?`)
}

// Unarchive brings one back.
func (s *Store) Unarchive(ctx context.Context, by house.By, id int64) (int64, error) {
	return s.on(ctx, by, "list.unarchive", id, `UPDATE lists_lists SET archived = 0 WHERE id = ?`)
}

// Delete deletes a list and what's on it.
func (s *Store) Delete(ctx context.Context, by house.By, id int64) (int64, error) {
	return s.on(ctx, by, "list.delete", id, `DELETE FROM lists_reminders WHERE item_id IN (SELECT id FROM lists_items WHERE list_id = ?)`,
		`DELETE FROM lists_items WHERE list_id = ?`, `DELETE FROM lists_lists WHERE id = ?`)
}

// Clear takes the ticked items off a list, but for those that are to do
// again another day.
func (s *Store) Clear(ctx context.Context, by house.By, id int64) (int64, error) {
	return s.on(ctx, by, "list.clear", id,
		`DELETE FROM lists_reminders WHERE day IS NULL AND item_id IN (SELECT id FROM lists_items WHERE list_id = ? AND ticked_at IS NOT NULL)`,
		`DELETE FROM lists_items WHERE list_id = ? AND ticked_at IS NOT NULL AND id NOT IN (SELECT item_id FROM lists_reminders)`)
}

// about is an item in the history: "Eggs (Market)".
func about(text, list string) string { return text + " (" + list + ")" }

// AddItem puts something on a list. One that's there already isn't added
// again: ticked, it's put back.
func (s *Store) AddItem(ctx context.Context, by house.By, id int64, text string) (int64, error) {
	return s.LateAdd(ctx, by, id, "", text, 0)
}

// LateAdd is AddItem for one written that long ago, on a phone without
// signal. If it was ticked since, it stays so, or stays off the list once
// it's cleared: they have it. With a key, one that has arrived before does
// nothing, whatever has become of it since: ticked off, corrected or gone.
func (s *Store) LateAdd(ctx context.Context, by house.By, id int64, key, text string, ago time.Duration) (int64, error) {
	return s.add(ctx, by, "item.add", id, key, text, max(ago, 0))
}

// PutItem is AddItem for what the house ran out of: Shopping goes by
// where it went. Nothing's done if it's on another list since it was
// offered.
func (s *Store) PutItem(ctx context.Context, by house.By, id int64, text string) (int64, error) {
	return s.add(ctx, by, "item.put", id, "", text, 0)
}

func (s *Store) add(ctx context.Context, by house.By, kind string, id int64, key, text string, ago time.Duration) (int64, error) {
	return s.House.Do(ctx, by, kind, "", func(a *house.Act) error {
		if key != "" {
			res, err := a.ExecContext(ctx, `INSERT INTO lists_received (key) VALUES (?) ON CONFLICT DO NOTHING`, key)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil || n == 0 {
				return err
			}
			a.Keep = true
		}
		l, err := list(ctx, a, id)
		if err != nil {
			return err
		}
		if l.Archived { // since the page was seen: nobody would find it there
			return house.Invalid("text", "lists.error.archived", l.Name)
		}
		if kind == "item.put" {
			open, err := items(ctx, a, `JOIN lists_lists l ON l.id = i.list_id WHERE i.ticked_at IS NULL AND NOT l.archived`)
			if err != nil || pick(open, itemText, text).ID != 0 {
				return err
			}
		}
		if ago > 0 {
			if err := a.MadeAgo(ctx, ago); err != nil {
				return err
			}
		}
		i, isNew, err := addItem(ctx, a, l.ID, text, ago)
		a.Subject = about(i.Text, l.Name)
		if err == nil && kind == "item.put" && (isNew || i.Ticked) {
			_, err = a.ExecContext(ctx, `UPDATE lists_items SET put = ? WHERE id = ?`, a.ID, i.ID)
		}
		return err
	})
}

// addItem returns the item as it was, and whether it's new.
func addItem(ctx context.Context, a *house.Act, list int64, text string, ago time.Duration) (i Item, isNew bool, err error) {
	if text = words.Line(text); text == "" {
		return i, false, house.Invalid("text", "lists.error.item")
	}
	there, err := itemsOf(ctx, a, list)
	if err != nil {
		return i, false, err
	}
	at := tickedAt(a.At.Add(-ago))
	if i = pick(there, itemText, text); i.ID == 0 {
		i.Text = text
		if ago > 0 {
			var bought bool
			if err := a.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM change_log c JOIN actions a ON a.id = c.action_id
				LEFT JOIN lists_said s ON s.item_id = c.row_id AND s.ticked
				WHERE a.undone_by IS NULL AND table_name = 'lists_items' AND op = 'delete' AND before ->> 'list_id' = ? AND before ->> 'folded' = ?
				AND max(before ->> 'ticked_at', coalesce(s.at, '')) > ?)`,
				list, words.Key(text), at).Scan(&bought); err != nil || bought {
				return i, false, err
			}
		}
		err = a.QueryRowContext(ctx, `INSERT INTO lists_items (list_id, text, position, added_by, folded) VALUES (?1, ?2, `+last+`, nullif(?3, 0), ?4) RETURNING id`,
			list, text, a.By.User, words.Key(text)).Scan(&i.ID)
		return i, true, err
	}
	if !i.Ticked {
		return i, false, tick(ctx, a, i, false, a.At.Add(-ago))
	}
	res, err := a.ExecContext(ctx, `UPDATE lists_items SET ticked_at = NULL, ticked_by = NULL, added_by = nullif(?3, 0), position = `+last+` WHERE id = ?2 AND (?5 OR ticked_at <= ?4
		AND NOT EXISTS (SELECT 1 FROM lists_said WHERE item_id = ?2 AND ticked AND at > ?4))`,
		list, i.ID, a.By.User, at, ago == 0) // now is after all there is, even if the clock went back
	if err != nil {
		return i, false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return i, false, err
	}
	return i, false, again(ctx, a, i.ID)
}

// last is the position after all of the list ?1's.
const last = `(SELECT coalesce(max(position), 0) + 1 FROM lists_items WHERE list_id = ?1)`

// Tick ticks an item off, or with on false puts it back. It says what the
// item should be rather than to change it, so that a tick sent twice, or
// by two people, is one.
func (s *Store) Tick(ctx context.Context, by house.By, id, it int64, on bool) (int64, error) {
	return s.LateTick(ctx, by, id, it, on, 0)
}

// LateTick is Tick for one made that long ago, on a phone without signal.
// If something has been done with the item since, that stands, also by the
// same person on another device: what was ticked is no longer what's there.
// Not so when all that changed is the action that put it there. One moved to
// another list before that is ticked there, whichever the phone still showed
// it on: that one may even be gone.
func (s *Store) LateTick(ctx context.Context, by house.By, _, it int64, on bool, ago time.Duration) (int64, error) {
	kind := "item.tick"
	if !on {
		kind = "item.untick"
	}
	return s.House.Do(ctx, by, kind, "", func(a *house.Act) error {
		i, err := the(items(ctx, a, `WHERE i.id = ?`, it))
		if err != nil {
			return err
		}
		l, err := list(ctx, a, i.List)
		if err != nil {
			return err
		}
		a.Subject = about(i.Text, l.Name)
		at := a.At
		if ago > 0 {
			if err := a.MadeAgo(ctx, ago); err != nil {
				return err
			}
			at = a.Made
		}
		if ago <= 0 { // nothing is since, even if the clock went back
			return s.bought(ctx, a, i, on, at)
		}
		var since bool
		if err := a.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM change_log c JOIN actions a ON a.id = c.action_id
			WHERE c.table_name = 'lists_items' AND c.row_id = ? AND coalesce(a.made_at, a.at) > ?
				AND json_remove(c.before, '$.put') IS NOT json_remove(c.after, '$.put'))
			OR EXISTS (SELECT 1 FROM lists_said WHERE item_id = ? AND ticked <> ? AND at > ?)`,
			it, db.Time(at), it, on, tickedAt(at)).Scan(&since); err != nil || since {
			return err
		}
		return s.bought(ctx, a, i, on, at)
	})
}

// bought is tickStock for an action that's only this tick, which goes by
// what it did to the stock, if anything: the history shows those.
func (s *Store) bought(ctx context.Context, a *house.Act, i Item, on bool, at time.Time) error {
	thing, err := s.tickStock(ctx, a, i, on, at)
	if thing == "" {
		return err
	}
	a.Kind, a.Subject = stockKind(on), thing
	return err
}

// stockKind is the kind of an action that's one tick and changed the stock.
func stockKind(on bool) string {
	if on {
		return "item.bought"
	}
	return "item.unbought"
}

// tickStock is tick, and tells the stock: what's ticked is there again, and
// what's unticked is out again if the tick had changed that. It returns the
// name of the thing in the stock that changed; "": none.
func (s *Store) tickStock(ctx context.Context, a *house.Act, i Item, on bool, at time.Time) (string, error) {
	if err := tick(ctx, a, i, on, at); err != nil || i.Ticked == on || s.Stock.Got == nil {
		return "", err
	}
	var name string // which undo and redo keep
	if err := a.QueryRowContext(ctx, `SELECT concat(id, ' ', tick) FROM lists_items WHERE id = ?`, i.ID).Scan(&name); err != nil {
		return "", err
	}
	if on {
		return s.Stock.Got(ctx, a, i.Text, name)
	}
	return s.Stock.NotGot(ctx, a, name)
}

// tickedAt writes a moment as ticked_at and lists_said have it.
func tickedAt(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// tick makes an item ticked or not, as of a moment. On one that is as they
// say already it only writes down that it's so as late as that: what was
// done before, on a phone that's still to have signal, doesn't change it.
func tick(ctx context.Context, a *house.Act, i Item, on bool, at time.Time) error {
	if i.Ticked == on {
		a.Keep = true
		_, err := a.ExecContext(ctx, `INSERT INTO lists_said (item_id, ticked, at) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET at = max(at, excluded.at)`,
			i.ID, on, tickedAt(at))
		return err
	}
	if err := tickReminder(ctx, a, i, on, at); err != nil {
		return err
	}
	if !on {
		_, err := a.ExecContext(ctx, `UPDATE lists_items SET ticked_at = NULL, ticked_by = NULL WHERE id = ?`, i.ID)
		return err
	}
	_, err := a.ExecContext(ctx, `UPDATE lists_items SET ticked_at = ?, ticked_by = nullif(?, 0), tick = ? WHERE id = ?`, tickedAt(at), a.By.User, a.ID, i.ID)
	return err
}

// onItem does something to an item, under its name and its list's.
func (s *Store) onItem(ctx context.Context, by house.By, kind string, id, it int64, do func(*house.Act, Item, List) error) (int64, error) {
	return s.House.Do(ctx, by, kind, "", func(a *house.Act) error {
		l, err := list(ctx, a, id)
		if err != nil {
			return err
		}
		i, err := item(ctx, a, id, it)
		if err != nil {
			return err
		}
		a.Subject = about(i.Text, l.Name)
		return do(a, i, l)
	})
}

// EditItem changes what an item says and which list it's on.
func (s *Store) EditItem(ctx context.Context, by house.By, id, it int64, text string, to int64) (int64, error) {
	return s.SaveItem(ctx, by, id, it, text, to, Leave)
}

// A Remind is what's to become of an item's reminder.
type Remind func(ctx context.Context, a *house.Act, i Item) (kind string, err error)

// Leave leaves it as it is.
func Leave(context.Context, *house.Act, Item) (string, error) { return "item.edit", nil }

// Forget has nobody reminded.
func Forget(ctx context.Context, a *house.Act, i Item) (string, error) {
	return "item.unremind", forgetReminder(ctx, a, i.ID)
}

// Set is r, in its place.
func (r Reminder) Set(ctx context.Context, a *house.Act, i Item) (string, error) {
	return "item.remind", remind(ctx, a, i, r)
}

// SaveItem is EditItem that also changes the item's reminder.
func (s *Store) SaveItem(ctx context.Context, by house.By, id, it int64, text string, to int64, do Remind) (int64, error) {
	return s.onItem(ctx, by, "item.edit", id, it, func(a *house.Act, i Item, _ List) error {
		if text = words.Line(text); text == "" {
			return house.Invalid("text", "lists.error.item")
		}
		l, err := list(ctx, a, to)
		if err != nil {
			return err
		}
		there, err := items(ctx, a, `WHERE i.list_id = ?1 AND i.id <> ?2`, to, it)
		if err != nil {
			return err
		}
		if other := pick(there, itemText, text); other.ID != 0 {
			return house.Invalid("text", "lists.error.there", other.Text, l.Name)
		}
		kind, err := do(ctx, a, i)
		if err != nil {
			return err
		}
		a.Subject = about(text, l.Name)
		if to != id {
			a.Kind, i.Text = "item.move", text
			return moveItem(ctx, a, i, to)
		}
		if text == i.Text {
			a.Kind = kind
		}
		_, err = a.ExecContext(ctx, `UPDATE lists_items SET text = ?, folded = ? WHERE id = ?`, text, words.Key(text), it)
		return err
	})
}

// moveItem puts an item at the end of another list, saying i.Text.
func moveItem(ctx context.Context, a *house.Act, i Item, to int64) error {
	_, err := a.ExecContext(ctx, `UPDATE lists_items SET list_id = ?1, position = `+last+`, text = ?3, folded = ?4 WHERE id = ?2`, to, i.ID, i.Text, words.Key(i.Text))
	return err
}

// RemoveItem takes an item off its list.
func (s *Store) RemoveItem(ctx context.Context, by house.By, id, it int64) (int64, error) {
	return s.onItem(ctx, by, "item.remove", id, it, func(a *house.Act, i Item, _ List) error { return removeItem(ctx, a, i) })
}

// Unremind takes an item's reminder off it.
func (s *Store) Unremind(ctx context.Context, by house.By, id, it int64) (int64, error) {
	return s.onItem(ctx, by, "item.unremind", id, it, func(a *house.Act, i Item, _ List) error { return forgetReminder(ctx, a, i.ID) })
}

func removeItem(ctx context.Context, a *house.Act, i Item) error {
	if err := forgetReminder(ctx, a, i.ID); err != nil {
		return err
	}
	_, err := a.ExecContext(ctx, `DELETE FROM lists_items WHERE id = ?`, i.ID)
	return err
}
