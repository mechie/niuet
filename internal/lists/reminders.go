package lists

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/words"
)

// A Reminder is when an item is to be done, and who's told then.
type Reminder struct {
	// Day is the next, YYYY-MM-DD, also of an item that's ticked, which is
	// to do again then; "": it was once, and the item is done.
	Day  string
	Time string // HH:MM; "": morning
	Zone string // whose time that is; "": the server's
	// Every is after how many of Unit it's to do again; 0: it's once.
	Every int
	Unit  string // one of units; "" with no Every
	// Fixed: it stays on its days, whenever the item is ticked. Else what
	// comes next is counted from the day it's ticked.
	Fixed bool
	User  int64  // who's told; 0: everyone
	Who   string // their name

	since string // the day a fixed one's days are counted from
}

const (
	morning   = "09:00"
	mostEvery = 99
	// ahead is how far off a reminder can be, in years: more is a slip.
	ahead = 50
	// staleAfter is when it's too late to tell of one, as when the server
	// has been off.
	staleAfter = 24 * time.Hour
)

var units = []string{"day", "week", "month", "year"}

// zone is where r's time is told. One the server doesn't know is its own.
func (r *Reminder) zone() *time.Location {
	if loc, err := time.LoadLocation(r.Zone); err == nil && r.Zone != "" {
		return loc
	}
	return time.Local
}

// at is the moment it's for on a day; zero for "".
func (r *Reminder) at(day string) time.Time {
	t, err := time.ParseInLocation(time.DateOnly+" 15:04", day+" "+r.Time, r.zone())
	if err != nil {
		return time.Time{}
	}
	return t
}

// after is the day n of its units past another. Of a month too short for
// it, it's the last.
func (r *Reminder) after(day string, n int) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	months := 0
	switch r.Unit {
	case "week":
		n *= 7
	case "month":
		months = n
	case "year":
		months = 12 * n
	}
	if months == 0 {
		return t.AddDate(0, 0, n).Format(time.DateOnly)
	}
	first := time.Date(t.Year(), t.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(t.Day(), last)-1).Format(time.DateOnly)
}

// next is the first of a fixed one's days after another.
func (r *Reminder) next(day string) string {
	from, _ := time.Parse(time.DateOnly, r.since)
	to, _ := time.Parse(time.DateOnly, day)
	longest := map[string]int{"day": 1, "week": 7, "month": 31, "year": 366}[r.Unit]
	// Most of the way there at once: it may have started years ago.
	n := max(int(to.Sub(from).Hours()/24)/(longest*r.Every), 1)
	for ; ; n++ {
		if d := r.after(r.since, n*r.Every); d == "" || d > day {
			return d
		}
	}
}

// ticked is the day it's to do again when it's ticked at a moment.
func (r *Reminder) ticked(at time.Time) string {
	switch {
	case r.Every == 0:
		return ""
	case r.Fixed:
		day := r.next(r.Day)
		for !r.at(day).After(at) {
			day = r.next(day)
		}
		return day
	}
	return r.after(at.In(r.zone()).Format(time.DateOnly), r.Every)
}

// due is the last moment it was for, up to now; zero: there's been none. A
// fixed one that nobody has ticked is due again on each of its days.
func (r *Reminder) due(now time.Time) time.Time {
	at := r.at(r.Day)
	if at.IsZero() || at.After(now) {
		return time.Time{}
	}
	for day := r.Day; r.Every > 0 && r.Fixed; {
		day = r.next(day)
		next := r.at(day)
		if next.After(now) {
			break
		}
		at = next
	}
	return at
}

// clean fills in what isn't said, and refuses what makes no sense. was is
// the one it takes the place of, nil for none: an old day may stay.
func (r *Reminder) clean(ctx context.Context, a *house.Act, was *Reminder) error {
	if r.Time == "" {
		r.Time = morning
	}
	if r.Every == 0 {
		r.Unit, r.Fixed = "day", false
	}
	if r.Unit == "" || !slices.Contains(units, r.Unit) {
		return house.Invalid("unit", "error.choice")
	}
	if r.Every < 0 || r.Every > mostEvery {
		return house.Invalid("every", "lists.error.every", mostEvery)
	}
	day, err := time.Parse(time.DateOnly, r.Day)
	if err != nil || day.Year() > a.At.Year()+ahead {
		return house.Invalid("day", "lists.error.day")
	}
	if _, err := time.Parse("15:04", r.Time); err != nil || len(r.Time) != len(morning) {
		return house.Invalid("time", "lists.error.time")
	}
	if r.Zone != "" {
		if _, err := time.LoadLocation(r.Zone); err != nil {
			r.Zone = ""
		}
	}
	r.since = r.Day
	if was != nil && was.Day == r.Day {
		if was.Fixed && was.Every == r.Every && was.Unit == r.Unit {
			r.since = was.since
		}
		if was.Time == r.Time {
			return nil
		}
	}
	if !r.at(r.Day).After(a.At) {
		return house.Invalid("day", "lists.error.past", a.At.In(r.zone()).Format("2006-01-02 15:04"))
	}
	return nil
}

