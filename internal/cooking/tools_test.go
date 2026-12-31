package cooking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
)

// assistant calls the tools as Alex's, through a connection (1), or as
// another caller's.
type assistant struct {
	*testing.T
	s *Store
	c web.Caller
}

func newAssistant(t *testing.T) *assistant {
	t.Helper()
	s := newStore(t)
	if _, err := s.House.DB.Exec(`INSERT INTO oauth_clients VALUES ('c', 'Claude', '[]', '2026-01-01T00:00:00Z');
		INSERT INTO oauth_grants (id, user_id, client_id, scope, resource, created_at, expires_at) VALUES
			(1, 1, 'c', 's', 'r', '2026-01-01T00:00:00Z', '9999-12-31T23:59:59Z')`); err != nil {
		t.Fatal(err)
	}
	return &assistant{t, s, web.Caller{By: house.By{User: 1, Grant: 1}, Name: "Alex", URL: "https://niuet.example.ts.net"}}
}

func (a *assistant) try(tool, args string) (string, error) {
	a.Helper()
	for _, t := range Tools(a.s.House, a.c) {
		if t.Name == tool {
			return t.Call(a.Context(), json.RawMessage(args))
		}
	}
	a.Fatalf("no tool %s", tool)
	return "", nil
}

func (a *assistant) call(tool, args string) string {
	a.Helper()
	out, err := a.try(tool, args)
	if err != nil {
		a.Fatalf("%s %s: %v", tool, args, err)
	}
	return out
}

func (a *assistant) says(tool, args, want string) {
	a.Helper()
	if got := a.call(tool, args); got != want {
		a.Errorf("%s %s:\n%s\nwant:\n%s", tool, args, got, want)
	}
}

func (a *assistant) refuses(tool, args, why string) {
	a.Helper()
	out, err := a.try(tool, args)
	var v *house.ValidationError
	if errors.As(err, &v) {
		err = errors.New(v.Field + " " + v.Msg)
	}
	if err == nil || out != "" || !strings.Contains(err.Error(), why) {
		a.Errorf("%s %s: %q, %v; want %q", tool, args, out, err, why)
	}
}

const addStew = `{"title": "Lentil stew", "source": "https://example.com/stew", "makes": "4-6 servings", "active_minutes": 20, "total_minutes": 75,
	"ingredients": [
		{"name": "lentils", "amount": "300 g"},
		{"name": "water", "amount": "1½ cups", "fixed_because": "the pot needs it"},
		{"group": "Sofrito", "name": "onion", "amount": "1-2", "note": "chopped"},
		{"group": "Sofrito", "name": "salt", "amount": "to taste", "optional": true}],
	"steps": ["Fry the onion.", "Add the rest."], "tips": "Better the next day.",
	"tags": [{"kind": "meal", "name": "Dinner"}, {"kind": "cuisine", "name": "Catalan"}],
	"dish": {"vessel": "bowl", "food": "soup", "colour": "brown", "toppings": ["carrot"]}}`

func TestToolSchemas(t *testing.T) {
	for _, tool := range Tools(nil, web.Caller{}) {
		if tool.Title == "" || tool.Description == "" || tool.InputSchema["additionalProperties"] != false {
			t.Errorf("%s: %+v", tool.Name, tool)
		}
		if _, err := json.Marshal(tool.InputSchema); err != nil {
			t.Errorf("%s: %v", tool.Name, err)
		}
		reads := slices.Contains([]string{"kitchen_context", "search_recipes", "get_recipe"}, tool.Name)
		if reads != (tool.Annotations == nil) {
			t.Errorf("%s: annotations %v", tool.Name, tool.Annotations)
		}
		if _, err := tool.Call(t.Context(), json.RawMessage(`{"nope": 1}`)); err == nil {
			t.Errorf("%s takes anything", tool.Name)
		}
	}
}

