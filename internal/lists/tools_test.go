package lists

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
)

// assistant calls the tools as Alex's.
type assistant struct {
	*testing.T
	s *Store
}

func (a assistant) try(tool, args string) (string, error) {
	a.Helper()
	for _, t := range Tools(a.s.House, web.Caller{By: alex, Name: "Alex"}) {
		if t.Name == tool {
			return t.Call(a.Context(), json.RawMessage(args))
		}
	}
	a.Fatalf("no tool %s", tool)
	return "", nil
}

func (a assistant) says(tool, args, want string) {
	a.Helper()
	if got, err := a.try(tool, args); err != nil || got != want {
		a.Errorf("%s %s:\n%s\n%v\nwant:\n%s", tool, args, got, err, want)
	}
}

func (a assistant) refuses(tool, args, want string) {
	a.Helper()
	before := a.actions()
	if got, err := a.try(tool, args); err == nil || err.Error() != want {
		a.Errorf("%s %s: %q\n%v\nwant:\n%s", tool, args, got, err, want)
	}
	if n := a.actions(); n != before {
		a.Errorf("%s %s, refused, did something", tool, args)
	}
}

func (a assistant) actions() (n int) {
	if err := a.s.House.DB.QueryRow(`SELECT count(*) FROM actions`).Scan(&n); err != nil {
		a.Fatal(err)
	}
	return n
}

func TestGetLists(t *testing.T) {
	a := assistant{t, newStore(t)}
	a.says("get_lists", `{}`, "There are no lists in use.")
	market := a.s.with(t, "Market", "Eggs", "Milk", "Bread")
	a.s.with(t, "Pharmacy")
	old := a.s.with(t, "Party", "Balloons")
	did(t)(a.s.Archive(t.Context(), alex, old))
	did(t)(a.s.Tick(t.Context(), alex, market, a.s.find(t, market, "Milk"), true))
	a.says("get_lists", `{}`, "Market: Eggs; Bread\nPharmacy: nothing to do\n")
	a.says("get_lists", `{"list": "market"}`, "Market: Eggs; Bread\nTicked: Milk\n")
	a.says("get_lists", `{"list": "pharmacy"}`, "Pharmacy: nothing to do\n")
	a.refuses("get_lists", `{"list": "Party"}`, `there's no list called "Party". There's Market, Pharmacy. Use one of those if it's plainly the one meant, or put it in create if they asked for a new list`)
}

// Asked for a list that's in the archive, it brings that one back.
func TestCreateArchivedList(t *testing.T) {
	a := assistant{t, newStore(t)}
	party := a.s.with(t, "Party", "Balloons")
	did(t)(a.s.Archive(t.Context(), alex, party))
	a.says("update_lists", `{"create": ["party"]}`, "Party: out of the archive. For Alex. Action 4: undo_action takes it back.")
	a.s.want(t, party, "Balloons Alex |")
	a.says("get_lists", `{}`, "Party: Balloons\n")
}

// Several changes of one kind are an action of that kind, so ticks made in
// the app stay out of the history together as they do one by one.
func TestUpdateOfOneKind(t *testing.T) {
	s := newStore(t)
	s.with(t, "Market", "Eggs", "Milk", "Bread")
	on := func(items ...string) []On { return []On{{List: "Market", Items: items}} }
	for _, c := range []struct {
		u    Update
		want string
	}{
		{Update{Tick: on("Eggs", "Milk")}, "item.tick Eggs, Milk"},
		{Update{Tick: on("Eggs", "Bread")}, "item.tick Bread (Market)"},
		{Update{Tick: on("Eggs"), Untick: on("Milk", "Bread")}, "item.untick Milk, Bread"},
		{Update{Tick: on("Milk"), Untick: on("Eggs")}, "lists.update Milk, Eggs"},
		{Update{Create: []string{"Pharmacy", "Party"}}, "lists.update Pharmacy, Party"},
	} {
		_, action, err := s.Update(t.Context(), alex, c.u)
		if err != nil {
			t.Fatal(err)
		}
		if act, err := s.House.Action(t.Context(), action); err != nil || act.Kind+" "+act.Subject != c.want {
			t.Errorf("%s %s, want %s, %v", act.Kind, act.Subject, c.want, err)
		}
	}
}

