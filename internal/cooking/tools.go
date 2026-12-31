package cooking

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mechie/butaca/kit/mcp"

	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/words"
)

// instructions tell an assistant when to use the tools. A connector's
// context isn't read by itself, as a project's files are, so they insist.
const instructions = `Cooking: recipes with every version kept and how each cook went, and what's in the kitchen.
- Call kitchen_context before you suggest, choose or adapt anything to eat, and before saving a recipe: it has tastes, limits, stock, equipment and how this house does things. Once a conversation is enough.
- What someone must never be given is a hard limit, whoever asks and wherever they are.
- A guest's tastes count only when they say that guest is coming. Then what they must never be given is as hard a limit as anyone's: say which of what you suggest was chosen around it. If a guest who is coming isn't in kitchen_context, ask what they don't eat, and offer to save it.
- To write one out for someone they'd send it to, read it with get_recipe and leave out the ratings, notes, cooks, source, its number and who made it. In the app, Send in the recipe's menu does it too.
- If they're cooking somewhere else, or say to ignore the kitchen, leave its stock and equipment out of it for this conversation, and don't save that. Tastes and limits still hold.
- Search the recipes before you make up a new one, and look at how past cooks went.
- Recipes go by number: "R4" is recipe 4. Ratings are stars, from 0.5 to 5 in halves.
- Recipes have icons for allergens and meats, from their ingredients. For someone who can't have some, search with leave_out. Tell them which recipes nobody has checked, and never that one is safe: traces, and what's inside a stock cube or a sauce, are on the packet.
- "We're out of miso" is update_kitchen with out: true. It doesn't change how often it's usually there. Then offer to put it on a shopping list, if there is one, they haven't asked for that, and get_lists doesn't show it still to do on a list.
- After a cook: log_cook what they say, on the version they made; then edit_recipe if they want it different next time.`

// tools are the section's, acting for one caller.
type tools struct {
	*Store
	c web.Caller
}