func TestRecipeTools(t *testing.T) {
	a := newAssistant(t)
	a.says("search_recipes", `{}`, "No recipes match.")
	a.says("add_recipe", addStew, `Saved R1 Lentil stew (queued) for Alex, with 4 ingredients and 2 steps.
https://niuet.example.ts.net/cooking/r/1-lentil-stew
Kept as written, so they don't scale: salt ("to taste").
Action 1: undo_action takes it back.`)
	a.says("search_recipes", `{}`, "R1 Lentil stew | queued | never cooked | 75 min | Dinner, Catalan\n")
	a.says("get_recipe", `{"recipe": 1}`, `R1 Lentil stew (queued)
https://niuet.example.ts.net/cooking/r/1-lentil-stew
Version 1
Makes: 4-6 servings
Time: 20 min active, 75 min in all
Tags: Dinner (meal), Catalan (cuisine)
Dish: vessel bowl, food soup, colour brown, toppings carrot
Source: https://example.com/stew

Ingredients
- 300 g lentils
- 1½ cups water (don't scale: the pot needs it)
Sofrito:
- 1-2 onion, chopped
- salt, to taste (optional)

Steps
1. Fry the onion.
2. Add the rest.

Tips
Better the next day.
`)

	a.refuses("add_recipe", strings.Replace(addStew, `"title": "Lentil stew"`, `"title": "Stew"`, 1), "there's already R1 Lentil stew")
	if out := a.call("add_recipe", strings.Replace(addStew, `{`, `{"again": true, `, 1)); !strings.Contains(out, "R2 Lentil stew") {
		t.Error(out)
	}
	a.refuses("add_recipe", addStew, "there's already R1 Lentil stew and R2 Lentil stew")
	a.refuses("add_recipe", `{"title": "x", "makes": "some", "ingredients": [], "steps": []}`, "makes cooking.error.yield")
	a.refuses("add_recipe", `{"title": "", "ingredients": [], "steps": []}`, "title cooking.error.title")
	if out := a.call("add_recipe", `{"title": "Bread", "status": "keeper", "ingredients": [{"name": "flour", "amount": "3 cups"}], "steps": []}`); out != `Saved R3 Bread (keeper) for Alex, with 1 ingredients and 0 steps.
https://niuet.example.ts.net/cooking/r/3-bread
Action 3: undo_action takes it back.` {
		t.Error(out)
	}
}

// What a recipe doesn't have isn't mentioned.
func TestRecipeWithLittle(t *testing.T) {
	a := newAssistant(t)
	a.call("add_recipe", `{"title": "Toast"}`)
	a.says("search_recipes", `{}`, "R1 Toast | queued | never cooked\n")
	a.says("get_recipe", `{"recipe": 1}`, "R1 Toast (queued)\nhttps://niuet.example.ts.net/cooking/r/1-toast\nVersion 1\n")
	if s := cookText(Cook{Version: 2}); s != "Some day, version 2" {
		t.Error(s)
	}
}

// An amount that's always the same can be sent back without saying why, and
// a note is from the day it is in the house.
func TestRecipeSentBack(t *testing.T) {
	a := newAssistant(t)
	a.call("add_recipe", `{"title": "Rice", "ingredients": [{"name": "water", "amount": "1 cup", "fixed": true}], "steps": []}`)
	if out := a.call("edit_recipe", `{"recipe": 1, "version": 1, "ingredients": [{"name": "water", "amount": "1 cup", "fixed": true}]}`); !strings.HasPrefix(out, "Nothing changed") {
		t.Error(out)
	}
	if _, err := a.s.AddNote(t.Context(), alex, 1, "Rinse it"); err != nil {
		t.Fatal(err)
	}
	h, today := a.s.House, a.s.House.Today()
	h.Now = func() time.Time { return today.In(time.FixedZone("", 14*60*60)) }
	if out, want := a.call("get_recipe", `{"recipe": 1}`), "- "+h.Now().Format("2006-01-02")+", Alex: Rinse it"; !strings.Contains(out, "- 1 cup water (don't scale)\n") || !strings.Contains(out, want) {
		t.Errorf("%s\nwant %s", out, want)
	}
}