// "Out of tomatoes and bleach, and need a PVC pipe: the first two on the
// market list, the last on a new hardware store list."
func TestUpdateLists(t *testing.T) {
	a := assistant{t, newStore(t)}
	market := a.s.with(t, "Market", "Eggs", "Milk", "Bread")
	did(t)(a.s.Tick(t.Context(), alex, market, a.s.find(t, market, "Milk"), true))
	a.says("update_lists", `{"create": ["Hardware store"], "add": [
			{"list": "market", "items": ["Tomatoes", "Bleach", "eggs", "Milk"]}, {"list": "hardware store", "items": ["PVC pipe"]}]}`,
		"Hardware store: a new list. Market: added Tomatoes, Bleach; Eggs already so; back on the list Milk. Hardware store: added PVC pipe. For Alex. Action 6: undo_action takes it back.")
	a.s.want(t, market, "Eggs Alex, Bread Alex, Tomatoes Alex, Bleach Alex, Milk Alex |")
	act, err := a.s.House.Action(t.Context(), 6)
	if err != nil || act.Kind != "lists.update" || act.Subject != "Hardware store, Tomatoes, Bleach, Milk, PVC pipe" {
		t.Errorf("%s %s, %v", act.Kind, act.Subject, err)
	}
	a.s.undo(t, 6)
	a.s.want(t, market, "Eggs Alex, Bread Alex | Milk Alex")
	if all, _ := a.s.Lists(t.Context(), false); len(all) != 1 {
		t.Errorf("%d lists after the undo", len(all))
	}

	a.says("update_lists", `{"create": ["Market"], "add": [{"list": "Market", "items": ["Eggs"]}]}`, "Nothing changed. Market: there already; Eggs already so.")
	a.says("update_lists", `{"create": ["Street market"]}`, "Street market: a new list (there's also Market). For Alex. Action 9: undo_action takes it back.")
	a.says("update_lists", `{"tick": [{"list": "Market", "items": ["Eggs", "Bread"]}], "untick": [{"list": "Market", "items": ["Milk"]}]}`,
		"Market: ticked Eggs, Bread; back on the list Milk. For Alex. Action 10: undo_action takes it back.")
	a.says("update_lists", `{"tick": [{"list": "Market", "items": ["Eggs"]}], "untick": [{"list": "Market", "items": ["Milk"]}]}`,
		"Nothing changed. Market: Eggs already so; Milk already so.")
	a.says("update_lists", `{"move": [{"from": "Market", "to": "Street market", "items": ["Milk", "Eggs"]}, {"from": "Market", "to": "market", "items": ["Bread"]}]}`,
		"Street market: moved from Market Milk, Eggs. Market: Bread already so. For Alex. Action 12: undo_action takes it back.")
	a.s.want(t, market, "| Bread Alex")
	a.says("update_lists", `{"remove": [{"list": "Market", "items": ["Bread"]}]}`, "Market: removed Bread. For Alex. Action 13: undo_action takes it back.")
	if act, _ := a.s.House.Action(t.Context(), 13); act.Kind != "item.remove" || act.Subject != "Bread (Market)" {
		t.Errorf("%s %s", act.Kind, act.Subject)
	}
}

// Something on both lists already is one thing after it's moved, to do.
func TestMoveOntoItself(t *testing.T) {
	a := assistant{t, newStore(t)}
	market, street := a.s.with(t, "Market", "Eggs"), a.s.with(t, "Street market", "eggs", "Figs")
	did(t)(a.s.Tick(t.Context(), alex, street, a.s.find(t, street, "eggs"), true))
	if _, err := a.try("update_lists", `{"move": [{"from": "Market", "to": "Street market", "items": ["Eggs"]}]}`); err != nil {
		t.Fatal(err)
	}
	a.s.want(t, market, "|")
	a.s.want(t, street, "Figs Alex, eggs Alex |")
	// Done on both, it stays so.
	did(t)(a.s.AddItem(t.Context(), alex, market, "Eggs"))
	did(t)(a.s.Tick(t.Context(), alex, market, a.s.find(t, market, "Eggs"), true))
	did(t)(a.s.Tick(t.Context(), alex, street, a.s.find(t, street, "eggs"), true))
	if _, err := a.try("update_lists", `{"move": [{"from": "Market", "to": "Street market", "items": ["Eggs"]}]}`); err != nil {
		t.Fatal(err)
	}
	a.s.want(t, street, "Figs Alex | eggs Alex")
}

// A name without words is like no other.
func TestEmojiNames(t *testing.T) {
	a := assistant{t, newStore(t)}
	a.s.with(t, "Market", "Milk")
	a.says("update_lists", `{"create": ["🍋"]}`, "🍋: a new list. For Alex. Action 3: undo_action takes it back.")
	a.refuses("update_lists", `{"tick": [{"list": "Market", "items": ["🍞"]}]}`, `nothing was changed: "🍞" isn't on Market`)
}

func TestUpdateRefused(t *testing.T) {
	a := assistant{t, newStore(t)}
	a.refuses("update_lists", `{"add": [{"list": "Market", "items": ["Eggs"]}]}`, `there's no list called "Market", nor any other in use. Put it in create if they asked for a new list`)
	market := a.s.with(t, "Pharmacy", "Soap")
	a.s.with(t, "Grocer", "Free-range eggs", "Milk")
	// The closest first.
	a.refuses("update_lists", `{"add": [{"list": "Grocer shopping", "items": ["Eggs"]}]}`,
		`there's no list called "Grocer shopping". There's Grocer, Pharmacy. Use one of those if it's plainly the one meant, or put it in create if they asked for a new list`)
	a.refuses("update_lists", `{"add": [{"list": "Pharmacy", "items": ["Plasters"]}], "tick": [{"list": "Grocer", "items": ["eggs"]}]}`,
		`nothing was changed: "eggs" isn't on Grocer. Did they mean Free-range eggs?`)
	a.s.want(t, market, "Soap Alex |")
	a.refuses("update_lists", `{"remove": [{"list": "Grocer", "items": ["Bread"]}]}`, `nothing was changed: "Bread" isn't on Grocer`)
	a.refuses("update_lists", `{"move": [{"from": "Grocer", "to": "Nowhere", "items": ["Milk"]}]}`,
		`there's no list called "Nowhere". There's Pharmacy, Grocer. Use one of those if it's plainly the one meant, or put it in create if they asked for a new list`)
	a.refuses("update_lists", `{}`, "nothing to change: give create, add, tick, untick, remind, forget, move or remove")
	_, err := a.try("update_lists", `{"create": [""]}`)
	refuses(t, err, "lists.error.name")
	_, err = a.try("update_lists", `{"add": [{"list": "Grocer", "items": [""]}]}`)
	refuses(t, err, "lists.error.item")
	for _, tool := range Tools(a.s.House, web.Caller{By: house.By{User: 1}}) {
		if (tool.Annotations == nil) != strings.HasPrefix(tool.Name, "get_") {
			t.Errorf("%s says it only reads, or that it doesn't", tool.Name)
		}
	}
}