// Tools are what an assistant can do with the section.
func Tools(h *house.House, c web.Caller) []mcp.Tool {
	t := &tools{Store: &Store{House: h}, c: c}
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	num := func(d string) map[string]any { return map[string]any{"type": "integer", "description": d} }
	yes := func(d string) map[string]any { return map[string]any{"type": "boolean", "description": d} }
	enum := func(d string, of []string) map[string]any {
		return map[string]any{"type": "string", "enum": of, "description": d}
	}
	list := func(d string, items map[string]any) map[string]any {
		return map[string]any{"type": "array", "items": items, "description": d}
	}
	plain := map[string]any{"type": "string"}
	statuses := []string{}
	for _, s := range Statuses() {
		statuses = append(statuses, string(s))
	}
	recipe := map[string]any{
		"title":          plain,
		"status":         enum("queued: to make some day (the default for a new one); keeper; to_retry: worth another go; archived.", statuses),
		"source":         str("Its link, or where it came from in words."),
		"makes":          str(`How much: "4 servings", "4-6", "12 muffins".`),
		"active_minutes": num("Hands-on time."),
		"total_minutes":  num("Start to finish."),
		"ingredients": list("In the order they're used. The whole list.", mcp.Schema(map[string]any{
			"name":          str(`"garlic", without amount or preparation.`),
			"amount":        str(`"1½ cups", "2-3 cloves", "250 g", "to taste". A number and a unit scales and converts; anything else is kept as written.`),
			"note":          str(`"crushed", "at room temperature".`),
			"group":         str(`The part of the recipe it's for: "Sauce".`),
			"optional":      yes("The dish can do without it."),
			"fixed":         yes("Only for an amount that mustn't change when the recipe is halved or doubled, such as a pressure cooker's liquid. Without it, or why below, it scales."),
			"fixed_because": str("Why it's fixed."),
		}, "name")),
		"steps": list("One each, in order, without numbers. Give temperatures as 180 °C or 350 °F.", plain),
		"tips":  str("Anything worth knowing that isn't a step."),
		"tags": list("The whole list. Reuse the tags that recipes already have.", mcp.Schema(map[string]any{
			"kind": enum("", TagKinds()), "name": plain,
		}, "kind", "name")),
		"dish": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"vessel", "food", "colour"},
			"description": "How to draw it, as it looks when served. Always give one for a new recipe.",
			"properties": map[string]any{
				"vessel": enum("", Vessels), "food": enum("leaves: a salad; soup: anything liquid; pieces: chunks of something.", Foods), "colour": enum("The main one.", Colours),
				"toppings": map[string]any{"type": "array", "maxItems": MostToppings, "items": map[string]any{"type": "string", "enum": Toppings}},
			},
		},
	}
	recipe["contains"] = list("What's in it that someone may not eat, for a person to check in the app: always give it for a new recipe or new ingredients. Say too what's likely inside something bought. What a person has already checked stays.", mcp.Schema(map[string]any{
		"icon":    str(iconWords),
		"because": str(`The ingredient: "prawns", or "stock cube, read the packet".`),
	}, "icon", "because"))
	with := func(more map[string]any) map[string]any {
		all := map[string]any{}
		for _, m := range []map[string]any{recipe, more} {
			for k, v := range m {
				all[k] = v
			}
		}
		return all
	}
	id := num(`The recipe's number: 4 for "R4".`)
	person := str(`"me", someone's name, or "household" (the default) for everyone.`)
	thing := func(props map[string]any, required string) map[string]any {
		props["rename"] = str("Its new name.")
		props["remove"] = yes("Take it off the list for good.")
		return mcp.Schema(props, required)
	}

	return []mcp.Tool{
		{
			Name: "kitchen_context", Title: "Know the kitchen",
			Description: "What to know before suggesting or adapting anything to eat: what each person and each guest never eats, avoids and loves, what's in stock, the equipment, and how this house does things. Call it before any recipe suggestion.",
			InputSchema: mcp.Schema(nil),
			Call:        t.context,
		},
		{
			Name: "search_recipes", Title: "Search the recipes",
			Description: "Find saved recipes; with nothing given, all but the archived ones. One line each. What matches everything given comes back, those last cooked or changed first.",
			InputSchema: mcp.Schema(map[string]any{
				"text":             str("Words in the title, ingredients, tags or source."),
				"with":             list(`Ingredients it has, one each: "chicken".`, plain),
				"without":          list("Ingredients it doesn't have, or can do without.", plain),
				"leave_out":        list("Icons for what mustn't be in it, for allergies and diets: what's only suggested counts as in it. "+iconWords, plain),
				"tags":             list("Tags it has, all of them.", plain),
				"min_stars":        map[string]any{"type": "number", "description": "Rated this or more, from 0.5 to 5."},
				"status":           list("Any of these.", enum("", statuses)),
				"not_cooked_since": str("Not cooked on or after this date (YYYY, YYYY-MM or YYYY-MM-DD), or never."),
			}),
			Call: t.search,
		},
		{
			Name: "get_recipe", Title: "Read a recipe",
			Description: "A recipe in full: ingredients, steps, notes, and how each cook of it went.",
			InputSchema: mcp.Schema(map[string]any{"recipe": id, "version": num("An older version. The newest, if not given.")}, "recipe"),
			Call:        t.get,
		},
		{
			Name: "add_recipe", Title: "Save a new recipe",
			Description: "Save a recipe. Write it up yourself from the conversation or a page you've read, in the user's words where they gave them. One like it already there is refused: then edit that one, or say again.",
			InputSchema: mcp.Schema(with(map[string]any{
				"again": yes("Save it though one with this title or link exists, once the user says so."),
			}), "title", "ingredients", "steps"),
			Annotations: mcp.Writes(false, false, false),
			Call:        t.add,
		},
		{
			Name: "edit_recipe", Title: "Change a recipe",
			Description: "Change a recipe. Give only what changes: the rest stays. A change to its text saves a new version, and the old one is kept. " +
				"Lists (ingredients, steps, tags) and the dish are replaced whole, so read the recipe first and send them complete.",
			InputSchema: mcp.Schema(with(map[string]any{
				"recipe":  id,
				"version": num("The version you read and are changing. Needed for a change to the text; refused if someone has saved another since."),
				"reason":  str(`Why, in a line: "Version 1 was too mild".`),
			}), "recipe"),
			Annotations: mcp.Writes(false, true, false),
			Call:        t.edit,
		},
		{
			Name: "log_cook", Title: "Log a cook",
			Description: "Record that someone made a recipe, and how it went. A queued recipe becomes a keeper from 4 stars, or one to retry.",
			InputSchema: mcp.Schema(map[string]any{
				"recipe":  id,
				"version": num("The one they made. The newest, if not given."),
				"date":    str("YYYY-MM-DD, or YYYY-MM or YYYY if that's all they know. Today, if not given."),
				"stars":   map[string]any{"type": "number", "description": "The user's own rating, 0.5 to 5 in halves."},
				"others":  list("What other people thought.", mcp.Schema(map[string]any{"person": str("Their name."), "stars": map[string]any{"type": "number"}}, "person", "stars")),
				"by":      list(`Who cooked, by name; "me" if not given.`, plain),
				"changes": str("What they did differently from the recipe that day."),
				"notes":   str("How it went, in their words."),
			}, "recipe"),
			Annotations: mcp.Writes(false, true, false),
			Call:        t.log,
		},
		{
			Name: "add_note", Title: "Add a note to a recipe",
			Description: "Add a comment to a recipe that isn't about one cook of it.",
			InputSchema: mcp.Schema(map[string]any{"recipe": id, "text": plain}, "recipe", "text"),
			Annotations: mcp.Writes(false, false, false),
			Call:        t.note,
		},
		{
			Name: "update_kitchen", Title: "Update the kitchen",
			Description: "Add, change or remove stock, tastes, equipment and house notes, several at once, all in one step. Things go by name; give only what changes. " +
				"Don't use it for a kitchen that isn't this house's.",
			InputSchema: mcp.Schema(map[string]any{
				"stock": list("", thing(map[string]any{
					"name":     plain,
					"tier":     enum("How often it's there. Needed to add one.", Tiers),
					"category": str(`"Spices", "Freezer".`),
					"note":     plain,
					"out":      yes("true: there's none right now. false: there is again."),
				}, "name")),
				"tastes": list("", thing(map[string]any{
					"person":   person,
					"guest":    str("Instead of person: someone who visits, by name. One who's new is added."),
					"subject":  str(`"raw onion".`),
					"strength": enum("never: a hard limit, such as an allergy; avoid: unless they ask for it. Needed to add one.", Strengths),
					"note":     plain,
				}, "subject")),
				"guests": list("Only to rename or remove one, who goes with their tastes: tastes adds them.", thing(map[string]any{"name": plain}, "name")),
				"equipment": list("", thing(map[string]any{
					"name": plain,
					"have": yes("false: worth knowing they don't have it. Needed to add one."),
					"note": plain,
				}, "name")),
				"house_notes": list("How things are done here: batch sizes, lunch boxes, how to answer.", thing(map[string]any{
					"topic": plain,
					"text":  str("Everything about the topic: it replaces what was there."),
				}, "topic")),
			}),
			Annotations: mcp.Writes(true, true, false),
			Call:        t.updateKitchen,
		},
	}
}

