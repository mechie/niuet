package cooking

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n/i18ntest"
)

var t0 = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

var alex, sam = house.By{User: 1}, house.By{User: 2}

// newStore is a house with Alex (1) and Sam (2), where each action takes
// a minute.
func newStore(t *testing.T) *Store {
	t.Helper()
	now := t0
	h := &house.House{DB: dbtest.Migrated(t), Now: func() time.Time { now = now.Add(time.Minute); return now }}
	for _, name := range []string{"Alex", "Sam"} {
		if _, err := h.EnsureUser(t.Context(), strings.ToLower(name)+"@example.com", name); err != nil {
			t.Fatal(err)
		}
	}
	return &Store{House: h}
}

func ingredients(lines ...string) []Ingredient {
	var out []Ingredient
	for _, l := range lines {
		a, name := amount.Cut(l)
		out = append(out, Ingredient{Name: name, Amount: a})
	}
	return out
}

// add saves a recipe that needn't say more than its title and
// ingredients.
func add(t *testing.T, s *Store, d Details, c Content) int64 {
	t.Helper()
	if d.Status == "" {
		d.Status = Queued
	}
	out, err := s.Add(t.Context(), alex, d, c, false)
	if err != nil || out.Action == 0 || out.Version != 1 {
		t.Fatalf("add %s: %+v, %v", d.Title, out, err)
	}
	return out.Recipe
}

func recipe(t *testing.T, s *Store, id int64, version int) Recipe {
	t.Helper()
	r, err := s.Recipe(t.Context(), id, version)
	if err != nil {
		t.Fatalf("recipe %d: %v", id, err)
	}
	return r
}

func undo(t *testing.T, s *Store, action int64) int64 {
	t.Helper()
	id, err := s.House.Undo(t.Context(), alex, action)
	if err != nil {
		t.Fatalf("undo %d: %v", action, err)
	}
	return id
}

// kind is what the last action was.
func kind(t *testing.T, s *Store) string {
	t.Helper()
	as, err := s.House.History(t.Context(), 0, 1)
	if err != nil || len(as) == 0 {
		t.Fatal(err)
	}
	return as[0].Kind + " " + as[0].Subject
}

func refused(t *testing.T, err error, field, msg string) {
	t.Helper()
	var v *house.ValidationError
	if !errors.As(err, &v) || v.Field != field || v.Msg != msg {
		t.Errorf("got %v, want %s: %s", err, field, msg)
	}
}

var stew = Details{
	Title: "Lentil stew", Status: Queued, Source: "https://www.example.com/lentils/?utm_source=x&id=3",
	Dish: Dish{Vessel: "bowl", Food: "soup", Colour: "brown", Toppings: []string{"carrot", "herbs"}},
	Tags: []Tag{{"meal", "Dinner"}, {"cuisine", "Catalan"}},
}

var stewText = Content{
	Yield: Yield{Low: 4, High: 6}, Active: 20, Total: 75,
	Ingredients: []Ingredient{
		{Name: "Lentils", Amount: amount.Parse("300 g")},
		{Name: "Water", Amount: amount.Parse("1 1/3 cups"), Fixed: true, WhyFixed: "the pot needs it"},
		{Section: "Sofrito", Name: "Onion", Amount: amount.Parse("1-2"), Note: "chopped"},
		{Section: "Sofrito", Name: "Salt", Amount: amount.Parse("to taste"), Optional: true},
	},
	Steps: []string{"Fry the onion.", "Add the rest.\nSimmer."},
	Tips:  "Better the next day.",
}

func TestMessages(t *testing.T) { i18ntest.Check(t, Messages) }

func TestAdd(t *testing.T) {
	s := newStore(t)
	id := add(t, s, stew, stewText)
	want := Recipe{ID: 1, Details: stew, Current: 1, Version: Version{Number: 1, Content: stewText, Author: "Alex", At: t0.Add(time.Minute)}}
	if got := recipe(t, s, id, 0); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if k := kind(t, s); k != "recipe.add Lentil stew" {
		t.Error(k)
	}

	// A reason not to scale an ingredient is enough, but not needed.
	id = add(t, s, Details{Title: "Beans"}, Content{Ingredients: []Ingredient{{Name: "Water", WhyFixed: "It has to cover them"}, {Name: "Bay leaf", Fixed: true}}})
	if g := recipe(t, s, id, 0).Version.Ingredients; !g[0].Fixed || !g[1].Fixed || g[1].WhyFixed != "" {
		t.Errorf("%+v", g)
	}

	// The least there can be.
	id = add(t, s, Details{Title: " Toast\n "}, Content{Steps: []string{" ", "Toast it.\r\n\r\n"}})
	got := recipe(t, s, id, 0)
	if got.Title != "Toast" || !slices.Equal(got.Version.Steps, []string{"Toast it."}) || !got.Dish.plain() || got.Tags != nil || len(got.Version.Ingredients) != 0 {
		t.Errorf("%+v", got)
	}
	if _, err := s.Recipe(t.Context(), 9, 0); err != house.ErrNotFound {
		t.Errorf("a missing recipe: %v", err)
	}
	if _, err := s.Recipe(t.Context(), id, 2); err != house.ErrNotFound {
		t.Errorf("a missing version: %v", err)
	}
}

