package cooking

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// importFile is what Import reads. Its words are those of the assistant's
// tools; docs/self-hosting.md describes it.
type importFile struct {
	Kitchen json.RawMessage   // update_kitchen's
	Recipes []json.RawMessage // each an importRecipe, read one by one to say which is wrong
}

type importRecipe struct {
	Number int64 // 0: the next free one
	detailArgs
	Versions []struct {
		On, By, Reason string
		contentArgs
	}
	Cooks []struct {
		On             string
		Version        int
		By             []string
		Changes, Notes string
		Ratings        []struct {
			Person string
			Stars  float64
		}
	}
	Notes []struct{ On, By, Text string }
}

// Imported says what Import did, or would do.
type Imported struct {
	Action  int64 // undoes all of it; 0: there was nothing to change
	Recipes []ImportedRecipe
	Kitchen []Changed
}

type ImportedRecipe struct {
	Named
	Status                 Status
	Versions, Cooks, Notes int
	AsWritten              []string // the amounts that don't scale: it couldn't read them
}

// An ImportError says what in the file is wrong, and why.
type ImportError struct {
	In  string // `recipe 3 (Lentil stew), version 2`
	Err error
}

func (e *ImportError) Error() string { return e.In + ": " + e.Err.Error() }
func (e *ImportError) Unwrap() error { return e.Err }

var errCheck = errors.New("only checking")

// Import adds the recipes in file and what it says of the kitchen, as one
// action of nobody's: all of it, or nothing and an ImportError. Each
// version, cook and note is by whom the file says, and dated as it says.
// With check it only says what it would do.
func (s *Store) Import(ctx context.Context, file io.Reader, check bool) (Imported, error) {
	var in importFile
	raw, err := io.ReadAll(file)
	if err == nil {
		err = decode(raw, &in)
	}
	if err == nil && len(in.Recipes) == 0 && in.Kitchen == nil {
		err = errors.New(`it has neither "recipes" nor a "kitchen"`)
	}
	if err != nil {
		return Imported{}, &ImportError{"the file", err}
	}
	users, err := s.House.Users(ctx)
	if err != nil {
		return Imported{}, err
	}
	var out Imported
	out.Action, err = s.House.Do(ctx, house.By{}, "cooking.import", "", func(a *house.Act) error {
		im := &importer{Act: a, users: users, now: a.At.In(s.House.Today().Location())}
		if err := im.QueryRowContext(ctx, `SELECT coalesce(max(seq), 0) FROM sqlite_sequence WHERE name = 'cooking_recipes'
			AND EXISTS (SELECT 1 FROM actions a WHERE a.id <> ? AND NOT EXISTS (SELECT 1 FROM change_log WHERE action_id = a.id))`, a.ID).Scan(&im.lost); err != nil {
			return err
		}
		out.Recipes = make([]ImportedRecipe, len(in.Recipes))
		for _, i := range numberedFirst(in.Recipes) {
			im.in = fmt.Sprintf("recipe %d", i+1)
			if out.Recipes[i], err = im.recipe(ctx, in.Recipes[i]); err != nil {
				return &ImportError{im.in, err}
			}
		}
		if out.Kitchen, err = im.kitchen(ctx, in.Kitchen); err != nil {
			return &ImportError{im.in, err}
		}
		a.Subject = out.subject()
		if check {
			return errCheck
		}
		return nil
	})
	if errors.Is(err, errCheck) {
		err = nil
	}
	if err != nil {
		return Imported{}, err
	}
	return out, nil
}

// numberedFirst is the order to add recipes in: those without a number
// would take one that a later one has.
func numberedFirst(recipes []json.RawMessage) []int {
	var with, without []int
	for i, raw := range recipes {
		var in struct{ Number int64 }
		_ = json.Unmarshal(raw, &in) // recipe says what's wrong with it
		if in.Number != 0 {
			with = append(with, i)
		} else {
			without = append(without, i)
		}
	}
	return append(with, without...)
}

