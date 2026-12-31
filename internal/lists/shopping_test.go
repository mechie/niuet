package lists

import (
	"net/url"
	"testing"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/web/webtest"
)

// An assistant that moves one to a list that has it already teaches it too.
func TestShoppingMoved(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	for _, name := range []string{"DIY", "Market"} {
		b.Post("/lists/new", url.Values{"name": {name}})
	}
	b.Post("/lists/2/items", url.Values{"text": {"Rice"}})
	b.Post("/lists/2/items/1/tick", url.Values{"on": {"yes"}})
	b.Post("/lists/1/put", url.Values{"text": {"rice"}})
	s := &Store{House: b.House}
	if _, _, err := s.Update(t.Context(), house.By{User: 1}, Update{Move: []Move{{From: "DIY", To: "Market", Items: []string{"rice"}}}}); err != nil {
		t.Fatal(err)
	}
	shopping, err := b.App.Shopping(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if on := shopping.On("Rice"); shopping.To.Label != "Market" || on.Label != "Market" {
		t.Errorf("it goes to %v, and rice is on %v", shopping.To, on)
	}
	if _, all, err := s.List(t.Context(), 2); err != nil || len(all) != 1 || all[0].Text != "Rice" || all[0].Ticked || all[0].ID != 1 {
		t.Errorf("%+v, %v", all, err)
	}
	// It goes on being followed.
	b.Post("/lists/new", url.Values{"name": {"Bulk"}})
	b.Post("/lists/2/items/1", url.Values{"text": {"Rice"}, "list": {"3"}})
	if shopping, err := b.App.Shopping(t.Context()); err != nil || shopping.To.Label != "Bulk" {
		t.Errorf("moved again, it goes to %v, %v", shopping.To, err)
	}
}

// So does one that was there first, whose ticks still count.
func TestShoppingMovedOnto(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	for _, name := range []string{"DIY", "Market", "Bulk"} {
		b.Post("/lists/new", url.Values{"name": {name}})
	}
	b.Post("/lists/2/put", url.Values{"text": {"Rice"}})
	b.Post("/lists/1/items", url.Values{"text": {"rice"}})
	s := &Store{House: b.House}
	if _, _, err := s.Update(t.Context(), house.By{User: 1}, Update{Move: []Move{{From: "DIY", To: "Market", Items: []string{"rice"}}}}); err != nil {
		t.Fatal(err)
	}
	b.Post("/lists/2/items/1/tick", url.Values{"on": {"yes"}}).To("/lists/2")
	b.Post("/lists/2/items/1", url.Values{"text": {"Rice"}, "list": {"3"}})
	if shopping, err := b.App.Shopping(t.Context()); err != nil || shopping.To.Label != "Bulk" {
		t.Errorf("it goes to %v, %v", shopping.To, err)
	}
}

// One offered before someone put it on another list isn't on both.
func TestPutItemElsewhere(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	market, tools, old := s.with(t, "Market"), s.with(t, "Hardware store", "Salt"), s.with(t, "Party", "Ice")
	did(t)(s.Archive(t.Context(), alex, old))
	if action, err := s.PutItem(t.Context(), alex, market, "salt"); action != 0 || err != nil {
		t.Errorf("action %d, %v", action, err)
	}
	s.want(t, market, "|")
	did(t)(s.PutItem(t.Context(), alex, market, "Ice")) // nobody looks at the other one
	did(t)(s.Tick(t.Context(), alex, tools, s.find(t, tools, "Salt"), true))
	did(t)(s.PutItem(t.Context(), alex, market, "Salt"))
	s.want(t, market, "Ice Alex, Salt Alex |")
}

func TestShopping(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	where := func() web.Shopping {
		t.Helper()
		s, err := b.App.Shopping(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	goesTo := func(when, list, at string) {
		t.Helper()
		if s := where(); s.To != (web.Link{URL: at, Label: list}) {
			t.Errorf("%s: it goes to %+v, want %s at %s", when, s.To, list, at)
		}
	}
	put := func(list, thing string) {
		t.Helper()
		b.Post("/lists/"+list+"/put", url.Values{"text": {thing}, "back": {"/lists/archived"}}).To("/lists/archived")
	}
	goesTo("without lists", "", "")
	if on := where().On("Eggs"); on.URL != "" {
		t.Errorf("eggs are on %v", on)
	}
	for _, name := range []string{"DIY", "Market", "Pharmacy"} {
		b.Post("/lists/new", url.Values{"name": {name}})
	}
	goesTo("at first", "DIY", "/lists/1/put")
	b.Post("/lists/2/items", url.Values{"text": {"Eggs"}})
	goesTo("after something that didn't run out", "DIY", "/lists/1/put")

	put("1", "Rice")
	b.Get("/lists/archived").Has("Added Rice (DIY)")
	b.Post("/lists/1/items/2", url.Values{"text": {"Rice"}, "list": {"2"}})
	goesTo("once it's moved", "Market", "/lists/2/put")
	b.Post("/lists/2/items/2/remove", nil)
	goesTo("once it's off the list it was moved to", "Market", "/lists/2/put")
	b.Post("/history/7/undo", nil)
	b.Get("/history").Has("Undone: Removed Rice")
	put("3", "Soap")
	goesTo("after the next", "Pharmacy", "/lists/3/put")
	b.Post("/lists/3/items/3/remove", nil)
	goesTo("once it's off the list", "Pharmacy", "/lists/3/put")
	put("1", "Salt")
	b.Post("/history/11/undo", nil)
	b.Get("/history").Has("Undone: Added Salt")
	goesTo("once it's undone", "Pharmacy", "/lists/3/put")
	b.Post("/lists/3/archive", nil)
	goesTo("once its list is archived", "DIY", "/lists/1/put")

	for thing, list := range map[string]string{"eggs": "/lists/2", "Rice": "/lists/2", "Salt": "", "Soap": ""} {
		if on := where().On(thing); on.URL != list {
			t.Errorf("%s: on %v, want %q", thing, on, list)
		}
	}
	b.Post("/lists/2/items/1/tick", url.Values{"on": {"yes"}})
	b.Post("/lists/3/unarchive", nil)
	b.Post("/lists/3/items", url.Values{"text": {"Plasters"}})
	b.Post("/lists/3/archive", nil)
	for _, thing := range []string{"Eggs", "Plasters"} { // ticked; on an archived list
		if on := where().On(thing); on.URL != "" {
			t.Errorf("%s: on %v", thing, on)
		}
	}
	b.Post("/lists/3/put", url.Values{"text": {"Eggs"}}).OK(422).Has("Pharmacy is archived")
	b.Post("/lists/9/put", url.Values{"text": {"Eggs"}}).OK(404)
}