func TestEditRecipeTool(t *testing.T) {
	a := newAssistant(t)
	a.call("add_recipe", addStew)
	a.says("edit_recipe", `{"recipe": 1, "version": 1, "reason": "Too thin", "title": "Thick lentil stew", "makes": "5", "total_minutes": 80, "tips": "",
		"ingredients": [
			{"name": "lentils", "amount": "400 g"},
			{"name": "water", "amount": "1½ cups", "fixed_because": "the pot needs it"},
			{"group": "Base", "name": "onion", "amount": "1-2", "note": "chopped"},
			{"name": "bay leaf"}],
		"steps": ["Fry the onion.", "Add the rest.", "Wait."], "tags": [], "dish": {"vessel": "pan", "food": "soup", "colour": "brown"}}`,
		`Changed R1 Thick lentil stew for Alex, now version 2.
https://niuet.example.ts.net/cooking/r/1-thick-lentil-stew
- title: Lentil stew → Thick lentil stew
- tags: Dinner, Catalan → nothing
- dish: brown soup bowl carrot → brown soup pan
- makes: 4-6 servings → 5 servings
- time: 20 min active, 75 min in all → 20 min active, 80 min in all
- 300 g lentils → 400 g lentils
- onion, group: Sofrito → Base
- new: bay leaf
- gone: salt, to taste (optional)
- steps changed: 1
- tips
Action 2: undo_action takes it back.`)
	if out := a.call("get_recipe", `{"recipe": 1}`); !strings.Contains(out, "\nVersion 2: Too thin\n") || strings.Contains(out, "Tips") || strings.Contains(out, "Tags") {
		t.Error(out)
	}
	if out := a.call("get_recipe", `{"recipe": 1, "version": 1}`); !strings.Contains(out, "\nVersion 1 (an old one: the newest is 2)\n") || !strings.Contains(out, "300 g lentils") {
		t.Error(out)
	}
	a.says("edit_recipe", `{"recipe": 1, "status": "archived"}`, `Changed R1 Thick lentil stew for Alex.
https://niuet.example.ts.net/cooking/r/1-thick-lentil-stew
- status: queued → archived
Action 3: undo_action takes it back.`)
	a.says("edit_recipe", `{"recipe": 1, "version": 2, "tips": ""}`, unchanged)
	if out := a.call("edit_recipe", `{"recipe": 1, "version": 2, "ingredients": [{"name": "salt", "amount": "some"}]}`); !strings.Contains(out, `salt ("some")`) {
		t.Error(out)
	}

	a.refuses("edit_recipe", `{"recipe": 1, "version": 1, "tips": "Mine"}`, "R1 is at version 3 now, not 1")
	for _, field := range []string{`"makes": "4"`, `"active_minutes": 1`, `"total_minutes": 1`, `"ingredients": []`, `"steps": []`, `"tips": ""`} {
		a.refuses("edit_recipe", `{"recipe": 1, `+field+`}`, "say which version you're changing")
	}
	a.refuses("edit_recipe", `{"recipe": 9}`, "not found")
	a.refuses("edit_recipe", `{"recipe": 1, "version": 3, "makes": "lots"}`, "makes cooking.error.yield")
	a.refuses("edit_recipe", `{"recipe": 1, "status": "burnt"}`, "status error.choice")
	a.refuses("get_recipe", `{"recipe": 9}`, "not found")
}

// The same call sent again before the first is through logs one cook.
func TestLogCookToolAtOnce(t *testing.T) {
	a := newAssistant(t)
	a.call("add_recipe", addStew)
	var wg sync.WaitGroup
	var logged atomic.Int32
	for range 8 {
		wg.Go(func() {
			if out, err := a.try("log_cook", `{"recipe": 1, "date": "2025-06-01"}`); err != nil {
				t.Error(err)
			} else if strings.HasPrefix(out, "Logged") {
				logged.Add(1)
			}
		})
	}
	if wg.Wait(); logged.Load() != 1 {
		t.Errorf("sent at once, it's logged %d times", logged.Load())
	}
	if out := a.call("log_cook", `{"recipe": 1, "date": "2025-06-01", "notes": "Again"}`); !strings.HasPrefix(out, "Logged") {
		t.Errorf("one with other notes: %s", out)
	}
}

// An answer has what its own call changed, not what another did meanwhile.
func TestAnswerIsOwn(t *testing.T) {
	a := newAssistant(t)
	a.call("add_recipe", addStew)
	var wg sync.WaitGroup
	for _, field := range []string{"source", "title"} {
		wg.Go(func() {
			for i := range 40 {
				out, err := a.try("edit_recipe", fmt.Sprintf(`{"recipe": 1, %q: "%s %d"}`, field, field, i))
				if err != nil || strings.Count(out, "\n- ") != 1 || !strings.Contains(out, "\n- "+field+": ") {
					t.Errorf("a new %s: %s (%v)", field, out, err)
				}
			}
		})
	}
	wg.Wait()
}

