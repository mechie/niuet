package sections

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/lists"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/web/webtest"
)

// shop is the whole app with a list, "Market", and things in the kitchen
// that are out, and on the list in this order. Its clock moves on a minute
// with each action.
type shop struct {
	*testing.T
	*webtest.Client
	now time.Time
}

func newShop(t *testing.T, things ...string) *shop {
	t.Helper()
	s := &shop{T: t, Client: webtest.New(t, All()...), now: webtest.Now}
	s.House.Now = func() time.Time { s.now = s.now.Add(time.Minute); return s.now }
	s.Post("/lists/new", url.Values{"name": {"Market"}}).To("/lists/1")
	for _, thing := range things {
		s.Post("/cooking/kitchen/stock", url.Values{"name": {thing}, "tier": {"usually"}})
		s.out(thing, true)
		s.Post("/lists/1/items", url.Values{"text": {strings.ToLower(thing)}}).To("/lists/1#add")
	}
	delete(s.Cookies, "toast")
	return s
}

// out says in the kitchen that a thing is out, or isn't.
func (s *shop) out(thing string, out bool) {
	s.Helper()
	is := "no"
	if out {
		is = "yes"
	}
	s.Post("/cooking/kitchen/stock", url.Values{"was": {thing}, "out": {is}}).OK(303)
	delete(s.Cookies, "toast")
}

func (s *shop) tick(item, on string, ago ...string) {
	s.Helper()
	s.Post("/lists/1/items/"+item+"/tick", url.Values{"on": {on}, "ago": ago}).To("/lists/1")
}

// last is the last action.
func (s *shop) last() (action int64) {
	s.Helper()
	if err := s.House.DB.QueryRow(`SELECT max(id) FROM actions`).Scan(&action); err != nil {
		s.Fatal(err)
	}
	return action
}

func (s *shop) undo(action int64) {
	s.Helper()
	if _, err := s.House.Undo(s.Context(), house.By{User: 1}, action); err != nil {
		s.Fatal(err)
	}
}

// want checks which things are out.
func (s *shop) want(when, out string) {
	s.Helper()
	var is string
	if err := s.House.DB.QueryRow(`SELECT coalesce(group_concat(name, ', ' ORDER BY id), '') FROM cooking_stock WHERE out`).Scan(&is); err != nil || is != out {
		s.Errorf("%s: %q is out, want %q (%v)", when, is, out, err)
	}
}

func TestBought(t *testing.T) {
	t.Parallel()
	s := newShop(t, "Miso", "Rice")
	s.Post("/lists/1/items", url.Values{"text": {"Bleach"}})
	s.tick("1", "yes")
	s.want("ticked", "Rice")
	s.Get("/lists/1").Has("Miso is back in the kitchen", `data-hook="toast"`)
	s.Get("/history").Has("Miso is back in the kitchen")
	s.tick("1", "yes")
	s.tick("3", "yes") // nothing of the kitchen's
	s.Get("/lists/1").Lacks(`data-hook="toast"`)
	s.want("ticked again", "Rice")

	s.tick("1", "no")
	s.want("unticked", "Miso, Rice")
	s.Get("/lists/1").Has("Out of Miso again")
	s.tick("1", "yes")
	var action int64
	if err := s.House.DB.QueryRow(`SELECT max(id) FROM actions`).Scan(&action); err != nil {
		t.Fatal(err)
	}
	undo, err := s.House.Undo(t.Context(), house.By{User: 1}, action)
	if err != nil {
		t.Fatal(err)
	}
	s.want("undone", "Miso, Rice")
	s.Get("/lists/1").Has(`aria-label="Tick miso"`)
	if _, err := s.House.Undo(t.Context(), house.By{User: 1}, undo); err != nil {
		t.Fatal(err)
	}
	s.want("done again", "Rice")
	s.tick("1", "no")
	s.want("unticked after that", "Miso, Rice")
}

// What the item says when it's unticked may not be what it said.
func TestUnboughtCorrected(t *testing.T) {
	t.Parallel()
	s := newShop(t, "Miso", "Rice")
	s.tick("1", "yes")
	s.Post("/lists/1/items/1", url.Values{"text": {"White miso"}, "list": {"1"}}).To("/lists/1")
	s.Post("/cooking/kitchen/stock", url.Values{"was": {"Miso"}, "name": {"Red miso"}}).OK(303)
	s.tick("1", "no")
	s.want("unticked", "Red miso, Rice")
}

