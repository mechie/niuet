package lists

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/web/webtest"
)

func TestShopOrder(t *testing.T) {
	t.Parallel()
	// Trips are the last first: "a b+c": a, then b and c from one shelf.
	for _, tc := range []struct{ trips, want string }{
		{"", ""},
		{"a b c", "a b c"},
		{"a b+c d", "a b c d"},
		// What the last one didn't have goes by what it was next to.
		{"a d, a b c d", "a b c d"},
		{"a d, x a", "x a d"},
		{"a d, x d", "a x d"},
		{"a d, d x", "a d x"},
		{"a d, a x", "a x d"},
		{"a b, x y", "a b x y"},
		// Most trips, and between as many of each the last one.
		{"b a, a b, a b", "a b"},
		{"b a, a b", "b a"},
		{"c a b, a b c, a b c", "a b c"},
		{"m a b c, a m b, a b m, a b m", "a m b c"},
		// Around things that aren't on both.
		{"a b, b c, c d", "a b c d"},
		{"c d, b c, a b", "a b c d"},
		// Putting one where it goes can move another.
		{"b a c e, e b d f c", "b a e d f c"},
	} {
		var all []trip
		for _, one := range strings.Split(tc.trips, ", ") {
			var tr trip
			for _, stop := range strings.Fields(one) {
				tr = append(tr, strings.Split(stop, "+"))
			}
			all = append(all, tr)
		}
		if got := strings.Join(shopOrder(all), " "); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.trips, got, tc.want)
		}
	}
}

func TestTrips(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	// Steps are "thing person seconds", the last first; now is seconds too.
	for _, tc := range []struct {
		steps string
		now   int
		want  string
	}{
		{"b 1 60, a 1 0", 3661, "[[a] [b]]"},
		{"b 1 60, a 1 0", 3660, ""}, // still going on
		{"b 1 59, a 1 0", 9999, ""}, // too short
		{"c 1 70, b 1 65, a 1 0", 9999, "[[a] [c b]]"},
		{"c 1 71, b 1 65, a 1 0", 9999, "[[a] [b] [c]]"},
		{"d 1 7260, c 1 7200, b 1 3600, a 1 0", 99999, "[[a] [b] [c] [d]]"},
		{"d 1 7261, c 1 7201, b 1 3600, a 1 0", 99999, "[[c] [d]] [[a] [b]]"},
		// Each person has their own way round.
		{"d 2 90, c 1 80, b 2 20, a 1 0", 9999, "[[b] [d]] [[a] [c]]"},
		{"a 1 0", 9999, ""},
		{"", 0, ""},
	} {
		var steps []step
		for _, s := range strings.Split(tc.steps, ", ") {
			var st step
			var at int
			if _, err := fmt.Sscan(s, &st.thing, &st.user, &at); err == nil {
				st.at = start.Add(time.Duration(at) * time.Second)
				steps = append(steps, st)
			}
		}
		if got := strings.Trim(fmt.Sprint(trips(steps, start.Add(time.Duration(tc.now)*time.Second))), "[]"); got != strings.Trim(tc.want, "[]") {
			t.Errorf("%s: %s, want %s", tc.steps, got, tc.want)
		}
	}
}

func TestInShopOrder(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.House.Now = func() time.Time { return now }
	id := s.with(t, "Market", "Peas", "Rice", "Apples", "Bread")
	other := s.with(t, "Other", "Rice", "Apples", "Peas")
	walk := func(list int64, texts ...string) (last int64) {
		t.Helper()
		for _, text := range texts {
			now = now.Add(time.Minute)
			last = did(t)(s.Tick(t.Context(), sam, list, s.find(t, list, text), true))
		}
		return last
	}
	again := func(texts ...string) {
		t.Helper()
		now = now.Add(2 * time.Hour)
		did(t)(s.Clear(t.Context(), alex, id))
		for _, text := range texts {
			if _, err := s.AddItem(t.Context(), alex, id, text); err != nil {
				t.Fatal(err)
			}
		}
	}
	walk(id, "Apples", "Rice", "Peas")
	again("Peas", "Rice", "Apples")
	const added = "Bread Alex, Peas Alex, Rice Alex, Apples Alex |"
	s.want(t, id, added)
	on := did(t)(s.InShopOrder(t.Context(), alex, id, true))
	// Bread has yet to be found.
	s.want(t, id, "Bread Alex, Apples Alex, Rice Alex, Peas Alex |")
	s.want(t, other, "Rice Alex, Apples Alex, Peas Alex |")
	if _, err := s.House.Undo(t.Context(), alex, on); err != nil {
		t.Fatal(err)
	}
	s.want(t, id, added)
	did(t)(s.InShopOrder(t.Context(), alex, id, true))
	if a, err := s.InShopOrder(t.Context(), alex, id, true); err != nil || a != 0 {
		t.Errorf("twice: %d, %v", a, err)
	}

	// What's ticked goes below, whatever its place, and the trip teaches
	// nothing until it's over, nor what's unticked or undone at all.
	last := walk(id, "Peas", "Apples", "Bread")
	s.want(t, id, "Rice Alex | Bread Alex, Apples Alex, Peas Alex")
	did(t)(s.Tick(t.Context(), sam, id, s.find(t, id, "Peas"), false))
	s.want(t, id, "Rice Alex, Peas Alex | Bread Alex, Apples Alex")
	if _, err := s.House.Undo(t.Context(), sam, last); err != nil {
		t.Fatal(err)
	}
	again("Apples", "Peas", "Rice")
	s.want(t, id, "Bread Alex, Apples Alex, Rice Alex, Peas Alex |")

	// A second trip the other way counts for as much, and it's the last.
	walk(id, "Bread", "Peas", "Rice", "Apples")
	again("Rice", "Apples", "Bread", "Peas")
	s.want(t, id, "Bread Alex, Peas Alex, Rice Alex, Apples Alex |")

	// Undoing what cleared a list or deleted it leaves its order.
	gone := did(t)(s.Delete(t.Context(), alex, id))
	if _, err := s.House.Undo(t.Context(), alex, gone); err != nil {
		t.Fatal(err)
	}
	s.want(t, id, "Bread Alex, Peas Alex, Rice Alex, Apples Alex |")
	did(t)(s.InShopOrder(t.Context(), alex, id, false))
	s.want(t, id, "Rice Alex, Apples Alex, Bread Alex, Peas Alex |")
}