// A call that gives no day is the same one again just after midnight too.
func TestLogCookToolAtMidnight(t *testing.T) {
	const undated, first, second = `{"recipe": 1}`, `{"recipe": 1, "date": "2026-03-01"}`, `{"recipe": 1, "date": "2026-03-02"}`
	for _, tc := range []struct {
		first, then string
		after       time.Duration
		again       bool
	}{
		{undated, undated, 10 * time.Minute, true},
		{undated, undated, 11 * time.Minute, false},
		{undated, second, 10 * time.Minute, false},
		{first, first, 24 * time.Hour, true},
		{undated, undated, 24 * time.Hour, false},
	} {
		a := newAssistant(t)
		a.call("add_recipe", addStew)
		now := time.Date(2026, 3, 1, 23, 55, 0, 0, time.UTC)
		a.s.House.Now = func() time.Time { return now }
		a.call("log_cook", tc.first)
		now = now.Add(tc.after)
		out := a.call("log_cook", tc.then)
		if again := strings.Contains(out, "is already there: 2026-03-01"); again != tc.again {
			t.Errorf("%s, and %s %v later: %s", tc.first, tc.then, tc.after, out)
		}
	}
}

func TestLogCookTool(t *testing.T) {
	a := newAssistant(t)
	a.call("add_recipe", addStew)
	a.says("log_cook", `{"recipe": 1, "date": "2026-02-10", "stars": 4.5, "others": [{"person": "sam", "stars": 3.5}], "by": ["Sam", "me"], "changes": "Less salt", "notes": "Lovely"}`,
		`Logged a cook of R1 Lentil stew for Alex: 2026-02-10, version 1, by Alex and Sam: ★4.5 Alex, ★3.5 Sam. Changed that day: Less salt. Lovely
https://niuet.example.ts.net/cooking/r/1-lentil-stew
- status: queued → keeper
Action 2: undo_action takes it back.`)
	for _, version := range []string{`"version": 1, `, ""} {
		a.says("log_cook", `{"recipe": 1, `+version+`"date": "2026-02-10", "by": ["me", "Sam", "Alex"], "changes": "Less salt", "notes": "Lovely"}`,
			"That cook of R1 Lentil stew is already there: 2026-02-10, version 1, by Alex and Sam: ★4.5 Alex, ★3.5 Sam. Changed that day: Less salt. Lovely.\nThis call changed nothing. To change that cook, such as its stars, they open https://niuet.example.ts.net/cooking/cooks/1")
	}
	a.s.House.Now = func() time.Time { return time.Date(2026, 2, 20, 23, 0, 0, 0, time.UTC) }
	if out := a.call("log_cook", `{"recipe": 1}`); !strings.Contains(out, "for Alex: 2026-02-20, version 1, by Alex\n") || strings.Contains(out, "status") {
		t.Error(out)
	}
	if out := a.call("log_cook", `{"recipe": 1, "stars": 3}`); !strings.Contains(out, "is already there: 2026-02-20, version 1, by Alex.\n") {
		t.Error(out)
	}
	// The same day by one of the two is another cook, and so is one by both
	// when it was one's.
	for _, cook := range []string{
		`"date": "2026-02-10", "by": ["Sam"], "changes": "Less salt", "notes": "Lovely"`,
		`"date": "2026-02-10", "by": ["me"], "changes": "Less salt", "notes": "Lovely"`,
		`"by": ["me", "Sam"]`,
	} {
		out := a.call("log_cook", `{"recipe": 1, `+cook+`}`)
		_, action, _ := strings.Cut(out, "\nAction ")
		number, _, ok := strings.Cut(action, ":")
		if !ok {
			t.Fatal(out)
		}
		id, _ := strconv.ParseInt(number, 10, 64)
		if _, err := a.s.House.Undo(t.Context(), a.c.By, id); err != nil {
			t.Fatal(err)
		}
	}
	// Two in one month aren't one told twice, unless it's told again at once.
	now := time.Date(2026, 2, 20, 23, 0, 0, 0, time.UTC)
	a.s.House.Now = func() time.Time { return now }
	for _, tc := range []struct {
		after time.Duration
		again bool
	}{{0, false}, {10 * time.Minute, true}, {time.Second, false}, {time.Minute, true}} {
		now = now.Add(tc.after)
		out := a.call("log_cook", `{"recipe": 1, "date": "2025-01"}`)
		if again := strings.Contains(out, "is already there: 2025-01, version 1, by Alex.\n"); again != tc.again {
			t.Errorf("told again after %v: %s", tc.after, out)
		}
	}
	a.call("edit_recipe", `{"recipe": 1, "version": 1, "tips": "x"}`)
	a.call("add_note", `{"recipe": 1, "text": "Try it with rice"}`)
	if out := a.call("get_recipe", `{"recipe": 1}`); !strings.HasSuffix(out, `
Notes
- 2026-02-20, Alex: Try it with rice

Cooks
- 2026-02-20, version 1, by Alex
- 2026-02-10, version 1, by Alex and Sam: ★4.5 Alex, ★3.5 Sam. Changed that day: Less salt. Lovely
- 2025-01, version 1, by Alex
- 2025-01, version 1, by Alex
`) {
		t.Error(out)
	}
	a.says("search_recipes", `{"min_stars": 4}`, "R1 Lentil stew | keeper | cooked 4×, last 2026-02-20 | ★4 for version 1, now at 2 | 75 min | Dinner, Catalan\n")
	a.says("search_recipes", `{"min_stars": 4.5}`, "No recipes match.")
	a.says("search_recipes", `{"text": "lentil", "with": ["onion"], "without": ["beef"], "tags": ["dinner"], "status": ["keeper"], "not_cooked_since": "2026-03"}`,
		"R1 Lentil stew | keeper | cooked 4×, last 2026-02-20 | ★4 for version 1, now at 2 | 75 min | Dinner, Catalan\n")
	for _, none := range []string{`"text": "beef"`, `"with": ["beef"]`, `"without": ["onion"]`, `"tags": ["lunch"]`, `"status": ["queued"]`, `"not_cooked_since": "2026-02"`} {
		a.says("search_recipes", `{`+none+`}`, "No recipes match.")
	}

	a.refuses("search_recipes", `{"status": ["to retry"]}`, "status error.choice")
	a.refuses("log_cook", `{"recipe": 1, "stars": 0}`, "rating cooking.error.rating")
	a.refuses("search_recipes", `{"min_stars": 9}`, "rating cooking.error.rating")
	a.refuses("search_recipes", `{"not_cooked_since": "May"}`, "not_cooked_since cooking.error.date")
	a.refuses("log_cook", `{"recipe": 1, "date": "May"}`, "date cooking.error.date")
	a.refuses("log_cook", `{"recipe": 1, "stars": 4.2}`, "rating cooking.error.rating")
	a.refuses("log_cook", `{"recipe": 1, "others": [{"person": "Sam", "stars": 0}]}`, "rating cooking.error.rating")
	a.refuses("log_cook", `{"recipe": 1, "others": [{"person": "Kim", "stars": 3}]}`, `nobody here is called "Kim": there's Alex and Sam`)
	a.refuses("log_cook", `{"recipe": 1, "by": ["Kim"]}`, "nobody here")
	a.refuses("log_cook", `{"recipe": 9}`, "not found")
	a.refuses("log_cook", `{"recipe": 1, "version": 7}`, "not found")
	a.refuses("add_note", `{"recipe": 9, "text": "x"}`, "not found")
}

