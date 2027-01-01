package lists

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/house"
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
		{"a c, b a, a b", "b a c"},                                               // also the last one that both were on
		{"a c, b a, a b, a b, b a", "b a c"},                                     // whatever came before it
		{"a b c d, d a, d b, d c", "a b c d"},                                    // a trip each
		{"a c d, b c d a, a b, a b", "a b c d"},                                  // and one more outweighs all of the last ones
		{strings.Repeat("b a, ", 5) + strings.Repeat("a b, ", 5) + "a b", "b a"}, // what's long past doesn't count
		{"a b c, " + strings.Repeat("a+b c, ", 7) + strings.Repeat("b a c, ", 6) + "b a c", "a b c"}, // nor behind trips that don't say
		{"b+a, a b", "a b"},
		// A thing ticked again on a trip says where it is once.
		{"a a a b, b a, b a", "b a"},
		{"a b a, b a, a b", "a b"},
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
	for _, tc := range []struct{ steps, want string }{
		{"b 1 60, a 1 0", "[[a] [b]]"},
		{"b 1 59, a 1 0", ""}, // too short
		{"c 1 70, b 1 65, a 1 0", "[[a] [c b]]"},
		{"c 1 71, b 1 65, a 1 0", "[[a] [b] [c]]"},
		{"d 1 7258, c 1 7198, b 1 3599, a 1 0", "[[a] [b] [c] [d]]"},
		{"d 1 3720, c 1 3660, b 1 60, a 1 0", "[[c] [d]] [[a] [b]]"},
		// Each person has their own way round.
		{"d 2 90, c 1 80, b 2 20, a 1 0", "[[b] [d]] [[a] [c]]"},
		{"a 1 0", ""},
		{"", ""},
	} {
		if got := strings.Trim(fmt.Sprint(trips(steps(t, tc.steps))), "[]"); got != strings.Trim(tc.want, "[]") {
			t.Errorf("%s: %s, want %s", tc.steps, got, tc.want)
		}
	}
}

var walkStart = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// steps reads "thing person seconds", or "thing person seconds seen", the
// last first.
func steps(t *testing.T, all string) (out []step) {
	t.Helper()
	for _, one := range strings.Split(all, ", ") {
		var st step
		var at, seen int
		switch n, _ := fmt.Sscan(one, &st.thing, &st.user, &at, &seen); n {
		case 0:
			continue
		case 3:
			seen = at
		}
		st.at, st.seen = walkStart.Add(time.Duration(at)*time.Second), walkStart.Add(time.Duration(seen)*time.Second)
		out = append(out, st)
	}
	return out
}