// remind puts a reminder on an item, in place of the one it has.
func remind(ctx context.Context, a *house.Act, i Item, r Reminder) error {
	if err := r.clean(ctx, a, i.Reminder); err != nil {
		return err
	}
	if err := person(ctx, a, r.User); err != nil {
		return err
	}
	_, err := a.ExecContext(ctx, `INSERT INTO lists_reminders (item_id, day, time, zone, every, unit, fixed, since, user_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, nullif(?, 0))
		ON CONFLICT DO UPDATE SET day = excluded.day, ticked_day = CASE WHEN day = excluded.day THEN ticked_day END, time = excluded.time, zone = excluded.zone,
			every = excluded.every, unit = excluded.unit, fixed = excluded.fixed, since = excluded.since, user_id = excluded.user_id`,
		i.ID, r.Day, r.Time, r.Zone, r.Every, r.Unit, r.Fixed, r.since, r.User)
	return err
}

// person refuses whoever isn't there to be told; 0 is everyone.
func person(ctx context.Context, q db.Querier, user int64) error {
	var there bool
	if err := q.QueryRowContext(ctx, `SELECT ?1 = 0 OR EXISTS (SELECT 1 FROM users WHERE id = ?1)`, user).Scan(&there); err != nil {
		return err
	}
	if !there {
		return house.Invalid("who", "error.choice")
	}
	return nil
}

// tellOnly has another told of the reminder an item has.
func tellOnly(user int64) Remind {
	return func(ctx context.Context, a *house.Act, i Item) (string, error) {
		if err := person(ctx, a, user); err != nil {
			return "", err
		}
		_, err := a.ExecContext(ctx, `UPDATE lists_reminders SET user_id = nullif(?, 0) WHERE item_id = ?`, user, i.ID)
		return "item.remind", err
	}
}

func forgetReminder(ctx context.Context, a *house.Act, item int64) error {
	_, err := a.ExecContext(ctx, `DELETE FROM lists_reminders WHERE item_id = ?`, item)
	return err
}

// tickReminder has the reminder of an item that's just been ticked, or
// unticked, say when it's to do next.
func tickReminder(ctx context.Context, a *house.Act, i Item, on bool, at time.Time) error {
	if i.Reminder == nil {
		return nil
	}
	if on {
		_, err := a.ExecContext(ctx, `UPDATE lists_reminders SET ticked_day = day, day = nullif(?, '') WHERE item_id = ?`, i.Reminder.ticked(at), i.ID)
		return err
	}
	_, err := a.ExecContext(ctx, `UPDATE lists_reminders SET day = ticked_day, ticked_day = NULL WHERE item_id = ? AND ticked_day IS NOT NULL`, i.ID)
	return err
}

// again has the reminder of a ticked item that's to do again go on from
// its next day. One that was once was for the last time.
func again(ctx context.Context, a *house.Act, item int64) error {
	if _, err := a.ExecContext(ctx, `DELETE FROM lists_reminders WHERE item_id = ? AND day IS NULL`, item); err != nil {
		return err
	}
	_, err := a.ExecContext(ctx, `UPDATE lists_reminders SET ticked_day = NULL WHERE item_id = ?`, item)
	return err
}

const withDate = `JOIN lists_lists l ON l.id = i.list_id WHERE NOT l.archived AND r.day IS NOT NULL`