func TestKitchenTools(t *testing.T) {
	a := newAssistant(t)
	a.says("kitchen_context", `{}`, "Nothing is written down about this kitchen yet. Ask what matters, and offer to save it with update_kitchen.")
	a.says("update_kitchen", `{
		"stock": [{"name": "Olive oil", "tier": "always"}, {"name": "Cumin", "tier": "always", "category": "Spices", "note": "ground"}, {"name": "Miso", "tier": "usually"}, {"name": "Red miso", "tier": "sometimes"}],
		"tastes": [{"person": "Sam", "subject": "Hazelnuts", "strength": "never", "note": "allergic"}, {"person": "me", "subject": "Liver", "strength": "never"}, {"person": "me", "subject": "Lamb", "strength": "avoid"}, {"subject": "Soup", "strength": "loves"}],
		"equipment": [{"name": "Wok", "have": true}, {"name": "Thermometer", "have": false, "note": "say what to look for"}],
		"house_notes": [{"topic": "Batches", "text": "Cook for four."}]}`,
		"Olive oil: added, always; Cumin: added, always; Miso: added, usually; Red miso: added, sometimes (there's also Miso); "+
			"Hazelnuts (Sam): added, never; Liver (Alex): added, never; Lamb (Alex): added, avoid; Soup (everyone): added, loves; Wok: added; Thermometer: added; Batches: added. "+
			"For Alex. Action 1: undo_action takes it back.")
	a.says("update_kitchen", `{"stock": [{"name": "miso", "out": true}]}`, "Miso: out right now. For Alex. Action 2: undo_action takes it back.")
	a.says("kitchen_context", `{}`, `Never give them (hard limits)
- Alex: Liver
- Sam: Hazelnuts (allergic)

Avoid, unless they ask for it
- Alex: Lamb

Loves
- Everyone: Soup

In the kitchen. What isn't listed isn't there, but for fresh vegetables, fruit, meat and fish: ask about those
Always there:
- Olive oil
- Spices: Cumin (ground)
Sometimes there:
- Red miso
- Out of these right now: Miso

Equipment
- They have: Wok
- They don't have: Thermometer (say what to look for)

How this house does things
- Batches: Cook for four.
`)
	// The hard limits come with every recipe, read or written.
	const never = "\nNever give them: Alex: Liver. Sam: Hazelnuts (allergic)."
	for _, tc := range [][2]string{
		{"search_recipes", `{}`}, {"add_recipe", addStew}, {"search_recipes", `{}`}, {"get_recipe", `{"recipe": 1}`}, {"edit_recipe", `{"recipe": 1, "status": "keeper"}`},
		{"log_cook", `{"recipe": 1}`}, {"add_note", `{"recipe": 1, "text": "x"}`},
	} {
		if out := a.call(tc[0], tc[1]); !strings.HasSuffix(out, never) {
			t.Errorf("%s: %s", tc[0], out)
		}
	}

	for args, want := range map[string]string{
		`{"stock": [{"name": "cumin", "tier": "sometimes"}]}`:                                                        "Cumin: always to sometimes.",
		`{"stock": [{"name": "Rice", "tier": "usually", "out": true}]}`:                                              "Rice: added, usually, out right now.",
		`{"stock": [{"name": "Red miso", "rename": "Dark miso", "note": "x"}]}`:                                      `Dark miso: changed, once "Red miso".`,
		`{"stock": [{"name": "olive oil", "remove": true}, {"name": "Miso", "out": false}]}`:                         "Olive oil: removed; Miso: there again.",
		`{"tastes": [{"person": "Household", "subject": "soup", "remove": true}]}`:                                   "Soup (everyone): removed.",
		`{"tastes": [{"person": "me", "subject": "lamb", "rename": "Mutton"}]}`:                                      `Mutton (Alex): changed, once "Lamb".`,
		`{"equipment": [{"name": "wok", "remove": true}, {"name": "Thermometer", "rename": "Probe", "have": true}]}`: `Wok: removed; Probe: changed, once "Thermometer".`,
		`{"house_notes": [{"topic": "batches", "rename": "Batch size"}, {"topic": "Lunch", "text": "Two boxes"}]}`:   `Batch size: changed, once "Batches"; Lunch: added.`,
	} {
		if out := a.call("update_kitchen", args); !strings.HasPrefix(out, want+" For Alex. Action ") {
			t.Errorf("%s: %s", args, out)
		}
	}
	a.call("update_kitchen", `{"house_notes": [{"topic": "Lunch", "remove": true}]}`)
	a.says("update_kitchen", `{"stock": [{"name": "Miso", "tier": "usually"}]}`, unchanged)
	if out := a.call("update_kitchen", `{"stock": [{"name": "Miso", "tier": "always", "out": true}]}`); !strings.HasPrefix(out, "Miso: usually to always, out right now. ") {
		t.Error(out)
	}
	if out := a.call("update_kitchen", `{"stock": [{"name": "Miso", "tier": "usually"}, {"name": "Miso", "tier": "usually"}, {"name": "Miso", "out": false}]}`); !strings.HasPrefix(out, "Miso: always to usually; Miso: as it was; Miso: there again. ") {
		t.Error(out)
	}
	a.refuses("update_kitchen", `{}`, "nothing to change")
	a.refuses("update_kitchen", `{"stock": [{"name": "white miso", "out": true}]}`, `"white miso" isn't on the list. Did they mean Miso?`)
	a.refuses("update_kitchen", `{"stock": [{"name": "tea", "out": true}]}`, `"tea" isn't on the list. To add it, say its tier or strength`)
	a.refuses("update_kitchen", `{"stock": [{"name": "tea", "tier": "never"}]}`, "tier error.choice")
	a.refuses("update_kitchen", `{"tastes": [{"person": "me", "guest": "Kim", "subject": "tea", "strength": "loves"}]}`, "give one of the two")
	a.refuses("update_kitchen", `{"tastes": [{"person": "Kim", "subject": "tea", "strength": "loves"}]}`, "nobody here")
}