// What's learned is the last eight times, and goes once a deleted list
// can't come back.
func TestWalkedKept(t *testing.T) {
	s := newStore(t)
	now := time.Now().AddDate(0, 0, -300)
	s.House.Now = func() time.Time { return now }
	id, old := s.with(t, "Market", "Eggs", "Milk"), s.with(t, "Old", "Tea")
	walked := func(where string, args ...any) (n int, first string) {
		t.Helper()
		if err := s.House.DB.QueryRow(`SELECT count(*), coalesce(min(at), '') FROM lists_walked WHERE `+where, args...).Scan(&n, &first); err != nil {
			t.Fatal(err)
		}
		return n, first
	}
	did(t)(s.Tick(t.Context(), alex, old, s.find(t, old, "Tea"), true))
	did(t)(s.Delete(t.Context(), alex, old))
	did(t)(s.Tick(t.Context(), alex, id, s.find(t, id, "Milk"), true))
	if n, _ := walked(`list_id = ?`, old); n != 0 { // it was ticked 300 days ago
		t.Errorf("%d of a deleted list", n)
	}
	var third string
	for i := range 10 {
		now = now.Add(time.Hour)
		if i == 2 {
			third = tickedAt(now)
		}
		egg := s.find(t, id, "Eggs")
		did(t)(s.Tick(t.Context(), alex, id, egg, true))
		did(t)(s.RemoveItem(t.Context(), alex, id, egg))
		did(t)(s.AddItem(t.Context(), alex, id, "Eggs"))
	}
	if n, first := walked(`folded = 'eggs'`); n != 8 || first != third {
		t.Errorf("eggs: %d from %s, want 8 from %s", n, first, third)
	}
	if n, _ := walked(`folded = 'milk'`); n != 1 {
		t.Errorf("milk: %d", n)
	}
	// One that can still be brought back is remembered.
	now = time.Now()
	did(t)(s.AddItem(t.Context(), alex, id, "Tea"))
	did(t)(s.Tick(t.Context(), alex, id, s.find(t, id, "Tea"), true))
	did(t)(s.Delete(t.Context(), alex, id))
	other := s.with(t, "Other", "Figs")
	did(t)(s.Tick(t.Context(), alex, other, s.find(t, other, "Figs"), true))
	if n, _ := walked(`list_id = ?`, id); n != 1 {
		t.Errorf("%d of a list deleted just now, want the tea's", n)
	}
}

func TestOrderPages(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	b.Post("/lists/new", url.Values{"name": {"Market"}}).To("/lists/1")
	const shop, added = `value="shop" aria-pressed="true"`, `value="added" aria-pressed="true"`
	b.Get("/lists/1").Has(added).Lacks(shop)
	b.Post("/lists/1/order", url.Values{"by": {"shop"}}).To("/lists/1")
	b.Get("/lists/1").Has(shop, "Market goes in shop order").Lacks(added, "[act.")
	b.Post("/lists/1/order", url.Values{"by": {"added"}}).To("/lists/1")
	b.Get("/lists/1").Has(added, "Market goes as things are added").Lacks(shop)
	b.Post("/lists/9/order", url.Values{"by": {"shop"}}).OK(404)
}

// What's put back an hour or more after it was ticked was there: its place
// stays learned.
func TestPutBackStaysLearned(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.House.Now = func() time.Time { return now }
	id := s.with(t, "Market", "Eggs", "Milk")
	eggs, milk := s.find(t, id, "Eggs"), s.find(t, id, "Milk")
	did(t)(s.Tick(t.Context(), alex, id, eggs, true))
	did(t)(s.Tick(t.Context(), alex, id, milk, true))
	now = now.Add(time.Hour - time.Second)
	did(t)(s.Tick(t.Context(), alex, id, eggs, false))
	now = now.Add(time.Second)
	did(t)(s.AddItem(t.Context(), alex, id, "milk"))
	var learned string
	if err := s.House.DB.QueryRow(`SELECT group_concat(folded) FROM lists_walked`).Scan(&learned); err != nil || learned != "milk" {
		t.Errorf("%s, %v", learned, err)
	}
}