// Someone who says whether there's any knows better than an older tick.
func TestBoughtSince(t *testing.T) {
	t.Parallel()
	s := newShop(t, "Miso", "Rice")
	s.tick("1", "yes")
	s.out("Miso", true)
	s.tick("1", "yes")
	s.want("ticked already", "Miso, Rice")
	s.out("Miso", false)
	s.tick("1", "no")
	s.want("there's some, whatever the list says", "Rice")
	s.out("Rice", false)
	s.tick("2", "yes")
	s.tick("2", "no")
	s.want("the tick didn't change it", "")

	// It ran out after the tick was made, on a phone without signal.
	s.now = s.now.Add(time.Hour)
	s.out("Rice", true)
	s.tick("2", "yes", "600")
	s.want("a late tick", "Rice")
	s.Get("/lists/1").Has(`aria-label="Untick rice"`)
	s.tick("2", "no")
	s.now = s.now.Add(time.Hour)
	s.tick("1", "yes", "1800")
	s.tick("2", "no")
	s.tick("2", "yes", "0")
	s.want("one that's late, but not later than that", "")
	s.tick("2", "no")
	s.now = s.now.Add(time.Hour)
	s.tick("2", "yes", "1800")
	s.want("a late one after it ran out", "")

	// Removed from the kitchen, there's nothing to say.
	s.Post("/cooking/kitchen/stock/remove", url.Values{"was": {"Rice"}}).OK(303)
	s.tick("2", "no")
	s.want("removed", "")
}