func TestAddRefuses(t *testing.T) {
	s := newStore(t)
	for _, tc := range []struct {
		change     func(*Details, *Content)
		field, msg string
	}{
		{func(d *Details, _ *Content) { d.Title = " " }, "title", "cooking.error.title"},
		{func(d *Details, _ *Content) { d.Status = "burnt" }, "status", "error.choice"},
		{func(d *Details, _ *Content) { d.Tags = []Tag{{"mood", "Cosy"}} }, "tags", "error.choice"},
		{func(d *Details, _ *Content) { d.Dish.Vessel = "" }, "dish", "cooking.error.dish"},
		{func(d *Details, _ *Content) { d.Dish.Food = "stew" }, "dish", "cooking.error.dish"},
		{func(d *Details, _ *Content) { d.Dish.Colour = "blue" }, "dish", "cooking.error.dish"},
		{func(d *Details, _ *Content) { d.Dish.Toppings = []string{"gold"} }, "dish", "cooking.error.dish"},
		{func(d *Details, _ *Content) { d.Dish.Toppings = []string{"egg", "egg"} }, "dish", "cooking.error.dish"},
		{func(d *Details, _ *Content) { d.Dish.Toppings = Toppings[:4] }, "dish", "cooking.error.dish"},
		{func(d *Details, _ *Content) { d.Dish = Dish{Toppings: []string{"egg"}} }, "dish", "cooking.error.dish"},
		{func(d *Details, _ *Content) { d.Dish = Dish{Vessel: "bowl"} }, "dish", "cooking.error.dish"},
		{func(d *Details, _ *Content) { d.Dish = Dish{Colour: "red"} }, "dish", "cooking.error.dish"},
		{func(_ *Details, c *Content) { c.Yield = Yield{Low: -1} }, "yield", "cooking.error.yield"},
		{func(_ *Details, c *Content) { c.Yield = Yield{Low: 4, High: 4} }, "yield", "cooking.error.yield"},
		{func(_ *Details, c *Content) { c.Yield = Yield{Unit: "muffins"} }, "yield", "cooking.error.yield"},
		{func(_ *Details, c *Content) { c.Yield = Yield{High: 2} }, "yield", "cooking.error.yield"},
		{func(_ *Details, c *Content) { c.Active = -1 }, "time", "cooking.error.time"},
		{func(_ *Details, c *Content) { c.Total = -1 }, "time", "cooking.error.time"},
		{func(_ *Details, c *Content) { c.Active = c.Total + 1 }, "time", "cooking.error.time"},
		{func(_ *Details, c *Content) { c.Steps = slices.Repeat([]string{"Stir."}, mostLines+1) }, "steps", "cooking.error.long"},
		{func(_ *Details, c *Content) { c.Ingredients = slices.Repeat([]Ingredient{{Name: "Salt"}}, mostLines+1) }, "ingredients", "cooking.error.long"},
		{func(_ *Details, c *Content) { c.Ingredients = []Ingredient{{Name: " "}} }, "ingredients", "cooking.error.ingredient"},
	} {
		d, c := stew, stewText
		tc.change(&d, &c)
		out, err := s.Add(t.Context(), alex, d, c, false)
		refused(t, err, tc.field, tc.msg)
		if out != (Saved{}) {
			t.Errorf("%+v", out)
		}
	}
	// At the limits.
	d, c := stew, stewText
	d.Dish.Toppings, c.Active, c.Total = Toppings[:3], 5, 5
	add(t, s, d, c)
	d.Title, d.Source, c.Total = "Untimed", "", 0
	add(t, s, d, c)
	// A unit that couldn't be scaled.
	d.Title, c.Ingredients = "Odd", []Ingredient{{Name: "water", Amount: amount.Amount{Low: 1, Unit: "bucket"}}}
	if _, err := s.Add(t.Context(), alex, d, c, false); err == nil {
		t.Error("saved an amount in buckets")
	}
}

func TestDuplicates(t *testing.T) {
	s := newStore(t)
	add(t, s, stew, stewText)
	add(t, s, Details{Title: "Soup", Source: "Grandma"}, Content{})
	add(t, s, Details{Title: "Pie", Source: "https://example.com/recipe?id=1;lang=en"}, Content{})
	for _, tc := range []struct {
		title, source string
		like          bool
	}{
		{"LENTIL  Stéw!", "", true},
		{"Other", "http://example.com/lentils?id=3#top", true},
		{"Other", "https://EXAMPLE.com/lentils/?id=3&utm_medium=y", true},
		{"Other 1", "https://example.com/lentils?id=4", false},
		{"Other 5", "https://example.com/red%2Flentils", false},
		{"Other", "https://example.com/red%2flentils/", true},
		{"Other 6", "https://example.com/red/lentils", false},
		{"Other 2", "ftp://example.com/lentils?id=3", false},
		{"Other 7", "https://example.com/recipe?id=2;lang=en", false},
		{"Other", "https://www.example.com/recipe?id=1;lang=en", true},
		{"Other 3", "Grandma", false}, // she has more than one
		{"Lentil stews", "", false},
	} {
		_, err := s.Add(t.Context(), alex, Details{Title: tc.title, Status: Queued, Source: tc.source}, Content{}, false)
		var dup *DuplicateError
		if errors.As(err, &dup) != tc.like || dup != nil && len(dup.Like) != 1 {
			t.Errorf("%s, %s: %v", tc.title, tc.source, err)
		}
	}
	if out, err := s.Add(t.Context(), alex, stew, stewText, true); err != nil || out.Recipe == 0 {
		t.Errorf("again: %+v, %v", out, err)
	}
}