func (t *tools) context(ctx context.Context, raw json.RawMessage) (string, error) {
	if err := mcp.DecodeArgs(raw, &struct{}{}); err != nil {
		return "", err
	}
	k, err := t.Kitchen(ctx)
	if err != nil {
		return "", err
	}
	return k.Text(), nil
}

// Text is the kitchen in as few words as say it all: it's read at the
// start of every conversation about food.
func (k Kitchen) Text() string {
	var b strings.Builder
	head := func(s string) {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(s + "\n")
	}
	for _, s := range []struct{ strength, title string }{
		{"never", "Never give them (hard limits)"}, {"avoid", "Avoid, unless they ask for it"}, {"loves", "Loves"},
	} {
		by := newGroups()
		for _, t := range k.Tastes {
			if t.Strength == s.strength {
				by.add(who(t), noted(t.Subject, t.Note))
			}
		}
		if len(by.order) > 0 {
			head(s.title)
			by.write(&b)
		}
	}
	if len(k.Guests) > 0 {
		head("Guests. Leave them out of it unless they're coming; then their never is a hard limit too")
		guestGroups(k.Guests, func(s string) string { return s }).write(&b)
	}
	if len(k.Stock) > 0 {
		head("In the kitchen. What isn't listed isn't there, but for fresh vegetables, fruit, meat and fish: ask about those")
		out := newGroups()
		for _, tier := range Tiers {
			by := newGroups()
			for _, i := range k.Stock {
				if i.Tier != tier {
					continue
				}
				if i.Out {
					out.add("Out of these right now", noted(i.Name, i.Note))
					continue
				}
				by.add(i.Category, noted(i.Name, i.Note))
			}
			if len(by.order) > 0 {
				b.WriteString(strings.ToUpper(tier[:1]) + tier[1:] + " there:\n")
				by.write(&b)
			}
		}
		out.write(&b)
	}
	if len(k.Equipment) > 0 {
		head("Equipment")
		by := newGroups()
		for _, e := range k.Equipment {
			if e.Have {
				by.add("They have", noted(e.Name, e.Note))
			} else {
				by.add("They don't have", noted(e.Name, e.Note))
			}
		}
		by.write(&b)
	}
	if len(k.Icons) > 0 {
		head("Icons of their own for what's in a recipe, besides the allergens and meats")
		for _, i := range k.Icons {
			fmt.Fprintf(&b, "- %s\n", noted(i.Name, strings.Join(i.Words, ", ")))
		}
	}
	if len(k.Notes) > 0 {
		head("How this house does things")
		for _, n := range k.Notes {
			fmt.Fprintf(&b, "- %s: %s\n", n.Topic, n.Text)
		}
	}
	if b.Len() == 0 {
		return "Nothing is written down about this kitchen yet. Ask what matters, and offer to save it with update_kitchen."
	}
	return b.String()
}

// guestGroups are the guests with what each never eats, avoids and loves,
// their words put as by says.
func guestGroups(all []Guest, by func(string) string) *groups {
	out := newGroups()
	for _, g := range all {
		if len(g.Tastes) == 0 {
			out.add(by(g.Name), "nothing written down")
		}
		for _, t := range g.Tastes {
			out.add(by(g.Name), t.Strength+" "+by(noted(t.Subject, t.Note)))
		}
	}
	return out
}

func who(t Taste) string {
	if t.User == 0 {
		return "Everyone"
	}
	return t.Who
}

func noted(s, note string) string {
	if note != "" {
		s += " (" + note + ")"
	}
	return s
}

// groups are lists by name, in the order they first came.
type groups struct {
	order []string
	items map[string][]string
}

func newGroups() *groups { return &groups{items: map[string][]string{}} }

func (g *groups) add(name, item string) {
	if _, ok := g.items[name]; !ok {
		g.order = append(g.order, name)
	}
	g.items[name] = append(g.items[name], item)
}

func (g *groups) write(b *strings.Builder) {
	for _, name := range g.order {
		b.WriteString("- ")
		if name != "" {
			b.WriteString(name + ": ")
		}
		b.WriteString(strings.Join(g.items[name], "; ") + "\n")
	}
}

// limits says again what nobody must be given, to end an answer with, in
// case the assistant hasn't read the kitchen's.
func (t *tools) limits(ctx context.Context) string {
	never, err := t.Never(ctx)
	if err != nil {
		return "\nWhat they must never be given couldn't be read: call kitchen_context before you suggest or adapt anything."
	}
	if len(never) == 0 {
		return ""
	}
	by := newGroups()
	for _, n := range never {
		by.add(who(n), noted(n.Subject, n.Note))
	}
	var parts []string
	for _, name := range by.order {
		parts = append(parts, name+": "+strings.Join(by.items[name], "; "))
	}
	return "\nNever give them: " + strings.Join(parts, ". ") + "."
}

