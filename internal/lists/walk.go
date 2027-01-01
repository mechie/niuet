package lists

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// A list in shop order goes as the shop does: by the order its things were
// ticked in on past trips, whoever went.

const (
	// tripGap without a tick ends a trip, and without anyone's, the shopping.
	tripGap = time.Hour
	// stopGap is how close ticks are that say nothing of which thing comes
	// first: several from one shelf, or all of them once at home.
	stopGap = 5 * time.Second
	// tripMin is how long a trip takes at least. Ticks over less than that
	// were made sitting down.
	tripMin = time.Minute
	// pairTrips is how many trips say which of two things comes first:
	// the last ones both were on.
	pairTrips = 8
	// walked is for how many days a tick counts. Migration 0012 keeps them
	// a while longer, so that none goes while someone is shopping.
	walked = 400
)

// A step is when someone ticked a thing.
type step struct {
	thing string // its words.Key
	user  int64
	at    time.Time
	seen  time.Time // when it got here, if later
}

// A trip is what one person ticked on it, stop by stop.
type trip [][]string

// InShopOrder has a list go in shop order, or as things are added.
func (s *Store) InShopOrder(ctx context.Context, by house.By, id int64, on bool) (int64, error) {
	kind := "list.by_shop"
	if !on {
		kind = "list.by_added"
	}
	return s.on(ctx, by, kind, id, `UPDATE lists_lists SET shop_order = `+map[bool]string{false: "0", true: "1"}[on]+` WHERE id = ?`)
}

// shown are a list's items as it shows them: arranged, if it's in shop
// order, and else as List says.
func shown(ctx context.Context, q db.Querier, l List, now func() time.Time) ([]Item, error) {
	all, err := itemsOf(ctx, q, l.ID)
	if err != nil {
		return nil, err
	}
	return arranged(ctx, q, l, all, now)
}

// arranged puts what's still to do on a list in its order. What no trip
// has taught the place of goes first, where it's seen.
func arranged(ctx context.Context, q db.Querier, l List, all []Item, now func() time.Time) ([]Item, error) {
	open, _ := split(all)
	if !l.ShopOrder || len(open) < 2 {
		return all, nil
	}
	steps, err := db.Collect(ctx, q, func(r *sql.Rows, s *step) (err error) {
		var at, seen string
		if err = r.Scan(&s.thing, &s.user, &at, &seen); err != nil {
			return err
		}
		if s.at, err = time.Parse(time.RFC3339, at); err != nil {
			return err
		}
		s.seen, err = time.Parse(time.RFC3339, seen)
		return err
	},
		`SELECT folded, coalesce(user_id, 0), at, seen FROM lists_walked WHERE list_id = ? ORDER BY at DESC, item_id`, l.ID)
	if err != nil {
		return nil, err
	}
	place := map[string]int{}
	for i, thing := range shopOrder(trips(settled(steps, now()))) {
		place[thing] = i + 1
	}
	slices.SortStableFunc(open, func(a, b Item) int { return place[words.Key(a.Text)] - place[words.Key(b.Text)] })
	return all, nil
}

// settled are the steps that count. While someone may still be shopping,
// they are those that did when the first tick of it got here: the list
// would change under whoever is in the shop.
func settled(steps []step, now time.Time) []step {
	var seen []time.Time
	for _, t := range steps {
		seen = append(seen, t.seen)
	}
	slices.SortFunc(seen, func(a, b time.Time) int { return b.Compare(a) })
	started := now
	for _, at := range seen {
		if started.Sub(at) >= tripGap {
			break
		}
		started = at
	}
	oldest := started.AddDate(0, 0, -walked)
	var out []step
	for _, t := range steps {
		if t.seen.Before(started) && !t.at.Before(oldest) {
			out = append(out, t)
		}
	}
	return out
}

// trips are the trips some steps were made on, the last ones first, as the
// steps are.
func trips(steps []step) []trip {
	type walk struct {
		trip
		first, last time.Time // of its steps
	}
	var all []*walk
	on := map[int64]*walk{} // each person's, as far back as we are
	for _, t := range steps {
		w := on[t.user]
		if w == nil || w.first.Sub(t.at) >= tripGap {
			w = &walk{last: t.at, first: t.at.Add(2 * stopGap)}
			on[t.user], all = w, append(all, w)
		}
		if w.first.Sub(t.at) > stopGap {
			w.trip = append(w.trip, nil)
		}
		w.trip[len(w.trip)-1] = append(w.trip[len(w.trip)-1], t.thing)
		w.first = t.at
	}
	var out []trip
	for _, w := range all {
		if w.last.Sub(w.first) >= tripMin {
			slices.Reverse(w.trip)
			out = append(out, w.trip)
		}
	}
	return out
}

// shopOrder is everything trips passed, in the order most of them passed
// it in. It starts from the last trip, puts what each one before adds next
// to what it was next to there, and then moves each thing to where the
// fewest trips disagree, until none does better elsewhere. Of two places
// that as many disagree with, the one that the last trips agree with wins.
func shopOrder(trips []trip) []string {
	number := map[string]int{}
	var things []string
	last := 0 // how many are of the last trip
	for i, t := range trips {
		for _, stop := range t {
			for _, thing := range stop {
				if _, ok := number[thing]; !ok {
					number[thing] = len(things)
					things = append(things, thing)
				}
			}
		}
		if i == 0 {
			last = len(things)
		}
	}
	// both is how many of the last trips had one and the other, before on how
	// many of those the one came first, and lately whether it did on the last
	// that says.
	both, before, lately := make([][]int, len(things)), make([][]int, len(things)), make([][]int, len(things))
	for i := range things {
		both[i], before[i], lately[i] = make([]int, len(things)), make([]int, len(things)), make([]int, len(things))
	}
	for _, t := range trips {
		at := map[int]int{} // the stop each thing was first ticked at
		for i, stop := range slices.Backward(t) {
			for _, thing := range stop {
				at[number[thing]] = i
			}
		}
		for a, i := range at {
			for b, j := range at {
				if a >= b || both[a][b] == pairTrips {
					continue
				}
				both[a][b]++
				first, second := a, b
				switch {
				case i == j:
					continue
				case i > j:
					first, second = b, a
				}
				if before[a][b]+before[b][a] == 0 {
					lately[first][second] = 1
				}
				before[first][second]++
			}
		}
	}

	// put adds a thing where the fewest trips disagree: at, if nowhere is
	// better. Else it's right after what it follows, or, following
	// nothing, right before what it's ahead of.
	put := func(order []int, thing, at int) []int {
		wrong := 0             // trips that would have it elsewhere, more than for the first place
		wrongs := []int{wrong} // by place
		for _, o := range order {
			// All of the last trips together don't outweigh one more.
			wrong += (before[thing][o]-before[o][thing])*len(things) + lately[thing][o] - lately[o][thing]
			wrongs = append(wrongs, wrong)
		}
		least := slices.Min(wrongs)
		if at < 0 || wrongs[at] > least {
			at = slices.Index(wrongs, least)
			if at == 0 {
				for at+1 < len(wrongs) && wrongs[at+1] == least {
					at++
				}
			}
		}
		return slices.Insert(order, at, thing)
	}
	var order []int
	for i := range things {
		at := -1
		if i < last {
			at = i
		}
		order = put(order, i, at)
	}
	for moved := true; moved; {
		moved = false
		for i := range things {
			at := slices.Index(order, i)
			order = put(slices.Delete(order, at, at+1), i, at)
			moved = moved || order[at] != i
		}
	}
	out := make([]string, len(order))
	for i, o := range order {
		out[i] = things[o]
	}
	return out
}