func TestGuestTools(t *testing.T) {
	a := newAssistant(t)
	has := func(args, want string) {
		t.Helper()
		if out := a.call("update_kitchen", args); !strings.HasPrefix(out, want+" For Alex. Action ") {
			t.Errorf("%s: %s", args, out)
		}
	}
	has(`{"tastes": [{"guest": "Kim", "subject": "Nuts", "strength": "never", "note": "all of them"}, {"guest": "kim", "subject": "Figs", "strength": "loves"}], "guests": [{"name": "Jo"}]}`,
		"Nuts (Kim, a new guest): added, never; Figs (Kim, a guest): added, loves; Jo: added.")
	a.says("kitchen_context", `{}`, `Guests. Leave them out of it unless they're coming; then their never is a hard limit too
- Jo: nothing written down
- Kim: never Nuts (all of them); loves Figs
`)
	if out := a.call("search_recipes", `{}`); strings.Contains(out, "Nuts") {
		t.Errorf("a guest's limits when nobody visits: %s", out)
	}
	has(`{"guests": [{"name": "kim", "rename": "Kim Vila"}, {"name": "jo", "remove": true}]}`, `Kim Vila: changed, once "Kim"; Jo: removed.`)
	has(`{"tastes": [{"guest": "Kim Vila", "subject": "figs", "remove": true}, {"guest": "Kim", "subject": "Tea", "strength": "avoid"}]}`,
		"Figs (Kim Vila, a guest): removed; Tea (Kim, a new guest; there's also Kim Vila): added, avoid.")
	a.refuses("update_kitchen", `{"tastes": [{"guest": "Robin", "subject": "Tea", "remove": true}]}`, `"Robin" isn't on the list`)
	a.refuses("update_kitchen", `{"tastes": [{"guest": "Sam", "subject": "Tea", "strength": "avoid"}]}`, "lives_here")
}