func TestEdit(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	id := add(t, s, stew, stewText)

	saved, err := s.Edit(ctx, sam, id, 1, " Too\nbland ", func(d *Details, c *Content) {
		d.Title = "Lentil and carrot stew"
		c.Ingredients = append(c.Ingredients, Ingredient{Name: "Carrot", Amount: amount.Parse("2")})
	})
	if err != nil || saved.Version != 2 || saved.Recipe != id {
		t.Fatalf("%+v, %v", saved, err)
	}
	if k := kind(t, s); k != "recipe.edit Lentil and carrot stew" {
		t.Error(k)
	}
	r := recipe(t, s, id, 0)
	if r.Current != 2 || r.Version.Author != "Sam" || r.Version.Reason != "Too bland" || len(r.Version.Ingredients) != 5 {
		t.Errorf("%+v", r)
	}
	if old := recipe(t, s, id, 1); !reflect.DeepEqual(old.Version.Content, stewText) || old.Current != 2 || old.Title != r.Title {
		t.Errorf("version 1: %+v", old)
	}

	// Two edits from one version: the second is refused, and so is one
	// that doesn't say what it started from.
	for _, base := range []int{1, 0} {
		if out, err := s.Edit(ctx, alex, id, base, "", func(_ *Details, c *Content) { c.Tips = "Mine" }); err != house.ErrChanged || out != (Saved{}) {
			t.Errorf("from %d: %+v, %v", base, out, err)
		}
	}
	if out, err := s.Edit(ctx, alex, id, 1, "", func(d *Details, _ *Content) { d.Source = "Mine" }); err != house.ErrChanged || out != (Saved{}) {
		t.Errorf("where it's from, from 1: %+v, %v", out, err)
	}
	// Details alone make no version, and need no base.
	saved, err = s.Edit(ctx, alex, id, 0, "", func(d *Details, _ *Content) {
		d.Status = Keeper
		d.Tags = []Tag{{"cuisine", "Catalan"}, {"", "Cosy"}, {"diet", " cosy "}}
		d.Dish = Dish{}
	})
	if err != nil || saved.Version != 2 || saved.Action == 0 || kind(t, s) != "recipe.details Lentil and carrot stew" {
		t.Errorf("%+v, %v, %s", saved, err, kind(t, s))
	}
	if r := recipe(t, s, id, 0); r.Status != Keeper || r.Current != 2 || !slices.Equal(r.Tags, []Tag{{"cuisine", "Catalan"}, {"other", "Cosy"}}) || !r.Dish.plain() {
		t.Errorf("%+v", r)
	}
	// The same again is no action, whatever the version it started from.
	if saved, err := s.Edit(ctx, alex, id, 2, "Nothing", func(*Details, *Content) {}); err != nil || saved != (Saved{0, id, 2}) {
		t.Errorf("no change: %+v, %v", saved, err)
	}
	for _, tc := range []struct {
		to   Status
		kind string
	}{{Archived, "recipe.archive"}, {Queued, "recipe.unarchive"}, {ToRetry, "recipe.details"}} {
		s.Edit(ctx, alex, id, 0, "", func(d *Details, _ *Content) { d.Status = tc.to })
		if k, _, _ := strings.Cut(kind(t, s), " "); k != tc.kind {
			t.Errorf("to %s: %s", tc.to, k)
		}
	}
	_, err = s.Edit(ctx, alex, id, 0, "", func(d *Details, _ *Content) { d.Title = "" })
	refused(t, err, "title", "cooking.error.title")
	_, err = s.Edit(ctx, alex, id, 2, "", func(_ *Details, c *Content) { c.Active = -1 })
	refused(t, err, "time", "cooking.error.time")
	if _, err := s.Edit(ctx, alex, 9, 0, "", func(*Details, *Content) {}); err != house.ErrNotFound {
		t.Errorf("a missing recipe: %v", err)
	}
}

// What change does to its arguments' lists doesn't reach the comparison
// with what was there.
func TestEditInPlace(t *testing.T) {
	s := newStore(t)
	id := add(t, s, stew, stewText)
	saved, err := s.Edit(t.Context(), alex, id, 1, "", func(d *Details, c *Content) {
		d.Tags[0].Name, d.Dish.Toppings[0] = "Lunch", "egg"
		c.Ingredients[0].Name, c.Steps[0] = "Chickpeas", "Fry."
	})
	r := recipe(t, s, id, 0)
	if err != nil || saved.Version != 2 || r.Version.Steps[0] != "Fry." || r.Version.Ingredients[0].Name != "Chickpeas" || r.Dish.Toppings[0] != "egg" || r.Tags[1].Name != "Lunch" {
		t.Errorf("%+v, %v: %+v", saved, err, r)
	}
}