// Due puts back what's to do again, and tells people what it's time for.
func Due(ctx context.Context, h *house.House, tell web.Tell) error {
	all, err := items(ctx, h.DB, withDate)
	if err != nil {
		return err
	}
	var errs []error // one that fails doesn't keep the rest from it
	for _, i := range all {
		at := i.Reminder.due(h.Today())
		if at.IsZero() {
			continue
		}
		known, err := told(ctx, h.DB, i, at)
		if err == nil && (!known || i.Ticked) {
			_, err = h.Do(ctx, house.By{}, "item.again", "", func(a *house.Act) error { return due(ctx, a, i.ID, h.Today(), tell) })
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// told reports whether people have been told of a moment of an item's
// reminder.
func told(ctx context.Context, q db.Querier, i Item, at time.Time) (known bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM lists_told t JOIN lists_reminders r ON r.id = t.reminder_id WHERE r.item_id = ? AND t.at >= ?)`, i.ID, db.Time(at)).Scan(&known)
	return known, err
}

// due is Due for one item, as it is by now.
func due(ctx context.Context, a *house.Act, item int64, now time.Time, tell web.Tell) error {
	found, err := items(ctx, a, withDate+` AND i.id = ?`, item)
	if err != nil || len(found) == 0 {
		return err
	}
	i := found[0]
	at := i.Reminder.due(now)
	if at.IsZero() {
		return nil
	}
	l, err := list(ctx, a, i.List)
	if err != nil {
		return err
	}
	if i.Ticked {
		a.Subject = about(i.Text, l.Name)
		if _, err := a.ExecContext(ctx, `UPDATE lists_items SET ticked_at = NULL, ticked_by = NULL WHERE id = ?`, i.ID); err != nil {
			return err
		}
		if err := again(ctx, a, i.ID); err != nil {
			return err
		}
	}
	if known, err := told(ctx, a, i, at); err != nil || known {
		return err
	}
	a.Keep = true
	if _, err := a.ExecContext(ctx, `INSERT INTO lists_told (reminder_id, at) SELECT id, ? FROM lists_reminders WHERE item_id = ? ON CONFLICT DO UPDATE SET at = excluded.at`,
		db.Time(at), i.ID); err != nil {
		return err
	}
	if now.Sub(at) >= staleAfter {
		return nil
	}
	return tell(ctx, a.Tx, i.Reminder.User, func(p *i18n.Printer) web.Notice {
		from := l.Name
		if i.Reminder.Every > 0 {
			from = p.T("lists.told_every", l.Name, i.Reminder.often(p))
		} else if i.By != "" {
			from = p.T("lists.told_by", l.Name, i.By)
		}
		return web.Notice{Tag: "item-" + strconv.FormatInt(i.ID, 10), Title: i.Text, Body: from, Path: itemPath(i)}
	})
}

// itemPath is where an item is on its list.
func itemPath(i Item) string { return listURL(i.List) + "#i" + strconv.FormatInt(i.ID, 10) }

// often is how often it comes: "every 3 days".
func (r *Reminder) often(p *i18n.Printer) string { return p.N("lists.every_"+r.Unit, r.Every) }

// says is when an item is to do, as its list has it: "Tomorrow, every 3
// months". now is where it's read.
func (i Item) says(p *i18n.Printer, now time.Time) (text string, late, today bool) {
	r := i.Reminder
	if r == nil || r.Day == "" {
		return "", false, false
	}
	at := r.at(r.Day).In(now.Location())
	day := func(yesterday, today, tomorrow, other string) string {
		switch d := fuzzy.DayOf(at); d {
		case fuzzy.DayOf(now.AddDate(0, 0, -1)):
			return p.T(yesterday)
		case fuzzy.DayOf(now):
			return p.T(today, at.Format("15:04"))
		case fuzzy.DayOf(now.AddDate(0, 0, 1)):
			return p.T(tomorrow)
		default:
			short := p.Date(d)
			if diff := at.Sub(now).Abs(); diff < 300*24*time.Hour {
				short = p.T("lists.day", p.T("month.of."+strconv.Itoa(d.Month())), d.Day())
			}
			return p.T(other, short)
		}
	}
	if i.Ticked {
		return day("lists.again_soon", "lists.again_today", "lists.again_tomorrow", "lists.again"), false, false
	}
	if late = !at.After(now); late {
		text = day("lists.since_yesterday", "lists.since_today", "", "lists.since")
	} else {
		text = day("", "lists.today", "lists.tomorrow", "lists.on_day")
		today = fuzzy.DayOf(at) == fuzzy.DayOf(now)
	}
	if r.Every > 0 {
		text = p.T("lists.when_every", text, r.often(p))
	}
	return text, late, today
}

// plain is a reminder for an assistant to read, or in the export.
func (r *Reminder) plain(ticked bool) string {
	var out []string
	if r.Day != "" {
		out = append(out, map[bool]string{false: "", true: "to do again "}[ticked]+r.Day+" "+r.Time)
		if r.Zone != "" {
			out[0] += " " + r.Zone
		}
	}
	if r.Every > 0 {
		every := "every " + r.Unit
		if r.Every > 1 {
			every = "every " + strconv.Itoa(r.Every) + " " + r.Unit + "s"
		}
		if !r.Fixed {
			every += " after it's ticked"
		}
		out = append(out, every)
	}
	if r.Who != "" {
		out = append(out, "for "+r.Who)
	}
	return strings.Join(out, ", ")
}

// plain is an item for an assistant to read.
func (i Item) plain() string {
	if i.Reminder == nil || i.Reminder.Day == "" {
		return i.Text
	}
	return i.Text + " (" + i.Reminder.plain(i.Ticked) + ")"
}

// called finds who's told by their name; "" and "everyone" are 0.
func called(ctx context.Context, q db.Querier, by house.By, name string) (int64, error) {
	switch words.Key(name) {
	case "", "everyone", "both":
		return 0, nil
	case "me":
		return by.User, nil
	}
	type user struct {
		id   int64
		name string
	}
	all, err := db.Collect(ctx, q, func(r *sql.Rows, u *user) error { return r.Scan(&u.id, &u.name) }, `SELECT id, display_name FROM users ORDER BY id`)
	if err != nil {
		return 0, err
	}
	if u := pick(all, func(u user) string { return u.name }, name); u.id != 0 {
		return u.id, nil
	}
	var names []string
	for _, u := range all {
		names = append(names, u.name)
	}
	return 0, house.Invalid("who", "lists.error.who", name, strings.Join(names, ", "))
}