func TestParseYield(t *testing.T) {
	for s, want := range map[string]Yield{
		"":               {},
		"4":              {Low: 4},
		"4 servings":     {Low: 4},
		"1 person":       {Low: 1},
		"4-6 people":     {Low: 4, High: 6},
		"6 racions":      {Low: 6},
		"12 muffins":     {Low: 12, Unit: "muffins"},
		"2 pots of jam":  {Low: 2, Unit: "pots of jam"},
		"1-2 cans":       {Low: 1, High: 2, Unit: "cans"},
		"2 big portions": {Low: 2, Unit: "big portions"},
		"1½ l stock":     {Low: 1.5, Unit: "l stock"},
		"a jar":          {Low: 1, Unit: "jar"},
		"2 T-bones":      {Low: 2, Unit: "T-bones"},
		"A pot of jam":   {Low: 1, Unit: "pot of jam"},
	} {
		if got, ok := ParseYield(s); !ok || got != want {
			t.Errorf("%q: %+v, %v", s, got, ok)
		}
	}
	if y, ok := ParseYield("a few"); ok {
		t.Errorf("%+v", y)
	}
	for want, y := range map[string]Yield{"12 muffins": {Low: 12, Unit: "muffins"}, "12500-20000 ml": {Low: 12500, High: 20000, Unit: "ml"}, "1.333333 servings": {Low: 4. / 3}, "4-4.001 servings": {Low: 4, High: 4.001}, "0.000001 servings": {Low: 0.000001}} {
		if s := yieldText(y); s != want {
			t.Errorf("%s, want %s", s, want)
		}
	}
}

func TestPath(t *testing.T) {
	for title, want := range map[string]string{"Pa amb tomàquet!": "/cooking/r/4-pa-amb-tomaquet", "!": "/cooking/r/4"} {
		if got := Path(4, title); got != want {
			t.Errorf("%s: %s", title, got)
		}
	}
}