func TestTagSpelling(t *testing.T) {
	s := newStore(t)
	add(t, s, stew, stewText)
	id := add(t, s, Details{Title: "Soup", Tags: []Tag{{"other", "catalan"}, {"meal", "Lunch"}}}, Content{})
	if got := recipe(t, s, id, 0).Tags; !slices.Equal(got, []Tag{{"cuisine", "Catalan"}, {"meal", "Lunch"}}) {
		t.Errorf("%v", got)
	}
	if saved, err := s.Edit(t.Context(), alex, id, 0, "", func(d *Details, _ *Content) { d.Tags[0].Name = "CATALAN" }); err != nil || saved.Action != 0 {
		t.Errorf("another spelling of a tag it has: %+v, %v", saved, err)
	}
	// An accent, or an accented capital, is no other tag.
	add(t, s, Details{Title: "Hummus", Tags: []Tag{{"cuisine", "Àrab"}, {"other", "arab"}}}, Content{})
	last := add(t, s, Details{Title: "Falafel", Tags: []Tag{{"other", "àrab"}}}, Content{})
	for _, r := range []int64{last - 1, last} {
		if got := recipe(t, s, r, 0).Tags; !slices.Equal(got, []Tag{{"cuisine", "Àrab"}}) {
			t.Errorf("%v", got)
		}
	}
	// Giving a tag it has another kind gives it to every recipe's.
	saved, err := s.Edit(t.Context(), alex, last, 0, "", func(d *Details, _ *Content) { d.Tags[0].Kind = "meal" })
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []int64{last - 1, last} {
		if got := recipe(t, s, r, 0).Tags; !slices.Equal(got, []Tag{{"meal", "Àrab"}}) {
			t.Errorf("%v", got)
		}
	}
	if _, err := s.House.Undo(t.Context(), alex, saved.Action); err != nil {
		t.Fatal(err)
	}
	if got := recipe(t, s, last-1, 0).Tags; !slices.Equal(got, []Tag{{"cuisine", "Àrab"}}) {
		t.Errorf("undone: %v", got)
	}
}