func (t *tools) search(ctx context.Context, raw json.RawMessage) (string, error) {
	var in struct {
		Text      string
		With      []string
		Without   []string
		LeaveOut  []string `json:"leave_out"`
		Tags      []string
		MinStars  float64 `json:"min_stars"`
		Status    []Status
		NotCooked string `json:"not_cooked_since"`
	}
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	for _, s := range in.Status {
		if !slices.Contains(Statuses(), s) {
			return "", invalid("status", "error.choice")
		}
	}
	q := Query{Text: in.Text, With: in.With, Without: in.Without, Tags: in.Tags, Status: in.Status}
	var err error
	if in.MinStars != 0 {
		if q.Rating, err = FromStars(in.MinStars); err != nil {
			return "", err
		}
	}
	if q.LeaveOut, err = t.codes(ctx, in.LeaveOut); err != nil {
		return "", err
	}
	if q.NotSince, err = fuzzy.Parse(in.NotCooked); err != nil {
		return "", invalid("not_cooked_since", "cooking.error.date")
	}
	found, err := t.Find(ctx, q)
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "No recipes match." + t.limits(ctx), nil
	}
	var b strings.Builder
	if len(q.LeaveOut) > 0 { // checked ones first
		slices.SortStableFunc(found, func(a, b Summary) int { return yesFirst(a.Checked, b.Checked) })
	}
	for i, r := range found {
		if len(q.LeaveOut) > 0 && (i == 0 || r.Checked != found[i-1].Checked) {
			b.WriteString(map[bool]string{true: "What's in these, a person has checked:\n", false: "Not checked by anyone. It goes by their ingredients' names, so say so:\n"}[r.Checked])
		}
		parts := []string{fmt.Sprintf("R%d %s", r.ID, r.Title), statusText(r.Status)}
		if r.Cooks == 0 {
			parts = append(parts, "never cooked")
		} else {
			cooked := fmt.Sprintf("cooked %d×", r.Cooks)
			if r.LastCooked != "" {
				cooked += ", last " + string(r.LastCooked)
			}
			parts = append(parts, cooked)
		}
		if r.Rating > 0 {
			rated := fmt.Sprintf("★%.2g", r.Rating/2)
			if r.Rated != r.Version {
				rated += fmt.Sprintf(" for version %d, now at %d", r.Rated, r.Version)
			}
			parts = append(parts, rated)
		}
		if r.Total > 0 {
			parts = append(parts, fmt.Sprintf("%d min", r.Total))
		}
		if names := tagNames(r.Tags); names != "" {
			parts = append(parts, names)
		}
		b.WriteString(strings.Join(parts, " | ") + "\n")
	}
	return b.String() + t.limits(ctx), nil
}

// iconWords says how the tools name an icon.
var iconWords = "One of " + strings.Join(Icons, ", ") + ", or the name of one of the house's own, which kitchen_context lists."