func TestSettled(t *testing.T) {
	t.Parallel()
	const days = 24 * 3600
	for _, tc := range []struct {
		steps string
		now   int
		want  string
	}{
		{"b 1 60, a 1 0", 3659, ""}, // still going on
		{"b 1 60, a 1 0", 3660, "b a"},
		// While one is at it, nobody's since the shopping started counts.
		{"c 2 3000, b 1 60, a 1 0", 6599, ""},
		{"c 2 3000, b 1 60, a 1 0", 6600, "c b a"},
		{"e 3 7200, d 2 6000, c 2 3660, b 1 60, a 1 0", 10799, "b a"},
		// One that gets here late doesn't count yet, nor take what did.
		{"c 2 5400, x 2 2700 5500, b 1 60, a 1 0", 5600, "b a"},
		{"b 1 60 9000, a 1 0", 12599, "a"},
		{"b 1 60 9000, a 1 0", 12600, "b a"},
		// Nor does any stop counting meanwhile.
		{fmt.Sprintf("c 1 %d, b 1 0, a 1 -1", 400*days), 400*days + 3599, "b"},
		{fmt.Sprintf("c 1 %d, b 1 3600, a 1 3599", 400*days), 400*days + 3600, "c b"},
		{"", 0, ""},
	} {
		var got []string
		for _, s := range settled(steps(t, tc.steps), walkStart.Add(time.Duration(tc.now)*time.Second)) {
			got = append(got, s.thing)
		}
		if got := strings.Join(got, " "); got != tc.want {
			t.Errorf("%s at %d: %q, want %q", tc.steps, tc.now, got, tc.want)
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

// A tick counts for 400 days, and is let go of after 500, or once a
// deleted list can't come back.
func TestWalkedKept(t *testing.T) {
	s := newStore(t)
	start := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	now := start
	s.House.Now = func() time.Time { return now }
	id, old := s.with(t, "Market", "Eggs", "Milk", "Figs"), s.with(t, "Old", "Tea")
	walked := func(list int64) (all string) {
		t.Helper()
		if err := s.House.DB.QueryRow(`SELECT coalesce(group_concat(folded, ' ' ORDER BY at), '') FROM lists_walked WHERE list_id = ?`, list).Scan(&all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	tick := func(list int64, text string, on bool) {
		t.Helper()
		did(t)(s.Tick(t.Context(), alex, list, s.find(t, list, text), on))
	}
	did(t)(s.InShopOrder(t.Context(), alex, id, true))
	tick(old, "Tea", true)
	tick(id, "Milk", true)
	now = now.Add(time.Minute)
	tick(id, "Eggs", true)
	now = now.Add(2 * time.Hour)
	tick(id, "Milk", false)
	tick(id, "Eggs", false)
	now = start.AddDate(0, 0, 400)
	s.want(t, id, "Figs Alex, Milk Alex, Eggs Alex |")
	now = now.Add(time.Second)
	s.want(t, id, "Eggs Alex, Milk Alex, Figs Alex |") // as added

	// However old its ticks, a deleted list that can come back does so as it was.
	now = start.AddDate(0, 0, 499)
	did(t)(s.Delete(t.Context(), alex, old))
	tick(id, "Figs", true)
	if got := walked(old); got != "tea" {
		t.Errorf("deleted just now: %q", got)
	}
	if _, err := s.House.Forget(t.Context(), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	tick(id, "Figs", false)
	tick(id, "Figs", true)
	if got := walked(old); got != "" {
		t.Errorf("gone for good: %q", got)
	}
	if got := walked(id); got != "milk eggs figs" {
		t.Errorf("499 days on: %q", got)
	}
	now = start.AddDate(0, 0, 500).Add(time.Second)
	tick(id, "Milk", true)
	if got := walked(id); got != "eggs figs milk" {
		t.Errorf("500 days on: %q", got)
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

// Undoing a tick unlearns it whenever that is, and one taken back within the
// hour on a phone without signal does too, however late it gets here.
func TestUnlearned(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.House.Now = func() time.Time { return now }
	id := s.with(t, "Market", "Eggs", "Milk")
	eggs, milk := s.find(t, id, "Eggs"), s.find(t, id, "Milk")
	learned := func(want string) {
		t.Helper()
		var got string
		if err := s.House.DB.QueryRow(`SELECT coalesce(group_concat(folded, ' ' ORDER BY folded), '') FROM lists_walked`).Scan(&got); err != nil || got != want {
			t.Errorf("learned %q, want %q: %v", got, want, err)
		}
	}
	undo := func(action int64) int64 {
		t.Helper()
		return did(t)(s.House.Undo(t.Context(), alex, action))
	}
	ticked := did(t)(s.Tick(t.Context(), alex, id, eggs, true))
	did(t)(s.Tick(t.Context(), alex, id, milk, true))
	now = now.Add(3 * time.Hour)
	did(t)(s.LateTick(t.Context(), alex, id, milk, false, 2*time.Hour+time.Second))
	learned("eggs")
	for last := ticked; last < ticked+8; { // undone and redone, over and over
		last = undo(last)
		learned("")
		last = undo(last)
		learned("eggs")
	}
	// What's undone here is that it was put back.
	did(t)(s.Tick(t.Context(), alex, id, milk, true))
	now = now.Add(time.Hour)
	back := did(t)(s.Tick(t.Context(), alex, id, milk, false))
	undo(undo(back))
	learned("eggs milk")
}

// The order holds while someone is in the shop, however much was learned.
func TestOrderHolds(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.House.Now = func() time.Time { return now }
	id := s.with(t, "Market", "Beans", "Apples", "Corn")
	did(t)(s.InShopOrder(t.Context(), alex, id, true))
	for _, trip := range []string{"Corn Apples Beans", "Corn Beans Apples", "Corn Beans Apples", "Corn Beans Apples", "Corn Beans Apples", "Corn Apples Beans", "Corn Apples Beans", "Corn Apples Beans"} {
		now = now.Add(24 * time.Hour)
		for _, text := range strings.Fields(trip) {
			did(t)(s.Tick(t.Context(), alex, id, s.find(t, id, text), true))
			now = now.Add(30 * time.Second)
		}
		now = now.Add(2 * time.Hour)
		for _, text := range strings.Fields(trip) {
			did(t)(s.Tick(t.Context(), alex, id, s.find(t, id, text), false))
		}
	}
	s.want(t, id, "Corn Alex, Apples Alex, Beans Alex |")
	did(t)(s.Tick(t.Context(), alex, id, s.find(t, id, "Corn"), true))
	s.want(t, id, "Apples Alex, Beans Alex | Corn Alex")
}

// Nor does what someone else learned meanwhile move it.
func TestOrderHoldsForEveryone(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	s.House.Now = func() time.Time { return now }
	id := s.with(t, "Market", "Beans", "Apples", "Corn", "Dates")
	did(t)(s.InShopOrder(t.Context(), alex, id, true))
	tick := func(by house.By, text string, on bool) {
		t.Helper()
		did(t)(s.Tick(t.Context(), by, id, s.find(t, id, text), on))
	}
	walk := func(first, then string) {
		t.Helper()
		tick(alex, first, true)
		now = now.Add(time.Minute)
		tick(alex, then, true)
	}
	walk("Apples", "Beans")
	now = now.Add(24 * time.Hour)
	tick(alex, "Apples", false)
	tick(alex, "Beans", false)
	walk("Beans", "Apples")
	did(t)(s.Clear(t.Context(), alex, id))
	for _, text := range []string{"Beans", "Apples"} {
		if _, err := s.AddItem(t.Context(), alex, id, text); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(30 * time.Minute)
	tick(sam, "Corn", true)
	now = now.Add(31 * time.Minute)
	s.want(t, id, "Dates Alex, Apples Alex, Beans Alex | Corn Alex")
	now = now.Add(29 * time.Minute)
	s.want(t, id, "Dates Alex, Beans Alex, Apples Alex | Corn Alex")

	// Nor does what was ticked in between without signal, and gets here now.
	tick(sam, "Corn", false)
	tick(sam, "Corn", true)
	did(t)(s.LateTick(t.Context(), sam, id, s.find(t, id, "Dates"), true, 40*time.Minute))
	s.want(t, id, "Beans Alex, Apples Alex | Corn Alex, Dates Alex")
}