// A name two people share isn't taken for either's.
func TestSharedFirstName(t *testing.T) {
	a := newAssistant(t)
	add(t, a.s, stew, stewText)
	if _, err := a.s.House.DB.Exec(`INSERT INTO users (auth_subject, display_name) VALUES ('roe@example.com', 'Kim Roe'), ('lee@example.com', 'Kim Lee')`); err != nil {
		t.Fatal(err)
	}
	a.refuses("log_cook", `{"recipe": 1, "by": ["kim"]}`, `more than one person here is called "kim": there's Alex and Sam and Kim Roe and Kim Lee`)
	if got := a.call("log_cook", `{"recipe": 1, "by": ["Kim Lee"]}`); !strings.Contains(got, "by Kim Lee") {
		t.Error(got)
	}
	if _, err := a.s.House.DB.Exec(`INSERT INTO users (auth_subject, display_name) VALUES ('kim@example.com', 'Kim')`); err != nil {
		t.Fatal(err)
	}
	if got := a.call("log_cook", `{"recipe": 1, "by": ["kim"], "notes": "x"}`); !strings.Contains(got, "by Kim:") && !strings.Contains(got, "by Kim.") {
		t.Error(got)
	}
	// A whole name two people have isn't enough either, and "me" is never
	// someone called that.
	if _, err := a.s.House.DB.Exec(`INSERT INTO users (auth_subject, display_name) VALUES ('lee2@example.com', 'Kim Lee');
		UPDATE users SET display_name = 'Me' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	a.refuses("log_cook", `{"recipe": 1, "by": ["Kim Lee"]}`, `more than one person here is called "Kim Lee"`)
	// Nor is one without letters any other such.
	if _, err := a.s.House.DB.Exec(`INSERT INTO users (auth_subject, display_name) VALUES ('lemon@example.com', '🍋')`); err != nil {
		t.Fatal(err)
	}
	a.refuses("log_cook", `{"recipe": 1, "by": ["🌶"]}`, `nobody here is called "🌶"`)
	a.c.By.User, a.c.By.Grant = 2, 0
	if got := a.call("log_cook", `{"recipe": 1, "by": ["me"], "notes": "y"}`); !strings.Contains(got, "by Sam") {
		t.Error(got)
	}
}

// Whatever changed is in the answer, also in what else did.
func TestChangesText(t *testing.T) {
	recipe := func(tags []Tag, gs ...Ingredient) Recipe {
		return Recipe{Details: Details{Tags: tags}, Version: Version{Content: Content{Ingredients: gs}}}
	}
	rice, oil := Ingredient{Name: "rice"}, Ingredient{Name: "oil", Section: "Sofrito", Amount: amount.Parse("1 tbsp")}
	more := Ingredient{Name: "oil", Section: "Base", Amount: amount.Parse("2 tbsp")}
	was := recipe([]Tag{{"cuisine", "Dinner"}, {"other", "Quick"}}, oil, rice)
	for want, now := range map[string]Recipe{
		"": was,
		"- tags: Dinner (cuisine), Quick → Dinner (meal), Quick\n":  recipe([]Tag{{"meal", "Dinner"}, {"other", "Quick"}}, oil, rice),
		"- tags: Dinner, Quick → Dinner\n":                          recipe([]Tag{{"cuisine", "Dinner"}}, oil, rice),
		"- 1 tbsp oil → 2 tbsp oil\n- oil, group: Sofrito → Base\n": recipe(was.Tags, more, rice),
		"- ingredients in another order\n":                          recipe(was.Tags, rice, oil),
	} {
		if got := changesText(was, now); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// Every answer about a recipe has the limits, one that changes nothing
// too.
func TestLimitsEverywhere(t *testing.T) {
	a := newAssistant(t)
	a.call("add_recipe", addStew)
	a.call("update_kitchen", `{"tastes": [{"person": "Sam", "subject": "peanuts", "strength": "never"}]}`)
	for _, c := range [][2]string{
		{"log_cook", `{"recipe": 1, "date": "2026-02-10"}`}, {"log_cook", `{"recipe": 1, "date": "2026-02-10"}`},
		{"edit_recipe", `{"recipe": 1, "title": "Stew"}`}, {"edit_recipe", `{"recipe": 1, "title": "Stew"}`},
		{"add_note", `{"recipe": 1, "text": "x"}`}, {"get_recipe", `{"recipe": 1}`},
	} {
		if got := a.call(c[0], c[1]); !strings.HasSuffix(got, "\nNever give them: Sam: peanuts.") {
			t.Errorf("%s: %s", c[0], got)
		}
	}
}

// An answer that can't say what's never to be given says so.
func TestLimitsUnread(t *testing.T) {
	a := newAssistant(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := (&tools{Store: a.s, c: a.c}).limits(ctx); !strings.Contains(got, "call kitchen_context") {
		t.Errorf("%q", got)
	}
}

func TestChangesFromNothing(t *testing.T) {
	bare, sourced := Recipe{Title: "Stew"}, Recipe{Title: "Stew", Source: "A friend"}
	if got := changesText(bare, sourced); got != "- source: nothing → A friend\n" {
		t.Errorf("added: %q", got)
	}
	if got := changesText(sourced, bare); got != "- source: A friend → nothing\n" {
		t.Errorf("taken away: %q", got)
	}
}
