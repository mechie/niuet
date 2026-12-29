// Package cooking is the cooking section: recipes, their versions, and
// how each cook of them went.
package cooking

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// A Store reads and changes the section's data.
type Store struct{ House *house.House }

// A Recipe is a recipe as one of its versions has it, with everything
// said about it.
type Recipe struct {
	ID int64 // its number: 4 is "R4"
	Details
	Current int // the number of its newest version
	Version Version
	Notes   []Note // oldest first
	Cooks   []Cook // of every version, latest first
}

// Details is what a recipe has whatever the version. Changing them
// doesn't make a new one.
type Details struct {
	Title  string
	Status Status
	Source string // a link, or words: "Grandma's notebook"
	Dish   Dish
	Tags   []Tag
}

// Status says what someone means to do with a recipe.
type Status string

const (
	Queued   Status = "queued" // never made
	Keeper   Status = "keeper"
	ToRetry  Status = "to_retry"
	Archived Status = "archived"
)

// Statuses are all of them, in the order they're offered.
func Statuses() []Status { return []Status{Keeper, ToRetry, Queued, Archived} }

// A Tag groups recipes. Its name is as someone typed it.
type Tag struct{ Kind, Name string }

// TagKinds are what a Tag can be about.
func TagKinds() []string { return []string{"cuisine", "meal", "diet", "equipment", "other"} }

// A Dish is the words a recipe's drawing is made from. The zero Dish is
// a plain plate.
type Dish struct {
	Vessel   string
	Food     string
	Colour   string
	Toppings []string // up to MostToppings
}

// The words a Dish can have.
var (
	Vessels  = []string{"plate", "bowl", "pan", "tray", "glass"}
	Foods    = []string{"soup", "rice", "noodles", "pieces", "bake", "leaves"}
	Colours  = []string{"red", "orange", "gold", "brown", "cream", "green", "pink", "cocoa"}
	Toppings = []string{"carrot", "potato", "beans", "peas", "herbs", "mushroom", "egg", "tomato", "cheese", "chilli", "seeds", "berries"}
)

const MostToppings = 3

// A Version is a recipe's text at one point. It never changes: an edit
// makes another.
type Version struct {
	Number int // from 1
	Content
	Author   string // "" when nobody is named: an import
	Reason   string // why it changed
	Restores int    // the earlier version it is a copy of; 0: none
	At       time.Time
}

// Content is a version's text.
type Content struct {
	Yield Yield
	// In minutes; 0: not said.
	Active, Total int
	Ingredients   []Ingredient
	Steps         []string
	Tips          string
}

// A Yield is how much a recipe makes. The zero Yield says nothing.
type Yield struct {
	Low, High float64 // High 0: no range
	Unit      string  // "muffins"; "": servings
}

// An Ingredient is a line of a recipe's list.
type Ingredient struct {
	Section string // the group it's under: "Sauce"
	Name    string
	Amount  amount.Amount
	Note    string // "crushed"
	// Optional is one the dish can do without.
	Optional bool
	// Fixed keeps the amount when the recipe is scaled, because of
	// WhyFixed: the liquid a pressure cooker needs, however little is in it.
	Fixed    bool
	WhyFixed string
}

// Scaled is the ingredient for factor times the recipe.
func (i Ingredient) Scaled(factor float64) amount.Amount {
	if i.Fixed {
		return i.Amount
	}
	return i.Amount.Scale(factor)
}

// A Note is a comment on a recipe, not about one cook.
type Note struct {
	ID   int64
	Who  string // "": nobody is named
	Text string
	At   time.Time
}

// A Cook is one time someone made a recipe.
type Cook struct {
	ID      int64
	Recipe  int64
	Version int        // the one they made
	On      fuzzy.Date // "": not known
	By      []house.User
	Changes string // what they did differently that day
	Notes   string
	Ratings []Rating
}

// A Rating is what someone thought of a cook.
type Rating struct {
	User  int64 // 0: nobody said whose
	Who   string
	Score Score
}

// A Score is from 1 to 10 half stars; 0 is none.
type Score int

// Stars is the score as it's shown and entered: 7 is 3.5.
func (s Score) Stars() float64 { return float64(s) / 2 }

// FromStars is the score for 0.5 to 5 stars, in halves.
func FromStars(stars float64) (Score, error) {
	if s := Score(stars * 2); s >= 1 && s <= 10 && s.Stars() == stars {
		return s, nil
	}
	return 0, invalid("rating", "cooking.error.rating")
}