// Once the log has forgotten that it ran out, a tick made before that
// still doesn't change it.
func TestBoughtForgotten(t *testing.T) {
	t.Parallel()
	s := newShop(t, "Miso")
	forget := func() {
		t.Helper()
		if _, err := s.House.Forget(t.Context(), s.now.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	s.now = s.now.Add(time.Hour)
	s.out("Miso", false)
	s.out("Miso", true)
	forget()
	s.tick("1", "yes", "1800")
	s.want("a tick from before that", "Miso")
	s.tick("1", "no")
	forget()
	s.now = s.now.Add(time.Hour)
	s.tick("1", "yes", "1800")
	s.want("a late one from after", "")
}

// Clearing what's ticked, and undoing that, doesn't hide what the tick did.
func TestUnboughtAfterClear(t *testing.T) {
	t.Parallel()
	s := newShop(t, "Miso")
	s.tick("1", "yes")
	s.Post("/lists/1/clear", nil).To("/lists/1")
	s.undo(s.last())
	s.want("cleared", "")
	s.tick("1", "no")
	s.want("back, and unticked", "Miso")
	s.tick("1", "yes")
	if _, err := s.House.Forget(t.Context(), s.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	s.tick("1", "no")
	s.want("also once the log has forgotten the tick", "Miso")
}

// Adding it again is for the next one to buy: there's still some.
func TestBoughtAddedAgain(t *testing.T) {
	t.Parallel()
	s := newShop(t, "Miso")
	s.tick("1", "yes")
	s.Post("/lists/1/items", url.Values{"text": {"Miso"}}).To("/lists/1#add")
	s.Get("/lists/1").Has(`aria-label="Tick miso"`)
	s.want("added again", "")
	s.tick("1", "yes")
	s.tick("1", "no")
	s.want("ticked and unticked, with some left of the first", "")
}

// "Got everything except the miso."
func TestBoughtByAssistant(t *testing.T) {
	t.Parallel()
	s := newShop(t, "Miso", "Rice", "Peas")
	says := func(args, want string) {
		t.Helper()
		for _, tool := range s.App.Assistant(web.Caller{By: house.By{User: 1}, Name: "Alex"}, true).Tools {
			if tool.Name != "update_lists" {
				continue
			}
			if got, err := tool.Call(t.Context(), json.RawMessage(args)); err != nil || !strings.HasPrefix(got, want+". For Alex. Action ") {
				t.Errorf("%s:\n%s\n%v\nwant:\n%s", args, got, err, want)
			}
		}
	}
	last := func(want string) {
		t.Helper()
		var is string
		if err := s.House.DB.QueryRow(`SELECT kind || ' ' || subject FROM actions ORDER BY id DESC LIMIT 1`).Scan(&is); err != nil || is != want {
			t.Errorf("it's %q, want %q (%v)", is, want, err)
		}
	}
	says(`{"tick": [{"list": "Market", "items": ["Rice", "Peas"]}]}`, "Market: ticked rice, peas. There again in the kitchen: Rice, Peas")
	s.want("ticked", "Miso")
	last("item.tick rice, peas")
	says(`{"untick": [{"list": "Market", "items": ["Peas"]}], "tick": [{"list": "Market", "items": ["Miso"]}]}`,
		"Market: ticked miso; back on the list peas. There again in the kitchen: Miso. Out again in the kitchen: Peas")
	s.want("one of each", "Peas")
	says(`{"tick": [{"list": "Market", "items": ["Peas", "Miso"]}]}`, "Market: ticked peas; miso already so. There again in the kitchen: Peas")
	last("item.bought Peas")
	says(`{"untick": [{"list": "Market", "items": ["Peas"]}]}`, "Market: back on the list peas. Out again in the kitchen: Peas")
	last("item.unbought Peas")
}

// Of the same thing on two lists, ticked at once, one changed the kitchen.
func TestBoughtTwice(t *testing.T) {
	t.Parallel()
	s := newShop(t, "Miso")
	s.Post("/lists/new", url.Values{"name": {"Asian shop"}}).To("/lists/2")
	s.Post("/lists/2/items", url.Values{"text": {"Miso"}}).To("/lists/2#add")
	both := []lists.On{{List: "Market", Items: []string{"Miso"}}, {List: "Asian shop", Items: []string{"Miso"}}}
	store := lists.Store{House: s.House, Stock: s.App.Stock()}
	update := func(u lists.Update) {
		t.Helper()
		if _, _, err := store.Update(t.Context(), house.By{User: 1}, u); err != nil {
			t.Fatal(err)
		}
	}
	update(lists.Update{Tick: both})
	s.want("both ticked", "")
	update(lists.Update{Untick: both[1:]})
	s.want("the one that didn't change it", "")
	update(lists.Update{Untick: both[:1]})
	s.want("the one that did", "Miso")

	// And so it is once an undo has ticked them.
	update(lists.Update{Tick: both})
	update(lists.Update{Untick: both})
	s.want("neither", "Miso")
	s.undo(s.last())
	s.want("both again", "")
	s.tick("2", "no")
	s.want("the one that didn't change it, after undo", "")
	s.tick("1", "no")
	s.want("the one that did, after undo", "Miso")
}

// Undoing what unticked it leaves it as the tick had.
func TestUnboughtAfterUndo(t *testing.T) {
	t.Parallel()
	s := newShop(t, "Miso")
	s.tick("1", "yes")
	s.tick("1", "no")
	s.undo(s.last())
	s.want("the untick undone", "")
	s.tick("1", "no")
	s.want("unticked again", "Miso")
	s.tick("1", "yes")
	s.Post("/lists/1/items", url.Values{"text": {"Miso"}}).To("/lists/1#add")
	s.undo(s.last())
	s.want("adding it again undone", "")
	s.tick("1", "no")
	s.want("unticked after that", "Miso")
}

// Undoing what was said in the kitchen before another tick doesn't give that
// tick what the one before it did.
func TestUnboughtOtherTick(t *testing.T) {
	t.Parallel()
	s := newShop(t, "Miso", "Rice")
	s.House.Now = func() time.Time { return s.now } // all in one moment
	s.tick("2", "yes")
	s.out("Rice", true)
	out := s.last()
	s.tick("2", "no")
	s.out("Rice", false)
	back := s.last()
	s.tick("2", "yes")
	s.undo(back)
	s.undo(out)
	s.want("the first tick's", "Miso")
	s.tick("2", "no")
	s.want("the second didn't change it", "Miso")

	s.tick("1", "yes")
	s.out("Miso", true)
	out = s.last()
	s.tick("1", "no")
	s.out("Rice", true)
	s.Post("/lists/1/items/2/remove", nil)
	s.Post("/lists/1/items/1", url.Values{"text": {"Rice"}, "list": {"1"}}).To("/lists/1")
	s.tick("1", "yes")
	s.undo(out)
	s.want("both bought by one item", "")
	s.tick("1", "no")
	s.want("the one it says now", "Rice")
}