// Changes says whether anything wasn't already so.
func (i Imported) Changes() bool { return i.subject() != "" }

// subject names the first thing and counts the rest.
func (i Imported) subject() string {
	var names []string
	for _, r := range i.Recipes {
		names = append(names, r.Title)
	}
	for _, c := range i.Kitchen {
		if c.Kind != "" {
			names = append(names, c.Name)
		}
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return fmt.Sprintf("%s +%d", names[0], len(names)-1)
}

// Text is a line for each recipe, and what became of the kitchen.
func (i Imported) Text() string {
	var b strings.Builder
	for _, r := range i.Recipes {
		fmt.Fprintf(&b, "R%d %s (%s): %s\n", r.ID, r.Title, statusText(r.Status),
			strings.Join([]string{count(r.Versions, "version"), count(r.Cooks, "cook"), count(r.Notes, "note")}, ", "))
		if len(r.AsWritten) > 0 {
			fmt.Fprintf(&b, "  kept as written, so they don't scale: %s\n", strings.Join(r.AsWritten, ", "))
		}
	}
	for _, c := range i.Kitchen {
		b.WriteString(c.text() + "\n")
	}
	return b.String()
}

func count(n int, of string) string {
	if n != 1 {
		of += "s"
	}
	return fmt.Sprintf("%d %s", n, of)
}

// importer adds what a file has, within one action.
type importer struct {
	*house.Act
	users []house.User
	now   time.Time
	in    string // where in the file it is
	lost  int64  // the highest number given before, once the log has forgotten any action
}

// highest is the highest number a recipe can be given: the next one
// without gets one higher, and has to be able to.
const highest = 1_000_000

// free checks that a number was never another recipe's, which has since
// been deleted: its links and its history would be this one's. The same
// recipe can have it back, as when an import is undone, put right and done
// again.
func (im *importer) free(ctx context.Context, number int64, title string) error {
	var had string
	err := im.QueryRowContext(ctx, `SELECT COALESCE(after, before) ->> 'title' FROM change_log
		WHERE table_name = 'cooking_recipes' AND row_id = ? ORDER BY id DESC LIMIT 1`, number).Scan(&had)
	if errors.Is(err, sql.ErrNoRows) && number <= im.lost {
		return fmt.Errorf("number %d may have been a deleted recipe's, too long ago to tell: leave it out", number)
	}
	if errors.Is(err, sql.ErrNoRows) || err == nil && words.Key(had) == words.Key(title) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("number %d was %s, and isn't given to another: leave it out, or give it that title and change it in the app", number, had)
}

func (im *importer) recipe(ctx context.Context, raw json.RawMessage) (out ImportedRecipe, err error) {
	var in importRecipe
	if err := decode(raw, &in); err != nil {
		return out, err
	}
	var d Details
	in.onto(&d)
	if d.Title = line(d.Title); d.Title != "" {
		im.in += " (" + d.Title + ")"
	}
	at := im.in
	if in.Number < 0 || in.Number > highest {
		return out, fmt.Errorf(`"number" has to be from 1 to %d`, highest)
	}
	if len(in.Versions) == 0 {
		return out, errors.New(`it needs at least one of "versions"`)
	}

	type cook struct {
		CookLog
		act *house.Act
	}
	var cooks []cook
	for i, c := range in.Cooks {
		im.in = fmt.Sprintf("%s, cook %d", at, i+1)
		if c.Version == 0 && len(in.Versions) == 1 {
			c.Version = 1
		}
		if c.Version < 1 || c.Version > len(in.Versions) {
			return out, fmt.Errorf(`say in "version" which one they made, from 1 to %d`, len(in.Versions))
		}
		l := CookLog{Version: c.Version, On: fuzzy.Date(strings.TrimSpace(c.On)), Changes: c.Changes, Notes: c.Notes}
		for _, name := range c.By {
			u, err := called(im.users, name)
			if err != nil {
				return out, err
			}
			l.By = append(l.By, u.ID)
		}
		for _, r := range c.Ratings {
			var u house.User
			if line(r.Person) != "" {
				if u, err = called(im.users, r.Person); err != nil {
					return out, err
				}
			}
			score, err := FromStars(r.Stars)
			if err != nil {
				return out, err
			}
			l.Ratings = append(l.Ratings, Rating{User: u.ID, Score: score})
		}
		if l, err = l.clean(); err != nil {
			return out, err
		}
		if fuzzy.DayOf(im.now).Before(l.On) {
			return out, fmt.Errorf("%s hasn't come yet", l.On)
		}
		on := string(l.On)
		if l.On.Precision() != fuzzy.Day {
			on = ""
		}
		act, err := im.as(on, "")
		if err != nil {
			return out, err
		}
		cooks = append(cooks, cook{l, act})
	}
	im.in = at
	slices.SortStableFunc(cooks, func(a, b cook) int { return cmp.Compare(a.On, b.On) }) // undated ones first
	// The last cook says where a recipe is, if the file doesn't.
	if d.Status == "" {
		d.Status = Queued
		if len(cooks) > 0 {
			d.Status = earned(cooks[len(cooks)-1].Ratings)
		}
	}
	if d, err = d.clean(); err != nil {
		return out, err
	}

	alike, err := like(ctx, im, d)
	if err != nil {
		return out, err
	}
	if len(alike) > 0 {
		return out, fmt.Errorf("there's already %s", namedText(alike))
	}
	if in.Number != 0 {
		if has, err := title(ctx, im, in.Number); err == nil {
			return out, fmt.Errorf("there's already %s", namedText([]Named{{in.Number, has}}))
		} else if !errors.Is(err, house.ErrNotFound) {
			return out, err
		}
		if err := im.free(ctx, in.Number, d.Title); err != nil {
			return out, err
		}
	}
	res, err := im.ExecContext(ctx, `INSERT INTO cooking_recipes (id, title, status) VALUES (?, ?, ?)`, null(in.Number), d.Title, d.Status)
	if err != nil {
		return out, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return out, err
	}
	if err := saveDetails(ctx, im.Act, id, d); err != nil {
		return out, err
	}
	out = ImportedRecipe{Named: Named{id, d.Title}, Status: d.Status, Versions: len(in.Versions), Cooks: len(cooks), Notes: len(in.Notes)}

	// Each version starts from the one before, as an edit does.
	var c Content
	var last time.Time
	for i, v := range in.Versions {
		im.in = fmt.Sprintf("%s, version %d", at, i+1)
		was := c
		if err := v.onto(&c); err != nil {
			return out, err
		}
		if c, err = c.clean(); err != nil {
			return out, err
		}
		if i > 0 && reflect.DeepEqual(c, was) {
			return out, errors.New("it says the same as the one before")
		}
		act, err := im.as(v.On, v.By)
		if err != nil {
			return out, err
		}
		if day := func(t time.Time) fuzzy.Date { return fuzzy.DayOf(t.In(im.now.Location())) }; day(act.At).Before(day(last)) {
			return out, errors.New(`it's from before the last one: give each its day in "on", oldest first`)
		}
		if act.At.Before(last) { // now, and then noon today
			act.At = last
		}
		last = act.At
		if err := saveVersion(ctx, act, id, Version{Number: i + 1, Content: c, Reason: line(v.Reason)}); err != nil {
			return out, err
		}
	}
	out.AsWritten = unread(c.Ingredients)
	im.in = at
	for _, c := range cooks {
		if _, err := insertCook(ctx, c.act, id, c.CookLog); err != nil {
			return out, err
		}
	}
	// They're shown in the order they're added, which is the oldest first.
	type note struct {
		in, text string
		act      *house.Act
	}
	var notes []note
	for i, n := range in.Notes {
		im.in = fmt.Sprintf("%s, note %d", at, i+1)
		act, err := im.as(n.On, n.By)
		if err != nil {
			return out, err
		}
		notes = append(notes, note{im.in, n.Text, act})
	}
	slices.SortStableFunc(notes, func(a, b note) int { return a.act.At.Compare(b.act.At) })
	for _, n := range notes {
		im.in = n.in
		if err := insertNote(ctx, n.act, id, n.text); err != nil {
			return out, err
		}
	}
	return out, nil
}

// as is the action as if by did it on a day: at noon, since that's all the
// file says. "" is nobody, and now.
func (im *importer) as(on, by string) (*house.Act, error) {
	a := *im.Act
	if line(by) != "" {
		u, err := called(im.users, by)
		if err != nil {
			return nil, err
		}
		a.By.User = u.ID
	}
	if on = strings.TrimSpace(on); on != "" {
		date, err := fuzzy.Parse(on)
		if err != nil || date.Precision() != fuzzy.Day {
			return nil, fmt.Errorf("%q isn't a day, as 2026-03-09", on)
		}
		noon, err := time.ParseInLocation(time.DateOnly+" 15", on+" 12", im.now.Location())
		if err != nil {
			return nil, err
		}
		if on > im.now.Format(time.DateOnly) {
			return nil, fmt.Errorf("%s hasn't come yet", on)
		}
		if noon.Format(time.DateOnly) != on {
			return nil, fmt.Errorf("there was no %s here", on)
		}
		if noon.Before(a.At) {
			a.At = noon.UTC()
		}
	}
	return &a, nil
}

func (im *importer) kitchen(ctx context.Context, raw json.RawMessage) (did []Changed, err error) {
	if raw == nil {
		return nil, nil
	}
	im.in = "the kitchen"
	var in kitchenArgs
	if err := decode(raw, &in); err != nil {
		return nil, err
	}
	// One at a time, to say which is wrong.
	one := func(kind string, i int, name string, in kitchenArgs) {
		if err != nil {
			return
		}
		im.in = fmt.Sprintf("the kitchen, %s %d", kind, i+1)
		if name = line(name); name != "" {
			im.in += " (" + name + ")"
		}
		var changes []KitchenChange
		if changes, err = in.changes(func(name string) (house.User, error) { return called(im.users, name) }); err != nil {
			return
		}
		for _, c := range changes {
			var d Changed
			d, err = c.apply(ctx, im.Act)
			if u := (*UnknownError)(nil); errors.As(err, &u) {
				err = errors.New(u.explain())
			}
			if err != nil {
				return
			}
			did = append(did, d)
		}
	}
	for i, c := range in.Stock {
		one("stock", i, c.Name, kitchenArgs{Stock: in.Stock[i : i+1]})
	}
	for i, c := range in.Tastes {
		one("tastes", i, c.Subject, kitchenArgs{Tastes: in.Tastes[i : i+1]})
	}
	for i, c := range in.Guests {
		one("guests", i, c.Name, kitchenArgs{Guests: in.Guests[i : i+1]})
	}
	for i, c := range in.Equipment {
		one("equipment", i, c.Name, kitchenArgs{Equipment: in.Equipment[i : i+1]})
	}
	for i, c := range in.HouseNotes {
		one("house_notes", i, c.Topic, kitchenArgs{HouseNotes: in.HouseNotes[i : i+1]})
	}
	return did, err
}

// decode reads one JSON value, and nothing v doesn't have.
func decode(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	var bad *json.SyntaxError
	switch {
	case errors.As(err, &bad):
		before := raw[:min(max(int(bad.Offset)-1, 0), len(raw))] // the offset counts what's wrong too
		return fmt.Errorf("line %d isn't JSON: %w", 1+bytes.Count(before, []byte("\n")), err)
	case err != nil:
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("there's something after the end of the JSON")
	}
	return nil
}