func TestVersions(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	id := add(t, s, stew, stewText)
	other := add(t, s, Details{Title: "Soup"}, Content{Ingredients: ingredients("1 leek")})
	edit := func(tips string) Saved {
		t.Helper()
		r := recipe(t, s, id, 0)
		out, err := s.Edit(ctx, sam, id, r.Current, "", func(_ *Details, c *Content) { c.Tips = tips })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	second := edit("Two")
	third := edit("Three")

	restored, err := s.Restore(ctx, alex, id, 1)
	if err != nil || restored.Version != 4 || restored.Recipe != id || kind(t, s) != "recipe.restore Lentil stew" {
		t.Fatalf("%+v, %v", restored, err)
	}
	vs, err := s.Versions(ctx, id)
	if err != nil || len(vs) != 4 || vs[0].Number != 4 || vs[0].Restores != 1 || vs[1].Restores != 0 || vs[2].Tips != "Two" ||
		!reflect.DeepEqual(vs[0].Content, stewText) || !reflect.DeepEqual(vs[3].Content, stewText) {
		t.Errorf("%+v, %v", vs, err)
	}
	if vs, err := s.Versions(ctx, other); err != nil || len(vs) != 1 || vs[0].Ingredients[0].Name != "leek" {
		t.Errorf("%+v, %v", vs, err)
	}
	if out, err := s.Restore(ctx, alex, id, 4); err != nil || out != (Saved{0, id, 4}) {
		t.Errorf("restoring the current one: %+v, %v", out, err)
	}
	if out, err := s.Restore(ctx, sam, id, 1); err != nil || out != (Saved{0, id, 4}) {
		t.Errorf("restoring the same one again: %+v, %v", out, err)
	}
	for _, bad := range [][2]int64{{id, 9}, {id, 0}, {99, 1}} {
		if _, err := s.Restore(ctx, alex, bad[0], int(bad[1])); err != house.ErrNotFound {
			t.Errorf("restore %v: %v", bad, err)
		}
	}
	if _, err := s.Versions(ctx, 99); err != house.ErrNotFound {
		t.Errorf("versions of nothing: %v", err)
	}

	// A version others came after can't be undone; the last one can, and
	// brought back.
	if _, err := s.House.Undo(ctx, alex, second.Action); err != house.ErrChanged {
		t.Errorf("undo of a version in the middle: %v", err)
	}
	undone := undo(t, s, restored.Action)
	undone3 := undo(t, s, third.Action)
	if r := recipe(t, s, id, 0); r.Current != 2 || r.Version.Tips != "Two" {
		t.Errorf("%+v", r)
	}
	if _, err := s.House.Undo(ctx, alex, undone); err != house.ErrChanged {
		t.Errorf("version 4 came back after 2: %v", err)
	}

	// The next takes a number of its own, so an edit that started from an
	// undone version is refused.
	next, err := s.Restore(ctx, alex, id, 1)
	if err != nil || next.Version != 5 {
		t.Fatalf("after an undo: %+v, %v", next, err)
	}
	undo(t, s, next.Action)
	if got := edit("Six"); got.Version != 6 {
		t.Errorf("after an undo: %+v", got)
	}
	for _, base := range []int{3, 4, 5} {
		if _, err := s.Edit(ctx, sam, id, base, "", func(_ *Details, c *Content) { c.Tips = "Stale" }); err != house.ErrChanged {
			t.Errorf("an edit of version %d, undone: %v", base, err)
		}
	}
	// Nor does the third come back beside the sixth, which took its place.
	if _, err := s.House.Undo(ctx, alex, undone3); err != house.ErrChanged {
		t.Errorf("version 3 came back beside 6: %v", err)
	}
	if got, err := s.Edit(ctx, sam, other, 1, "", func(_ *Details, c *Content) { c.Tips = "Two" }); err != nil || got.Version != 2 {
		t.Errorf("another recipe: %+v, %v", got, err)
	}
}

// What's read of a recipe is all from one moment, though it takes a few
// queries.
func TestReadsOneMoment(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	id := add(t, s, stew, stewText)
	done := make(chan error, 1)
	go func() {
		for i := range 60 {
			_, action, err := s.LogCook(ctx, alex, id, CookLog{By: []int64{1}, Ratings: []Rating{{User: 1, Score: 8}}})
			if err == nil && i%2 == 0 {
				_, err = s.House.Undo(ctx, alex, action)
			}
			if err == nil {
				_, err = s.Add(ctx, alex, Details{Title: fmt.Sprint("Soup ", i), Status: Queued, Tags: []Tag{{"meal", "Lunch"}}}, Content{Ingredients: ingredients("1 leek")}, false)
			}
			if err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
			return
		default:
		}
		r, err := s.Recipe(ctx, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range r.Cooks {
			if len(c.By) != 1 || len(c.Ratings) != 1 {
				t.Fatalf("half a cook: %+v", c)
			}
		}
		all, err := s.Find(ctx, Query{})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range all {
			if len(r.Tags) == 0 {
				t.Fatalf("half a recipe: %+v", r)
			}
		}
	}
}

func TestNotes(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	id := add(t, s, stew, stewText)
	if a, err := s.AddNote(ctx, sam, id, " Try it\nwith rice "); err != nil || a == 0 || kind(t, s) != "recipe.note Lentil stew" {
		t.Errorf("%d, %v", a, err)
	}
	if _, err := s.AddNote(ctx, house.By{}, id, "From before"); err != nil {
		t.Error(err)
	}
	r := recipe(t, s, id, 0)
	if want := []Note{{1, "Sam", "Try it\nwith rice", t0.Add(2 * time.Minute)}, {2, "", "From before", t0.Add(3 * time.Minute)}}; !reflect.DeepEqual(r.Notes, want) {
		t.Errorf("%+v", r.Notes)
	}
	_, err := s.AddNote(ctx, sam, id, " ")
	refused(t, err, "text", "cooking.error.note")
	if _, err := s.AddNote(ctx, sam, 9, "x"); err != house.ErrNotFound {
		t.Error(err)
	}
	if a, err := s.EditNote(ctx, alex, 1, "Try it\nwith rice", "With bread "); err != nil || a == 0 || kind(t, s) != "recipe.note.edit Lentil stew" {
		t.Errorf("%d, %v", a, err)
	}
	if a, err := s.EditNote(ctx, alex, 2, "From before", ""); err != nil || a == 0 || kind(t, s) != "recipe.note.delete Lentil stew" {
		t.Errorf("%d, %v", a, err)
	}
	if r := recipe(t, s, id, 0); len(r.Notes) != 1 || r.Notes[0].Text != "With bread" || r.Notes[0].Who != "Sam" {
		t.Errorf("%+v", r.Notes)
	}
	if _, err := s.EditNote(ctx, alex, 2, "", "x"); err != house.ErrNotFound {
		t.Error(err)
	}
}

func TestCooks(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	id := add(t, s, stew, stewText)
	if _, err := s.Edit(ctx, alex, id, 1, "", func(_ *Details, c *Content) { c.Tips = "" }); err != nil {
		t.Fatal(err)
	}

	first, _, err := s.LogCook(ctx, sam, id, CookLog{Version: 1, On: "2026-02", By: []int64{2, 1}, Changes: " Less salt ", Notes: "Good\n",
		Ratings: []Rating{{User: 1, Score: 7}, {User: 2, Score: 8}}})
	if err != nil || kind(t, s) != "cook.log Lentil stew" {
		t.Fatal(err)
	}
	// 7 and 8 average under four stars.
	if r := recipe(t, s, id, 0); r.Status != ToRetry {
		t.Errorf("status %s", r.Status)
	}
	last, _, err := s.LogCook(ctx, sam, id, CookLog{On: "2026-02-20"})
	if err != nil {
		t.Fatal(err)
	}
	undated, _, err := s.LogCook(ctx, sam, id, CookLog{Ratings: []Rating{{Score: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	r := recipe(t, s, id, 1)
	want := []Cook{
		{ID: last, Recipe: id, Version: 2, On: "2026-02-20"},
		{ID: first, Recipe: id, Version: 1, On: "2026-02", By: []house.User{{ID: 1, Name: "Alex"}, {ID: 2, Name: "Sam"}}, Changes: "Less salt", Notes: "Good", Ratings: []Rating{{1, "Alex", 7}, {2, "Sam", 8}}},
		{ID: undated, Recipe: id, Version: 2, Ratings: []Rating{{0, "", 10}}},
	}
	if !reflect.DeepEqual(r.Cooks, want) || r.Status != ToRetry {
		t.Errorf("got  %+v\nwant %+v", r.Cooks, want)
	}

	a, err := s.EditCook(ctx, alex, first, nil, CookLog{Version: 2, On: "2026", By: []int64{2}, Ratings: []Rating{{User: 1, Score: 9}, {Score: 3}}})
	if err != nil || kind(t, s) != "cook.edit Lentil stew" {
		t.Fatal(err)
	}
	c, err := s.Cook(ctx, first)
	if err != nil || c.Version != 2 || c.On != "2026" || len(c.By) != 1 || c.By[0].ID != 2 || c.Changes+c.Notes != "" || !slices.Equal(c.Ratings, []Rating{{0, "", 3}, {1, "Alex", 9}}) {
		t.Errorf("%+v, %v", c, err)
	}
	undo(t, s, a)
	if c, _ := s.Cook(ctx, first); !reflect.DeepEqual(c, want[1]) {
		t.Errorf("undone: %+v", c)
	}
	if _, err := s.EditCook(ctx, alex, first, nil, CookLog{Notes: "Kept its version"}); err != nil {
		t.Error(err)
	}
	if c, _ := s.Cook(ctx, first); c.Version != 1 || c.On != "" || c.By != nil || c.Ratings != nil {
		t.Errorf("%+v", c)
	}

	if _, err := s.Rate(ctx, sam, last, 2, 9); err != nil || kind(t, s) != "cook.rate Lentil stew" {
		t.Error(err)
	}
	s.Rate(ctx, alex, last, 1, 4)
	s.Rate(ctx, sam, last, 2, 10)
	if c, _ := s.Cook(ctx, last); !slices.Equal(c.Ratings, []Rating{{1, "Alex", 4}, {2, "Sam", 10}}) {
		t.Errorf("%+v", c.Ratings)
	}
	if _, err := s.Rate(ctx, sam, last, 2, 0); err != nil || kind(t, s) != "cook.unrate Lentil stew" {
		t.Error(err)
	}
	if c, _ := s.Cook(ctx, last); !slices.Equal(c.Ratings, []Rating{{1, "Alex", 4}}) {
		t.Errorf("%+v", c.Ratings)
	}

	a, err = s.DeleteCook(ctx, sam, last)
	if err != nil || kind(t, s) != "cook.delete Lentil stew" {
		t.Error(err)
	}
	if r := recipe(t, s, id, 0); len(r.Cooks) != 2 {
		t.Errorf("%+v", r.Cooks)
	}
	undo(t, s, a)
	if r := recipe(t, s, id, 0); len(r.Cooks) != 3 || len(r.Cooks[0].Ratings) != 1 {
		t.Errorf("%+v", r.Cooks)
	}
}

func TestCooksRefuse(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	id := add(t, s, stew, stewText)
	cook, _, err := s.LogCook(ctx, alex, id, CookLog{Ratings: []Rating{{User: 1, Score: 1}, {User: 2, Score: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		l          CookLog
		field, msg string
	}{
		{CookLog{On: "yesterday"}, "on", "cooking.error.date"},
		{CookLog{Ratings: []Rating{{User: 1}}}, "rating", "cooking.error.rating"},
		{CookLog{Ratings: []Rating{{User: 1, Score: 11}}}, "rating", "cooking.error.rating"},
		{CookLog{Ratings: []Rating{{User: 1, Score: 5}, {User: 1, Score: 6}}}, "rating", "cooking.error.rating"},
	} {
		c, a, err := s.LogCook(ctx, alex, id, tc.l)
		refused(t, err, tc.field, tc.msg)
		if c != 0 || a != 0 {
			t.Errorf("refused, but made %d", c)
		}
		_, err = s.EditCook(ctx, alex, cook, nil, tc.l)
		refused(t, err, tc.field, tc.msg)
	}
	_, err = s.Rate(ctx, alex, cook, 1, 11)
	refused(t, err, "rating", "cooking.error.rating")

	_, _, noRecipe := s.LogCook(ctx, alex, 9, CookLog{})
	c, _, noVersion := s.LogCook(ctx, alex, id, CookLog{Version: 2})
	_, noCook := s.Cook(ctx, 9)
	_, noEdit := s.EditCook(ctx, alex, 9, nil, CookLog{})
	_, noNewVersion := s.EditCook(ctx, alex, cook, nil, CookLog{Version: 2})
	_, noRate := s.Rate(ctx, alex, 9, 1, 5)
	_, noDelete := s.DeleteCook(ctx, alex, 9)
	for i, err := range []error{noRecipe, noVersion, noCook, noEdit, noNewVersion, noRate, noDelete} {
		if err != house.ErrNotFound || c != 0 {
			t.Errorf("%d: %v", i, err)
		}
	}
}

// A cook points at the version made, so a version that was cooked can't
// be undone from under it.
func TestUndoKeepsCooks(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	id := add(t, s, stew, stewText)
	saved, err := s.Edit(ctx, alex, id, 1, "", func(_ *Details, c *Content) { c.Tips = "" })
	if err != nil {
		t.Fatal(err)
	}
	_, logged, err := s.LogCook(ctx, sam, id, CookLog{Ratings: []Rating{{User: 2, Score: 8}}})
	if err != nil {
		t.Fatal(err)
	}
	if r := recipe(t, s, id, 0); r.Status != Keeper {
		t.Errorf("four stars: %s", r.Status)
	}
	if _, err := s.House.Undo(ctx, alex, saved.Action); err != house.ErrChanged {
		t.Errorf("undo of a version that was cooked: %v", err)
	}
	undo(t, s, logged)
	if r := recipe(t, s, id, 0); r.Status != Queued || len(r.Cooks) != 0 {
		t.Errorf("%+v", r)
	}
	undo(t, s, saved.Action)
	undo(t, s, 1)
	if _, err := s.Recipe(ctx, id, 0); err != house.ErrNotFound {
		t.Errorf("undone: %v", err)
	}
	// Its number isn't given out again.
	if next := add(t, s, Details{Title: "Soup"}, Content{}); next != id+1 {
		t.Errorf("the next recipe is %d", next)
	}
}

// A recipe can come back after another was added: none of its rows' places
// are taken.
func TestUndoDeleteAfterAdd(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	id := add(t, s, stew, stewText)
	if _, _, err := s.LogCook(ctx, sam, id, CookLog{By: []int64{1, 2}, Ratings: []Rating{{User: 2, Score: 8}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddNote(ctx, alex, id, "Freezes well"); err != nil {
		t.Fatal(err)
	}
	before := recipe(t, s, id, 0)
	gone, err := s.Delete(ctx, alex, id)
	if err != nil {
		t.Fatal(err)
	}
	other := add(t, s, Details{Title: "Soup", Tags: []Tag{{"meal", "Lunch"}}}, Content{Ingredients: ingredients("1 leek")})
	if _, _, err := s.LogCook(ctx, alex, other, CookLog{By: []int64{1}, Ratings: []Rating{{User: 1, Score: 9}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddNote(ctx, alex, other, "Good cold"); err != nil {
		t.Fatal(err)
	}
	undo(t, s, gone)
	if after := recipe(t, s, id, 0); !reflect.DeepEqual(after, before) {
		t.Errorf("came back as\n%+v\nwant\n%+v", after, before)
	}
}

func TestDelete(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	id := add(t, s, stew, stewText)
	other := add(t, s, Details{Title: "Soup", Tags: []Tag{{"meal", "Lunch"}}}, Content{Ingredients: ingredients("1 leek")})
	s.Edit(ctx, alex, id, 1, "", func(_ *Details, c *Content) { c.Tips = "" })
	s.Restore(ctx, alex, id, 1)
	for _, r := range []int64{id, other} {
		if _, _, err := s.LogCook(ctx, alex, r, CookLog{By: []int64{1}, Ratings: []Rating{{User: 1, Score: 9}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddNote(ctx, alex, r, "Nice"); err != nil {
			t.Fatal(err)
		}
	}
	was, kept := recipe(t, s, id, 0), recipe(t, s, other, 0)

	a, err := s.Delete(ctx, alex, id)
	if err != nil || kind(t, s) != "recipe.delete Lentil stew" {
		t.Fatal(err)
	}
	if _, err := s.Recipe(ctx, id, 0); err != house.ErrNotFound {
		t.Errorf("deleted: %v", err)
	}
	if got := recipe(t, s, other, 0); !reflect.DeepEqual(got, kept) {
		t.Errorf("the other: %+v", got)
	}
	undo(t, s, a)
	if got := recipe(t, s, id, 0); !reflect.DeepEqual(got, was) {
		t.Errorf("got  %+v\nwant %+v", got, was)
	}
	if _, err := s.Delete(ctx, alex, 9); err != house.ErrNotFound {
		t.Error(err)
	}
}

func TestScaled(t *testing.T) {
	r := stewText.Ingredients
	if a := r[0].Scaled(.5); a.Low != 150 {
		t.Errorf("half of 300 g: %+v", a)
	}
	if a := r[1].Scaled(.5); a != r[1].Amount {
		t.Errorf("a fixed amount: %+v", a)
	}
}

func TestStars(t *testing.T) {
	for stars, want := range map[float64]Score{.5: 1, 3.5: 7, 5: 10, 0: 0, 5.5: 0, 3.2: 0, -1: 0} {
		got, err := FromStars(stars)
		if got != want || (err == nil) != (want != 0) || want != 0 && got.Stars() != stars {
			t.Errorf("%g stars: %d, %v", stars, got, err)
		}
	}
}

func TestFind(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	curry := add(t, s, Details{Title: "Chickpea curry", Tags: []Tag{{"cuisine", "Indian"}, {"meal", "Dinner"}}, Dish: stew.Dish},
		Content{Active: 10, Total: 30, Ingredients: ingredients("2 cans chickpeas", "1 onion", "1 eggplant")})
	omelette := add(t, s, Details{Title: "Truita de patates", Tags: []Tag{{"meal", "Dinner"}}, Source: "Grandma"},
		Content{Ingredients: append(ingredients("4 eggs", "3 potatoes"), Ingredient{Name: "Onions", Optional: true})})
	old := add(t, s, Details{Title: "Liver", Status: Archived}, Content{Ingredients: ingredients("1 onion")})

	log := func(r int64, l CookLog) {
		t.Helper()
		if _, _, err := s.LogCook(ctx, alex, r, l); err != nil {
			t.Fatal(err)
		}
	}
	log(omelette, CookLog{On: "2026-01-10", Ratings: []Rating{{User: 1, Score: 8}, {User: 2, Score: 9}}})
	log(omelette, CookLog{On: "2025", Ratings: []Rating{{User: 1, Score: 10}}})
	log(curry, CookLog{On: "2026-02-10", Ratings: []Rating{{User: 1, Score: 6}}})
	if _, err := s.Edit(ctx, alex, curry, 1, "", func(_ *Details, c *Content) { c.Ingredients[2].Name = "Spinach" }); err != nil {
		t.Fatal(err)
	}
	log(curry, CookLog{On: "2026-02"})

	all, err := s.Find(ctx, Query{})
	if err != nil || len(all) != 2 {
		t.Fatalf("%+v, %v", all, err)
	}
	want := Summary{ID: curry, Details: Details{Title: "Chickpea curry", Status: ToRetry, Dish: stew.Dish, Tags: []Tag{{"cuisine", "Indian"}, {"meal", "Dinner"}}},
		Version: 2, Active: 10, Total: 30, Cooks: 2, LastCooked: "2026-02-10", Rating: 6, Rated: 1}
	if !reflect.DeepEqual(all[0], want) {
		t.Errorf("got  %+v\nwant %+v", all[0], want)
	}
	if o := all[1]; o.Rating != 9 || o.Rated != 1 || o.Cooks != 2 || o.LastCooked != "2026-01-10" || o.Status != Keeper {
		t.Errorf("%+v", o)
	}

	for name, tc := range map[string]struct {
		q    Query
		want []int64
	}{
		"typed":                {Query{Text: "chick"}, []int64{curry}},
		"title and ingredient": {Query{Text: "patata eggs"}, []int64{omelette}},
		"a tag":                {Query{Text: "dinner ind"}, []int64{curry}},
		"the source":           {Query{Text: "grandma"}, []int64{omelette}},
		"an old ingredient":    {Query{Text: "eggplant"}, nil},
		"with":                 {Query{With: []string{"onion"}}, []int64{curry, omelette}},
		"with both":            {Query{With: []string{"onion", "egg"}}, []int64{omelette}},
		"without":              {Query{Without: []string{"chickpea"}}, []int64{omelette}},
		"without nothing":      {Query{With: []string{""}, Without: []string{" ", "🍋"}, Tags: []string{""}}, []int64{curry, omelette}},
		"without an optional":  {Query{Without: []string{"onion"}}, []int64{omelette}},
		"tagged":               {Query{Tags: []string{"DINNER", "indian"}}, []int64{curry}},
		"tagged once":          {Query{Tags: []string{"Indian"}}, []int64{curry}},
		"archived":             {Query{Status: []Status{Archived}}, []int64{old}},
		"by status":            {Query{Status: []Status{Keeper, Archived}}, []int64{omelette, old}},
		"rated":                {Query{Rating: 9}, []int64{omelette}},
		"rated less":           {Query{Rating: 10}, nil},
		"not lately":           {Query{NotSince: "2026-02-01"}, []int64{omelette}},
		"not since the day":    {Query{NotSince: "2026-01-10"}, nil},
	} {
		got, err := s.Find(ctx, tc.q)
		ids := []int64(nil)
		for _, r := range got {
			ids = append(ids, r.ID)
		}
		if err != nil || !slices.Equal(ids, tc.want) {
			t.Errorf("%s: %v, %v; want %v", name, ids, err, tc.want)
		}
	}

	// Never cooked is not cooked lately.
	fresh := add(t, s, Details{Title: "Toast"}, Content{})
	if got, _ := s.Find(ctx, Query{NotSince: "2020"}); len(got) != 1 || got[0].ID != fresh {
		t.Errorf("%v", fmt.Sprint(got))
	}
}

// Titles without letters are told apart as they're written, and a date is
// kept as it was read.
func TestTitlesWithoutWords(t *testing.T) {
	s := newStore(t)
	lemon := add(t, s, Details{Title: "🍋", Status: Queued}, Content{})
	add(t, s, Details{Title: "🍊"}, Content{})
	var dup *DuplicateError
	if _, err := s.Add(t.Context(), alex, Details{Title: "🍋", Status: Queued}, Content{}, false); !errors.As(err, &dup) || !slices.Equal(dup.Like, []Named{{lemon, "🍋"}}) {
		t.Errorf("a second lemon: %v", err)
	}
	if _, _, err := s.LogCook(t.Context(), alex, lemon, CookLog{On: " 2024 "}); err != nil {
		t.Error(err)
	}
	if r := recipe(t, s, lemon, 0); len(r.Cooks) != 1 || r.Cooks[0].On != "2024" {
		t.Errorf("%+v", r.Cooks)
	}
}

// A save sent again changes nothing, not even the kind that someone has
// given its tag since.
func TestEditSentAgain(t *testing.T) {
	s := newStore(t)
	id := add(t, s, Details{Title: "Pie", Status: Queued}, Content{})
	save := func() (Saved, error) {
		return s.Edit(t.Context(), alex, id, 1, "", func(d *Details, c *Content) {
			d.Tags, d.Dish, c.Tips = []Tag{{"meal", "Dinner"}}, Dish{Vessel: "plate", Food: "soup", Colour: "red"}, "Hot."
		})
	}
	if out, err := save(); err != nil || out.Version != 2 {
		t.Fatalf("%+v, %v", out, err)
	}
	if out, err := save(); err != nil || out.Action != 0 || out.Version != 2 {
		t.Errorf("sent again: %+v, %v", out, err)
	}
	if _, err := s.Edit(t.Context(), sam, id, 0, "", func(d *Details, _ *Content) { d.Tags[0].Kind = "other" }); err != nil {
		t.Fatal(err)
	}
	if out, err := save(); err != nil || out.Action != 0 {
		t.Errorf("sent once more: %+v, %v", out, err)
	}
	if r, err := s.Recipe(t.Context(), id, 0); err != nil || r.Tags[0].Kind != "other" {
		t.Errorf("the tag is %+v, %v", r.Tags, err)
	}
	for _, dish := range []Dish{{"plate", "soup", "red", []string{"egg"}}, {"bowl", "soup", "red", nil}, {"plate", "rice", "red", nil}, {"plate", "soup", "green", nil}} {
		if _, err := s.Edit(t.Context(), sam, id, 0, "", func(d *Details, _ *Content) { d.Dish = dish }); err != nil {
			t.Fatal(err)
		}
		if _, err := save(); err != house.ErrChanged {
			t.Errorf("drawn as %+v: %v", dish, err)
		}
	}
}

// Only those that are known to be there can have a twin.
func TestAddKnown(t *testing.T) {
	s := newStore(t)
	pie := Details{Title: "Pie", Status: Queued}
	first := add(t, s, pie, Content{})
	known := func(n Named) bool { return n.ID == first }
	if _, _, err := s.add(t.Context(), alex, pie, Content{}, known, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.add(t.Context(), alex, pie, Content{}, known, nil); !errors.As(err, new(*DuplicateError)) {
		t.Errorf("with one more there: %v", err)
	}
}