// codes are the icons an assistant names.
func (t *tools) codes(ctx context.Context, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	own, _, err := t.OwnIcons(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range names {
		i, ok := iconSet{own: own}.named(name)
		if !ok {
			return nil, invalid("leave_out", "cooking.error.icon", name)
		}
		out = append(out, i.Code)
	}
	return out, nil
}

func yesFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// text says what's in a recipe, and whether a person has checked it.
func (c Contents) text() string {
	var all []string
	for _, i := range c.Has {
		s := cmp.Or(i.Name, i.Code)
		if i.From != "" {
			s += " (" + i.From + ")"
		}
		if !i.Sure {
			s += "?"
		}
		all = append(all, s)
	}
	s := strings.Join(all, ", ")
	switch {
	case c.Checked:
		return cmp.Or(s, "none of the allergens and meats there are icons for") + ". A person has checked."
	case s != "":
		return s + ". Nobody has checked those with a ?."
	}
	return ""
}

func statusText(s Status) string { return strings.ReplaceAll(string(s), "_", " ") }

func tagNames(tags []Tag) string {
	names := make([]string, len(tags))
	for i, t := range tags {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

func (t *tools) get(ctx context.Context, raw json.RawMessage) (string, error) {
	var in struct {
		Recipe  int64
		Version int
	}
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	r, err := t.Recipe(ctx, in.Recipe, in.Version)
	if err != nil {
		return "", err
	}
	return t.text(r) + t.limits(ctx), nil
}

// text is a recipe in full.
func (t *tools) text(r Recipe) string {
	var b strings.Builder
	v := r.Version
	fmt.Fprintf(&b, "R%d %s (%s)\n%s\n", r.ID, r.Title, statusText(r.Status), t.link(r.ID, r.Title))
	fmt.Fprintf(&b, "Version %d", v.Number)
	if v.Number != r.Current {
		fmt.Fprintf(&b, " (an old one: the newest is %d)", r.Current)
	}
	if v.Reason != "" {
		fmt.Fprintf(&b, ": %s", v.Reason)
	}
	b.WriteString("\n")
	for _, f := range []struct{ name, value string }{
		{"Makes", yieldText(v.Yield)}, {"Time", timeText(v.Content)}, {"Tags", tagsText(r.Tags)}, {"Dish", dishText(r.Dish)}, {"Source", r.Source},
	} {
		if f.value != "" {
			fmt.Fprintf(&b, "%s: %s\n", f.name, f.value)
		}
	}
	if s := r.Contents.text(); s != "" {
		fmt.Fprintf(&b, "In it: %s\n", s)
	}
	section := ""
	if len(v.Ingredients) > 0 {
		b.WriteString("\nIngredients\n")
	}
	for _, g := range v.Ingredients {
		if g.Section != section {
			section = g.Section
			b.WriteString(cmp.Or(section, "Not in a group") + ":\n")
		}
		b.WriteString("- " + ingredientText(g) + "\n")
	}
	if len(v.Steps) > 0 {
		b.WriteString("\nSteps\n")
	}
	for i, s := range v.Steps {
		fmt.Fprintf(&b, "%d. %s\n", i+1, s)
	}
	if v.Tips != "" {
		b.WriteString("\nTips\n" + v.Tips + "\n")
	}
	if len(r.Notes) > 0 {
		b.WriteString("\nNotes\n")
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "- %s%s: %s\n", n.At.In(t.House.Today().Location()).Format("2006-01-02"), comma(n.Who), n.Text)
	}
	if len(r.Cooks) > 0 {
		b.WriteString("\nCooks\n")
	}
	shots := r.Photos
	for _, c := range r.Cooks {
		b.WriteString("- " + cookText(c) + "\n")
		shots = append(shots, c.Photos...)
	}
	if len(shots) > 0 {
		b.WriteString("\nPhotos, for the user to open\n")
	}
	for _, p := range shots {
		b.WriteString("- " + t.c.URL + p.Page())
		if p.Caption != "" {
			b.WriteString(": " + p.Caption)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// tagsText and dishText have all that a change to either has to say.
func tagsText(tags []Tag) string {
	all := make([]string, len(tags))
	for i, t := range tags {
		all[i] = t.Name + " (" + t.Kind + ")"
	}
	return strings.Join(all, ", ")
}

func dishText(d Dish) string {
	if d.Vessel == "" {
		return ""
	}
	s := fmt.Sprintf("vessel %s, food %s, colour %s", d.Vessel, d.Food, d.Colour)
	if len(d.Toppings) > 0 {
		s += ", toppings " + strings.Join(d.Toppings, " and ")
	}
	return s
}

// comma is a name after a comma, if there's one.
func comma(who string) string {
	if who == "" {
		return ""
	}
	return ", " + who
}

func yieldText(y Yield) string {
	if y.Low == 0 {
		return ""
	}
	// As many decimals as can be typed.
	show := func(n float64) string { return strconv.FormatFloat(math.Round(n*1e6)/1e6, 'f', -1, 64) }
	n := show(y.Low)
	if y.High > 0 {
		n += "-" + show(y.High)
	}
	if y.Unit == "" {
		return n + " servings"
	}
	return n + " " + y.Unit
}

func timeText(c Content) string {
	var parts []string
	if c.Active > 0 {
		parts = append(parts, fmt.Sprintf("%d min active", c.Active))
	}
	if c.Total > 0 {
		parts = append(parts, fmt.Sprintf("%d min in all", c.Total))
	}
	return strings.Join(parts, ", ")
}

func ingredientText(g Ingredient) string {
	s := g.Name
	if g.Amount.Low > 0 {
		s = g.Amount.Text + " " + s
	} else if g.Amount.Text != "" {
		s += ", " + g.Amount.Text
	}
	if g.Note != "" {
		s += ", " + g.Note
	}
	if g.Optional {
		s += " (optional)"
	}
	if g.Fixed {
		s += " (don't scale"
		if g.WhyFixed != "" {
			s += ": " + g.WhyFixed
		}
		s += ")"
	}
	return s
}

func cookText(c Cook) string {
	s := string(c.On)
	if s == "" {
		s = "Some day"
	}
	s += fmt.Sprintf(", version %d", c.Version)
	var by []string
	for _, u := range c.By {
		by = append(by, u.Name)
	}
	if len(by) > 0 {
		s += ", by " + strings.Join(by, " and ")
	}
	var stars []string
	for _, r := range c.Ratings {
		stars = append(stars, strings.TrimSpace(starText(r.Score)+" "+r.Who))
	}
	if len(stars) > 0 {
		s += ": " + strings.Join(stars, ", ")
	}
	if c.Changes != "" {
		s += ". Changed that day: " + c.Changes
	}
	if c.Notes != "" {
		s += ". " + c.Notes
	}
	return s
}

func starText(s Score) string { return fmt.Sprintf("★%g", s.Stars()) }

// link is a recipe's page. Only the number matters in it.
func (t *tools) link(id int64, title string) string { return t.c.URL + Path(id, title) }

// Path is a recipe's address in the app. Only the number matters, so an
// old title in one still works. It's escaped as browsers do, so that it
// can be compared with a request's ("½" is a word).
func Path(id int64, title string) string {
	p := fmt.Sprintf("/cooking/r/%d", id)
	if name := slug(title); name != "" {
		p += "-" + url.PathEscape(name)
	}
	return p
}

// slug is a title as the end of an address, or a file's name: its words.
func slug(title string) string { return strings.Join(words.Of(title), "-") }

// recipeArgs is what add_recipe and edit_recipe can set; nil: not given.
type recipeArgs struct {
	detailArgs
	contentArgs
}

type detailArgs struct {
	Title  *string
	Status *Status
	Source *string
	Tags   *[]Tag
	Dish   *Dish
}

type contentArgs struct {
	Makes       *string
	Active      *int `json:"active_minutes"`
	Total       *int `json:"total_minutes"`
	Ingredients *[]struct {
		Name, Amount, Note, Group string
		Optional, Fixed           bool
		FixedBecause              string `json:"fixed_because"`
	}
	Steps *[]string
	Tips  *string
}

// onto puts what was given over d and c.
func (in recipeArgs) onto(d *Details, c *Content) error {
	in.detailArgs.onto(d)
	return in.contentArgs.onto(c)
}

func (in detailArgs) onto(d *Details) {
	set(&d.Title, in.Title)
	set(&d.Status, in.Status)
	set(&d.Source, in.Source)
	set(&d.Tags, in.Tags)
	set(&d.Dish, in.Dish)
}

func (in contentArgs) onto(c *Content) error {
	set(&c.Active, in.Active)
	set(&c.Total, in.Total)
	set(&c.Steps, in.Steps)
	set(&c.Tips, in.Tips)
	if in.Makes != nil {
		var ok bool
		if c.Yield, ok = ParseYield(*in.Makes); !ok {
			return invalid("makes", "cooking.error.yield")
		}
	}
	if in.Ingredients != nil {
		c.Ingredients = nil
		for _, g := range *in.Ingredients {
			c.Ingredients = append(c.Ingredients, Ingredient{
				Section: g.Group, Name: g.Name, Amount: amount.Parse(g.Amount), Note: g.Note,
				Optional: g.Optional, Fixed: g.Fixed, WhyFixed: g.FixedBecause,
			})
		}
	}
	return nil
}

func set[T any](to *T, from *T) {
	if from != nil {
		*to = *from
	}
}

// servings are the words for them, which a Yield leaves out so that the
// interface can say it in its language.
var servings = []string{"serving", "portion", "people", "person", "racio", "racions", "persona", "racion", "raciones"}

// ParseYield reads "4", "4-6 servings" or "12 muffins". Nothing is no
// yield.
func ParseYield(s string) (y Yield, ok bool) {
	if s = line(s); s == "" {
		return Yield{}, true
	}
	n, unit := amount.CutNumber(s)
	if n.Low == 0 {
		return Yield{}, false
	}
	if slices.ContainsFunc(servings, func(w string) bool { return words.Named(w, words.Of(unit)) && len(words.Of(unit)) == 1 }) {
		unit = ""
	}
	return Yield{Low: n.Low, High: n.High, Unit: unit}, true
}

func (t *tools) add(ctx context.Context, raw json.RawMessage) (string, error) {
	var in struct {
		recipeArgs
		Again    bool
		Contains []Suggestion
	}
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	d, c := Details{Status: Queued}, Content{}
	if err := in.onto(&d, &c); err != nil {
		return "", err
	}
	saved, r, err := t.Store.add(ctx, t.c.By, d, c, func(Named) bool { return in.Again }, in.Contains)
	var dup *DuplicateError
	if errors.As(err, &dup) {
		return "", fmt.Errorf("not saved: there's already %s. Ask whether to change that one instead, or save this too with again: true", namedText(dup.Like))
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Saved R%d %s (%s) for %s, with %d ingredients and %d steps.\n%s\n", r.ID, r.Title, statusText(r.Status), t.c.Name,
		len(r.Version.Ingredients), len(r.Version.Steps), t.link(r.ID, r.Title)) +
		asWritten(r.Version.Ingredients) + t.done(saved.Action) + t.limits(ctx), nil
}

func namedText(rs []Named) string {
	var out []string
	for _, r := range rs {
		out = append(out, fmt.Sprintf("R%d %s", r.ID, r.Title))
	}
	return strings.Join(out, " and ")
}

// asWritten names the amounts that couldn't be read, so an assistant can
// send again one that should scale.
func asWritten(gs []Ingredient) string {
	out := unread(gs)
	if len(out) == 0 {
		return ""
	}
	return "Kept as written, so they don't scale: " + strings.Join(out, ", ") + ".\n"
}

func unread(gs []Ingredient) (out []string) {
	for _, g := range gs {
		if g.Amount.Text != "" && g.Amount.Low == 0 {
			out = append(out, fmt.Sprintf("%s (%q)", g.Name, g.Amount.Text))
		}
	}
	return out
}

// done names the action, which undoes what an answer says was done.
func (t *tools) done(action int64) string {
	return fmt.Sprintf("Action %d: undo_action takes it back.", action)
}

const unchanged = "Nothing changed: it was already so."

func (t *tools) edit(ctx context.Context, raw json.RawMessage) (string, error) {
	var in struct {
		recipeArgs
		Recipe   int64
		Version  int
		Reason   string
		Contains []Suggestion
	}
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	if in.Version == 0 && (in.Makes != nil || in.Active != nil || in.Total != nil || in.Ingredients != nil || in.Steps != nil || in.Tips != nil) {
		return "", errors.New("say which version you're changing: read the recipe with get_recipe first")
	}
	if err := in.onto(&Details{}, &Content{}); err != nil {
		return "", err
	}
	saved, was, r, err := t.Store.edit(ctx, t.c.By, in.Recipe, in.Version, in.Reason, in.recipeArgs.onto, in.Contains)
	if errors.Is(err, house.ErrChanged) {
		return "", fmt.Errorf("refused: R%d is at version %d now, not %d. Read it again with get_recipe, and make the change on that", in.Recipe, was.Current, in.Version)
	}
	if err != nil {
		return "", err
	}
	if saved.Action == 0 {
		return unchanged + t.limits(ctx), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Changed R%d %s for %s", r.ID, r.Title, t.c.Name)
	if saved.Version != was.Current {
		fmt.Fprintf(&b, ", now version %d", saved.Version)
	}
	fmt.Fprintf(&b, ".\n%s\n", t.link(r.ID, r.Title))
	b.WriteString(changesText(was, r))
	if in.Ingredients != nil {
		b.WriteString(asWritten(r.Version.Ingredients))
	}
	return b.String() + t.done(saved.Action) + t.limits(ctx), nil
}

// changesText lists what differs from was to now, a line each.
func changesText(was, now Recipe) string {
	var b strings.Builder
	line := func(what, from, to string) {
		if from == to {
			return
		}
		if from == "" {
			from = "nothing"
		}
		if to == "" {
			to = "nothing"
		}
		fmt.Fprintf(&b, "- %s: %s → %s\n", what, from, to)
	}
	line("title", was.Title, now.Title)
	line("status", statusText(was.Status), statusText(now.Status))
	line("source", was.Source, now.Source)
	line("tags", tagChange(was.Tags, now.Tags), tagChange(now.Tags, was.Tags))
	line("dish", was.Dish.text(), now.Dish.text())
	line("makes", yieldText(was.Version.Yield), yieldText(now.Version.Yield))
	line("time", timeText(was.Version.Content), timeText(now.Version.Content))
	c := Compare(was.Version.Content, now.Version.Content)
	for _, g := range c.Ingredients {
		switch {
		case g.From == nil:
			fmt.Fprintf(&b, "- new: %s\n", ingredientText(*g.To))
		case g.To == nil:
			fmt.Fprintf(&b, "- gone: %s\n", ingredientText(*g.From))
		default:
			if from, to := ingredientText(*g.From), ingredientText(*g.To); from != to {
				fmt.Fprintf(&b, "- %s → %s\n", from, to)
			}
			line(g.To.Name+", group", g.From.Section, g.To.Section)
		}
	}
	if c.Order {
		b.WriteString("- ingredients in another order\n")
	}
	if n := len(c.Steps); n > 0 {
		fmt.Fprintf(&b, "- steps changed: %d\n", n)
	}
	if c.Tips {
		b.WriteString("- tips\n")
	}
	return b.String()
}

// tagChange names tags, with the kind of each that other has as another
// kind.
func tagChange(tags, other []Tag) string {
	names := make([]string, len(tags))
	for i, t := range tags {
		names[i] = t.Name
		if slices.ContainsFunc(other, func(o Tag) bool { return o.Name == t.Name && o.Kind != t.Kind }) {
			names[i] += " (" + t.Kind + ")"
		}
	}
	return strings.Join(names, ", ")
}

func (d Dish) text() string {
	return strings.Join(append([]string{d.Colour, d.Food, d.Vessel}, d.Toppings...), " ")
}

func (t *tools) log(ctx context.Context, raw json.RawMessage) (string, error) {
	var in struct {
		Recipe  int64
		Version int
		Date    string
		Stars   *float64
		Others  []struct {
			Person string
			Stars  float64
		}
		By             []string
		Changes, Notes string
	}
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	l := CookLog{Version: in.Version, Changes: in.Changes, Notes: in.Notes}
	var err error
	if l.On, err = fuzzy.Parse(in.Date); err != nil {
		return "", invalid("date", "cooking.error.date")
	}
	if l.On == "" {
		now := t.House.Today()
		l.On, l.before = fuzzy.DayOf(now), fuzzy.DayOf(now.Add(-retry))
	}
	if len(in.By) == 0 {
		in.By = []string{"me"}
	}
	for _, name := range in.By {
		u, err := t.person(ctx, name)
		if err != nil {
			return "", err
		}
		l.By = append(l.By, u.ID)
	}
	if in.Stars != nil {
		s, err := FromStars(*in.Stars)
		if err != nil {
			return "", err
		}
		l.Ratings = append(l.Ratings, Rating{User: t.c.By.User, Score: s})
	}
	for _, o := range in.Others {
		u, err := t.person(ctx, o.Person)
		if err != nil {
			return "", err
		}
		s, err := FromStars(o.Stars)
		if err != nil {
			return "", err
		}
		l.Ratings = append(l.Ratings, Rating{User: u.ID, Score: s})
	}
	// The same call again, by a client that didn't hear the answer, isn't
	// a second cook.
	did, err := t.logCook(ctx, t.c.By, in.Recipe, l, true)
	if err != nil {
		return "", err
	}
	if did.action == 0 {
		return fmt.Sprintf("That cook of R%d %s is already there: %s.\nThis call changed nothing. To change that cook, such as its stars, they open %s",
			did.was.ID, did.was.Title, cookText(did.cook), t.c.URL+cookURL(did.cook.ID)) + t.limits(ctx), nil
	}
	return fmt.Sprintf("Logged a cook of R%d %s for %s: %s\n%s\n", did.now.ID, did.now.Title, t.c.Name, cookText(did.cook), t.link(did.now.ID, did.now.Title)) +
		changesText(did.was, did.now) + t.done(did.action) + t.limits(ctx), nil
}

// by reports whether these are the ones who cooked it.
func (c Cook) by(users []int64) bool {
	return !slices.ContainsFunc(c.By, func(u house.User) bool { return !slices.Contains(users, u.ID) }) &&
		!slices.ContainsFunc(users, func(id int64) bool {
			return !slices.ContainsFunc(c.By, func(u house.User) bool { return u.ID == id })
		})
}

// person finds someone by name. "me" is who the tools act for, whatever
// anyone is called.
func (t *tools) person(ctx context.Context, name string) (house.User, error) {
	users, err := t.House.Users(ctx)
	if err != nil {
		return house.User{}, err
	}
	if strings.EqualFold(line(name), "me") {
		if i := slices.IndexFunc(users, func(u house.User) bool { return u.ID == t.c.By.User }); i >= 0 {
			return users[i], nil
		}
	}
	return called(users, name)
}

// called finds the one of users with name, or the one with that first
// name.
func called(users []house.User, name string) (house.User, error) {
	if len(users) == 0 {
		return house.User{}, fmt.Errorf("%s has to open the app once first: nobody has yet", line(name))
	}
	var names []string
	var full, first []house.User
	for _, u := range users {
		if words.Key(name) == words.Key(u.Name) {
			full = append(full, u)
		}
		if f, _, _ := strings.Cut(u.Name, " "); words.Key(name) == words.Key(f) {
			first = append(first, u)
		}
		names = append(names, u.Name)
	}
	if len(full) == 0 {
		full = first
	}
	switch len(full) {
	case 0:
		return house.User{}, fmt.Errorf("nobody here is called %q: there's %s", name, strings.Join(names, " and "))
	case 1:
		return full[0], nil
	}
	return house.User{}, fmt.Errorf("more than one person here is called %q: there's %s", name, strings.Join(names, " and "))
}

func (t *tools) note(ctx context.Context, raw json.RawMessage) (string, error) {
	var in struct {
		Recipe int64
		Text   string
	}
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	action, err := t.AddNote(ctx, t.c.By, in.Recipe, in.Text)
	if err != nil {
		return "", err
	}
	return web.Saved(ctx, action, func(ctx context.Context) (string, error) {
		name, err := title(ctx, t.House.DB, in.Recipe)
		return fmt.Sprintf("Added %s's note to R%d %s.\n%s\n%s", t.c.Name, in.Recipe, name, t.link(in.Recipe, name), t.done(action)), err
	}) + t.limits(ctx), nil
}

// kitchenArgs are update_kitchen's.
type kitchenArgs struct {
	Stock []struct {
		Name, Tier, Rename string
		Category, Note     *string
		Out                *bool
		Remove             bool
	}
	Tastes []struct {
		Person, Guest, Subject, Strength, Rename string
		Note                                     *string
		Remove                                   bool
	}
	Guests []struct {
		Name, Rename string
		Remove       bool
	}
	Equipment []struct {
		Name, Rename string
		Have         *bool
		Note         *string
		Remove       bool
	}
	HouseNotes []struct {
		Topic, Text, Rename string
		Remove              bool
	} `json:"house_notes"`
}

// changes are what the arguments ask for; person finds who a taste is of.
func (in kitchenArgs) changes(person func(name string) (house.User, error)) ([]KitchenChange, error) {
	var changes []KitchenChange
	for _, c := range in.Stock {
		if c.Remove {
			changes = append(changes, RemoveStock{c.Name})
			continue
		}
		changes = append(changes, SetStock{Name: c.Name, Tier: c.Tier, Rename: c.Rename, Category: c.Category, Note: c.Note, Out: c.Out})
	}
	for _, c := range in.Tastes {
		var user int64
		guest := line(c.Guest)
		if guest != "" && line(c.Person) != "" {
			return nil, fmt.Errorf("the taste %q is a person's or a guest's: give one of the two", c.Subject)
		}
		if p := line(c.Person); p != "" && !strings.EqualFold(p, "household") {
			u, err := person(p)
			if err != nil {
				return nil, err
			}
			user = u.ID
		}
		if c.Remove {
			changes = append(changes, RemoveTaste{User: user, Guest: guest, Subject: c.Subject})
			continue
		}
		changes = append(changes, SetTaste{User: user, Guest: guest, Subject: c.Subject, Strength: c.Strength, Rename: c.Rename, Note: c.Note})
	}
	for _, c := range in.Guests {
		if c.Remove {
			changes = append(changes, RemoveGuest{c.Name})
			continue
		}
		changes = append(changes, SetGuest{Name: c.Name, Rename: c.Rename})
	}
	for _, c := range in.Equipment {
		if c.Remove {
			changes = append(changes, RemoveEquipment{c.Name})
			continue
		}
		changes = append(changes, SetEquipment{Name: c.Name, Rename: c.Rename, Have: c.Have, Note: c.Note})
	}
	for _, c := range in.HouseNotes {
		if c.Remove {
			changes = append(changes, RemoveHouseNote{c.Topic})
			continue
		}
		changes = append(changes, SetHouseNote{Topic: c.Topic, Rename: c.Rename, Text: c.Text})
	}
	return changes, nil
}

func (t *tools) updateKitchen(ctx context.Context, raw json.RawMessage) (string, error) {
	var in kitchenArgs
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	changes, err := in.changes(func(name string) (house.User, error) { return t.person(ctx, name) })
	if err != nil {
		return "", err
	}
	if len(changes) == 0 {
		return "", errors.New("nothing to change: give stock, tastes, guests, equipment or house_notes")
	}
	did, action, err := t.UpdateKitchen(ctx, t.c.By, changes...)
	var u *UnknownError
	if errors.As(err, &u) {
		return "", errors.New("nothing was changed: " + u.explain())
	}
	if err != nil {
		return "", err
	}
	if action == 0 {
		return unchanged, nil
	}
	lines := make([]string, len(did))
	for i, d := range did {
		lines[i] = d.text()
	}
	return strings.Join(lines, "; ") + ". For " + t.c.Name + ". " + t.done(action), nil
}

// explain says what to do about it.
func (e *UnknownError) explain() string {
	msg := fmt.Sprintf("%q isn't on the list. ", e.Name)
	if len(e.Like) > 0 {
		return msg + "Did they mean " + strings.Join(e.Like, " or ") + "?"
	}
	return msg + "To add it, say its tier or strength, or for equipment, that they have it"
}

// text says a change in a few words: "gochujang: always to sometimes".
func (d Changed) text() string {
	var parts []string
	switch _, did, _ := strings.Cut(d.Kind, "."); did {
	case "":
		parts = append(parts, "as it was")
	case "add":
		parts = append(parts, "added")
	case "remove":
		parts = append(parts, "removed")
	case "edit":
		if d.From == "" {
			parts = append(parts, "changed")
		}
	}
	if d.Was != "" {
		parts = append(parts, fmt.Sprintf("once %q", d.Was))
	}
	switch {
	case d.From != "":
		parts = append(parts, d.From+" to "+d.To)
	case d.To != "":
		parts = append(parts, d.To)
	}
	switch {
	case d.Kind == "stock.out" || d.Out:
		parts = append(parts, "out right now")
	case d.Kind == "stock.back":
		parts = append(parts, "there again")
	}
	what := strings.Join(parts, ", ")
	if len(d.Like) > 0 {
		what += " (there's also " + strings.Join(d.Like, " and ") + ")"
	}
	if d.Who != "" {
		return d.Name + " (" + d.Who + "): " + what
	}
	return d.Name + ": " + what
}