// A querier is the database, or an action under way.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// collect runs a query and scans each of its rows.
func collect[T any](ctx context.Context, q querier, scan func(*sql.Rows, *T) error, query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func invalid(field, msg string, args ...any) error {
	return &house.ValidationError{Field: field, Msg: msg, Args: args}
}

// line is s on one line, and text s with its lines kept, both without
// space around them.
func line(s string) string { return strings.Join(strings.Fields(s), " ") }

func text(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }

// clean is d tidied up, or why it can't be saved.
func (d Details) clean() (Details, error) {
	d.Title, d.Source = line(d.Title), line(d.Source)
	if d.Title == "" {
		return d, invalid("title", "cooking.error.title")
	}
	if !slices.Contains(Statuses(), d.Status) {
		return d, invalid("status", "error.choice")
	}
	if err := d.Dish.check(); err != nil {
		return d, err
	}
	var tags []Tag
	for _, t := range d.Tags {
		t.Name = line(t.Name)
		if strings.Contains(t.Name, ",") { // the form has commas between them
			return d, invalid("tags", "cooking.error.tag")
		}
		if t.Name == "" || slices.ContainsFunc(tags, func(u Tag) bool { return words.Key(u.Name) == words.Key(t.Name) }) {
			continue
		}
		if t.Kind == "" {
			t.Kind = "other"
		}
		if !slices.Contains(TagKinds(), t.Kind) {
			return d, invalid("tags", "error.choice")
		}
		tags = append(tags, t)
	}
	d.Tags = tags
	return d, nil
}

// same reports whether two recipes have the same details, but for how
// their tags are written, sorted and kept, and their kinds.
func (d Details) same(as Details) bool {
	return d.Title == as.Title && d.Status == as.Status && d.Source == as.Source && d.Dish.same(as.Dish) &&
		slices.Equal(tagKeys(d.Tags), tagKeys(as.Tags))
}

// tagKeys is which tags those are, however they're written and sorted.
func tagKeys(tags []Tag) []string {
	var out []string
	for _, t := range tags {
		if key := words.Key(t.Name); key != "" {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// same is for toppings that are none, or no list at all.
func (d Dish) same(as Dish) bool {
	return d.Vessel == as.Vessel && d.Food == as.Food && d.Colour == as.Colour && slices.Equal(d.Toppings, as.Toppings)
}

func (d Dish) check() error {
	if d.plain() {
		return nil
	}
	ok := slices.Contains(Vessels, d.Vessel) && slices.Contains(Foods, d.Food) && slices.Contains(Colours, d.Colour) &&
		len(d.Toppings) <= MostToppings
	for i, t := range d.Toppings {
		ok = ok && slices.Contains(Toppings, t) && !slices.Contains(d.Toppings[:i], t)
	}
	if !ok {
		return invalid("dish", "cooking.error.dish")
	}
	return nil
}

func (d Dish) plain() bool {
	return d.Vessel == "" && d.Food == "" && d.Colour == "" && len(d.Toppings) == 0
}

// mostLines is more ingredients or steps than any recipe has. Comparing two
// versions takes the product of theirs in memory.
const mostLines = 500

// clean is c tidied up, or why it can't be saved.
func (c Content) clean() (Content, error) {
	if len(c.Ingredients) > mostLines {
		return c, invalid("ingredients", "cooking.error.long", mostLines)
	}
	if len(c.Steps) > mostLines {
		return c, invalid("steps", "cooking.error.long", mostLines)
	}
	c.Yield.Unit = line(c.Yield.Unit)
	if y := c.Yield; y.Low < 0 || y.High != 0 && y.High <= y.Low || y.Low == 0 && y != (Yield{}) {
		return c, invalid("yield", "cooking.error.yield")
	}
	if c.Active < 0 || c.Total < 0 || c.Total > 0 && c.Active > c.Total {
		return c, invalid("time", "cooking.error.time")
	}
	in := make([]Ingredient, len(c.Ingredients))
	for i, g := range c.Ingredients {
		g.Section, g.Name, g.Note, g.WhyFixed = line(g.Section), line(g.Name), line(g.Note), line(g.WhyFixed)
		g.Fixed = g.Fixed || g.WhyFixed != ""
		if g.Name == "" {
			return c, invalid("ingredients", "cooking.error.ingredient")
		}
		if !g.Amount.Known() { // no form sends one, and it couldn't be scaled
			return c, fmt.Errorf("cooking: no unit %q", g.Amount.Unit)
		}
		in[i] = g
	}
	steps := []string{}
	for _, s := range c.Steps {
		if s = text(s); s != "" {
			steps = append(steps, s)
		}
	}
	c.Ingredients, c.Steps, c.Tips = in, steps, text(c.Tips)
	return c, nil
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s) // db.Time wrote it
	return t
}

func null[T comparable](v T) any {
	var zero T
	if v == zero {
		return nil
	}
	return v
}

func stamp(a *house.Act) string { return db.Time(a.At) }
