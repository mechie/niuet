package lists

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/house"
)

var alex, sam = house.By{User: 1}, house.By{User: 2}

// newStore is a house with Alex and Sam, whose clock moves on a minute
// each time it's read.
func newStore(t *testing.T) *Store {
	t.Helper()
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	h := &house.House{DB: dbtest.Migrated(t), Now: func() time.Time { now = now.Add(time.Minute); return now }}
	for _, name := range []string{"Alex", "Sam"} {
		if _, err := h.EnsureUser(t.Context(), strings.ToLower(name)+"@example.com", name); err != nil {
			t.Fatal(err)
		}
	}
	return &Store{House: h}
}

// newList makes a list with these things on it, added by Alex.
func (s *Store) with(t *testing.T, name string, texts ...string) int64 {
	t.Helper()
	id, _, err := s.NewList(t.Context(), alex, name)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range texts {
		did(t)(s.AddItem(t.Context(), alex, id, text))
	}
	return id
}

// did fails the test unless something was done.
func did(t *testing.T) func(int64, error) int64 {
	t.Helper()
	return func(action int64, err error) int64 {
		t.Helper()
		if err != nil || action == 0 {
			t.Fatalf("action %d, %v", action, err)
		}
		return action
	}
}

// reads is a list as it's read: "Eggs Alex, Milk Sam | Bread Alex", the
// ticked ones last.
func (s *Store) reads(t *testing.T, id int64) string {
	t.Helper()
	_, all, err := s.List(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	texts := func(all []Item) string {
		var out []string
		for _, i := range all {
			out = append(out, i.Text+" "+i.By)
		}
		return strings.Join(out, ", ")
	}
	open, ticked := split(all)
	return strings.TrimSpace(texts(open) + " | " + texts(ticked))
}

func (s *Store) want(t *testing.T, id int64, want string) {
	t.Helper()
	if got := s.reads(t, id); got != want {
		t.Errorf("the list reads %q, want %q", got, want)
	}
}

// find is the ID of the item of a list that says text.
func (s *Store) find(t *testing.T, list int64, text string) int64 {
	t.Helper()
	_, all, err := s.List(t.Context(), list)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range all {
		if i.Text == text {
			return i.ID
		}
	}
	t.Fatalf("no %s on the list", text)
	return 0
}

func (s *Store) undo(t *testing.T, action int64) {
	t.Helper()
	did(t)(s.House.Undo(t.Context(), alex, action))
}

func refuses(t *testing.T, err error, msg string) {
	t.Helper()
	var v *house.ValidationError
	if !errors.As(err, &v) || v.Msg != msg {
		t.Errorf("got %v, want %s", err, msg)
	}
}

func TestTick(t *testing.T) {
	s := newStore(t)
	id := s.with(t, "Market", "Eggs", "Milk", "Bread")
	eggs, milk := s.find(t, id, "Eggs"), s.find(t, id, "Milk")
	did(t)(s.Tick(t.Context(), alex, id, milk, true))
	did(t)(s.Tick(t.Context(), sam, id, eggs, true))
	s.want(t, id, "Bread Alex | Eggs Alex, Milk Alex") // the last ticked first
	if again, err := s.Tick(t.Context(), alex, id, eggs, true); again != 0 || err != nil {
		t.Errorf("ticked twice: %d, %v", again, err)
	}
	if l, _, _ := s.List(t.Context(), id); l.Open != 1 {
		t.Errorf("%d to do", l.Open)
	}
	did(t)(s.Tick(t.Context(), alex, id, eggs, false))
	s.want(t, id, "Eggs Alex, Bread Alex | Milk Alex") // where it was
	if again, err := s.Tick(t.Context(), alex, id, eggs, false); again != 0 || err != nil {
		t.Errorf("unticked twice: %d, %v", again, err)
	}
	var by int64
	if err := s.House.DB.QueryRow(`SELECT ticked_by FROM lists_items WHERE id = ?`, milk).Scan(&by); err != nil || by != 1 {
		t.Errorf("ticked by %d, %v", by, err)
	}
	if _, err := s.Tick(t.Context(), alex, id, 99, true); !errors.Is(err, house.ErrNotFound) {
		t.Errorf("no such item: %v", err)
	}
}

// The clock of newStore moves on a minute with each action.
func TestLateTick(t *testing.T) {
	s := newStore(t)
	id := s.with(t, "Market", "Eggs", "Milk")
	eggs := s.find(t, id, "Eggs")
	late := func(want bool, by house.By, on bool, ago time.Duration) {
		t.Helper()
		if action, err := s.LateTick(t.Context(), by, id, eggs, on, ago); err != nil || (action != 0) != want {
			t.Errorf("action %d, %v", action, err)
		}
	}
	late(false, alex, true, time.Hour) // from before it was there
	did(t)(s.Tick(t.Context(), sam, id, eggs, true))
	did(t)(s.AddItem(t.Context(), sam, id, "eggs")) // needed again
	late(false, alex, true, 2*time.Minute)          // from before that
	s.want(t, id, "Milk Alex, Eggs Sam |")
	did(t)(s.AddItem(t.Context(), alex, id, "Bread"))
	bread := s.find(t, id, "Bread")
	if action, err := s.LateTick(t.Context(), alex, id, bread, true, 2*time.Minute); err != nil || action != 0 {
		t.Errorf("after one's own, from another phone: action %d, %v", action, err)
	}
	late(true, alex, true, 0)
	if _, err := s.House.DB.Exec(`INSERT INTO oauth_grants (id, user_id, name, token_tail, scope, resource, created_at, expires_at)
		VALUES (1, 1, 'x', 'x', 's', 'r', '2026-01-01T00:00:00Z', '9999-12-31T23:59:59Z')`); err != nil {
		t.Fatal(err)
	}
	did(t)(s.AddItem(t.Context(), house.By{User: 1, Grant: 1}, id, "Eggs")) // Alex's assistant
	late(false, alex, true, 2*time.Minute)
	late(true, alex, true, -time.Hour)
}

// The phone still showed the item where it was.
func TestLateTickMoved(t *testing.T) {
	s := newStore(t)
	market, tools := s.with(t, "Market", "Tape", "Milk"), s.with(t, "Hardware store")
	tape := s.find(t, market, "Tape")
	did(t)(s.EditItem(t.Context(), sam, market, tape, "Tape", tools))
	if action, err := s.LateTick(t.Context(), alex, market, tape, true, 2*time.Minute); err != nil || action != 0 {
		t.Errorf("from before it was moved: action %d, %v", action, err)
	}
	ticked := did(t)(s.LateTick(t.Context(), alex, market, tape, true, 0))
	s.want(t, tools, "| Tape Alex")
	if act, _ := s.House.Action(t.Context(), ticked); act.Subject != "Tape (Hardware store)" {
		t.Errorf("the history says %s", act.Subject)
	}
	did(t)(s.Delete(t.Context(), sam, market))
	did(t)(s.LateTick(t.Context(), alex, market, tape, false, 0)) // the phone doesn't know yet
	s.want(t, tools, "Tape Alex |")
}

// An item another is moved onto keeps a tick on its way, unless the move
// puts it back; then it's by who added the other.
func TestMovedOnto(t *testing.T) {
	s := newStore(t)
	market, diy := s.with(t, "Market"), s.with(t, "DIY")
	did(t)(s.PutItem(t.Context(), sam, diy, "rice"))
	did(t)(s.AddItem(t.Context(), alex, market, "Rice"))
	rice := s.find(t, market, "Rice")
	move := func() {
		t.Helper()
		if _, _, err := s.Update(t.Context(), alex, Update{Move: []Move{{From: "DIY", To: "Market", Items: []string{"rice"}}}}); err != nil {
			t.Fatal(err)
		}
	}
	move()
	s.want(t, market, "Rice Alex |")
	did(t)(s.LateTick(t.Context(), alex, market, rice, true, 2*time.Minute))
	did(t)(s.PutItem(t.Context(), sam, diy, "rice"))
	move()
	s.want(t, market, "Rice Sam |")
	if action, err := s.LateTick(t.Context(), alex, market, rice, true, 2*time.Minute); err != nil || action != 0 {
		t.Errorf("a tick from before it was put back: action %d, %v", action, err)
	}
}

// What's done now is after all there is, also when the server's clock has
// been put back.
func TestClockBack(t *testing.T) {
	s := newStore(t)
	id := s.with(t, "Market", "Eggs", "Milk")
	eggs, milk := s.find(t, id, "Eggs"), s.find(t, id, "Milk")
	did(t)(s.Tick(t.Context(), alex, id, eggs, true))
	back := s.House.Now().Add(-time.Hour)
	s.House.Now = func() time.Time { return back }
	did(t)(s.Tick(t.Context(), alex, id, milk, true))
	did(t)(s.AddItem(t.Context(), sam, id, "Eggs"))
	did(t)(s.Tick(t.Context(), sam, id, milk, false))
	s.want(t, id, "Milk Alex, Eggs Sam |")
}

func TestLateAdd(t *testing.T) {
	s := newStore(t)
	id := s.with(t, "Market", "Milk")
	late := func(want bool, text string, ago time.Duration) {
		t.Helper()
		if action, err := s.LateAdd(t.Context(), alex, id, "", text, ago); err != nil || (action != 0) != want {
			t.Errorf("action %d, %v", action, err)
		}
	}
	late(true, "Eggs", time.Hour)
	late(false, "eggs", time.Hour) // sent twice
	did(t)(s.Tick(t.Context(), sam, id, s.find(t, id, "Eggs"), true))
	late(false, "Eggs", 2*time.Minute) // from before that
	s.want(t, id, "Milk Alex | Eggs Alex")
	late(true, "Eggs", 0) // needed again
	s.want(t, id, "Milk Alex, Eggs Alex |")

	did(t)(s.Tick(t.Context(), sam, id, s.find(t, id, "Eggs"), true))
	did(t)(s.Clear(t.Context(), sam, id))
	late(false, "eggs", 3*time.Minute) // they had it by then
	other := s.with(t, "Hardware")
	if action, err := s.LateAdd(t.Context(), alex, other, "", "Eggs", 2*time.Minute); err != nil || action == 0 {
		t.Errorf("on another list: action %d, %v", action, err)
	}
	late(true, "Eggs", 0)
	did(t)(s.RemoveItem(t.Context(), sam, id, s.find(t, id, "Eggs")))
	late(true, "Eggs", 2*time.Minute) // which nobody bought

	did(t)(s.Archive(t.Context(), sam, id))
	var refused *house.ValidationError
	if _, err := s.LateAdd(t.Context(), alex, id, "", "Bread", time.Minute); !errors.As(err, &refused) {
		t.Errorf("on an archived list: %v", err)
	}
}

// One sent again because its answer was lost does nothing, whatever has
// become of it since.
func TestAddReceived(t *testing.T) {
	s := newStore(t)
	id := s.with(t, "Market")
	did(t)(s.LateAdd(t.Context(), alex, id, "k1", "Egs", 0))
	did(t)(s.EditItem(t.Context(), sam, id, s.find(t, id, "Egs"), "Eggs", id))
	unchanged(t)(s.LateAdd(t.Context(), alex, id, "k1", "Egs", time.Hour))
	s.want(t, id, "Eggs Alex |")
	// Nor when it had nothing to add the first time, or was refused.
	unchanged(t)(s.LateAdd(t.Context(), alex, id, "k2", "eggs", time.Hour))
	did(t)(s.Tick(t.Context(), sam, id, s.find(t, id, "Eggs"), true))
	unchanged(t)(s.LateAdd(t.Context(), alex, id, "k2", "eggs", 0))
	s.want(t, id, "| Eggs Alex")
	did(t)(s.Archive(t.Context(), sam, id))
	if _, err := s.LateAdd(t.Context(), alex, id, "k3", "Milk", 0); err == nil {
		t.Error("added to an archived list")
	}
	unchanged(t)(s.LateAdd(t.Context(), alex, id, "k1", "Egs", 0))
	did(t)(s.Unarchive(t.Context(), sam, id))
	did(t)(s.LateAdd(t.Context(), alex, id, "k3", "Milk", 0))
}

// What waited is in the order it was done in, not the one it came in.
func TestLateTogether(t *testing.T) {
	s := newStore(t)
	id := s.with(t, "Market", "Milk")
	milk := s.find(t, id, "Milk")
	if _, err := s.House.DB.Exec(`UPDATE actions SET at = '2020-01-01T00:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	did(t)(s.LateTick(t.Context(), alex, id, milk, true, time.Hour))
	s.want(t, id, "| Milk Alex")
	if action, err := s.LateAdd(t.Context(), sam, id, "", "Milk", 90*time.Minute); err != nil || action != 0 {
		t.Errorf("wanted before it was ticked: action %d, %v", action, err)
	}
	did(t)(s.LateAdd(t.Context(), sam, id, "", "Milk", 30*time.Minute))
	s.want(t, id, "Milk Sam |")
}

// Two phones without signal, whose changes come in another order than they
// were made in.
func TestLateFromTwoPhones(t *testing.T) {
	s := newStore(t)
	id := s.with(t, "Market", "Eggs")
	eggs := s.find(t, id, "Eggs")
	if _, err := s.House.DB.Exec(`UPDATE actions SET at = '2020-01-01T00:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	did(t)(s.LateTick(t.Context(), alex, id, eggs, true, 5*time.Hour))

	// Needed again, then bought: the later one comes last.
	did(t)(s.LateAdd(t.Context(), alex, id, "", "Eggs", 4*time.Hour))
	s.want(t, id, "Eggs Alex |")
	did(t)(s.LateTick(t.Context(), sam, id, eggs, true, 3*time.Hour))
	s.want(t, id, "| Eggs Alex")
	// Sent again, as when no answer came: the clock is a minute on.
	if action, err := s.LateTick(t.Context(), sam, id, eggs, true, 3*time.Hour+55*time.Second); err != nil || action != 0 {
		t.Errorf("the same tick: action %d, %v", action, err)
	}

	// The later one comes first, on what's ticked already.
	unchanged(t)(s.LateTick(t.Context(), sam, id, eggs, true, time.Hour))
	if action, err := s.LateAdd(t.Context(), alex, id, "", "Eggs", 2*time.Hour); err != nil || action != 0 {
		t.Errorf("needed before it was bought: action %d, %v", action, err)
	}
	if action, err := s.LateTick(t.Context(), sam, id, eggs, true, 2*time.Hour); err != nil || action != 0 {
		t.Errorf("ticked before it was: action %d, %v", action, err)
	}
	s.want(t, id, "| Eggs Alex")
	did(t)(s.LateAdd(t.Context(), alex, id, "", "Eggs", 30*time.Minute))
	s.want(t, id, "Eggs Alex |")

	// So does one with signal, from a page that hadn't kept up.
	did(t)(s.LateTick(t.Context(), alex, id, eggs, true, 20*time.Minute))
	unchanged(t)(s.Tick(t.Context(), sam, id, eggs, true))
	if action, err := s.LateAdd(t.Context(), alex, id, "", "Eggs", 10*time.Minute); err != nil || action != 0 {
		t.Errorf("needed before it was bought with signal: action %d, %v", action, err)
	}
	s.want(t, id, "| Eggs Alex")
	did(t)(s.AddItem(t.Context(), alex, id, "Eggs"))

	// Only what waited says when it was done.
	var waited bool
	if err := s.House.DB.QueryRow(`SELECT made_at IS NOT NULL FROM actions WHERE id = ?`, did(t)(s.Tick(t.Context(), sam, id, eggs, true))).Scan(&waited); err != nil || waited {
		t.Errorf("what didn't wait says it did: %v", err)
	}
}

// unchanged checks that a change was none, so not in the history either.
func unchanged(t *testing.T) func(int64, error) {
	t.Helper()
	return func(action int64, err error) {
		t.Helper()
		if err != nil || action != 0 {
			t.Errorf("action %d, %v", action, err)
		}
	}
}

// What's still needed was said to be so later than a tick that comes after.
func TestLateWanted(t *testing.T) {
	s := newStore(t)
	id := s.with(t, "Market")
	added := did(t)(s.LateAdd(t.Context(), alex, id, "", "Eggs", 9*time.Hour))
	eggs := s.find(t, id, "Eggs")
	unchanged(t)(s.LateAdd(t.Context(), alex, id, "", "eggs", 7*time.Hour))
	unchanged(t)(s.LateAdd(t.Context(), alex, id, "", "eggs", 9*time.Hour)) // which doesn't make it any earlier
	unchanged(t)(s.LateTick(t.Context(), sam, id, eggs, true, 8*time.Hour))
	unchanged(t)(s.LateTick(t.Context(), alex, id, eggs, false, 5*time.Hour))
	unchanged(t)(s.LateTick(t.Context(), sam, id, eggs, true, 6*time.Hour))
	s.want(t, id, "Eggs Alex |")

	// None of which is in the way of an undo.
	s.undo(t, added)
	s.want(t, id, "|")
	did(t)(s.LateAdd(t.Context(), alex, id, "", "Eggs", 5*time.Hour))
	eggs = s.find(t, id, "Eggs")

	did(t)(s.LateTick(t.Context(), sam, id, eggs, true, 4*time.Hour))
	done, action, err := s.Update(t.Context(), sam, Update{Tick: []On{{List: "Market", Items: []string{"Eggs"}}}})
	if err != nil || action != 0 || len(done) != 1 || done[0].Kind != "" {
		t.Errorf("ticked again by an assistant: %+v, action %d, %v", done, action, err)
	}
	unchanged(t)(s.LateAdd(t.Context(), alex, id, "", "Eggs", 3*time.Hour))
	s.want(t, id, "| Eggs Alex")
	var left int
	if err := s.House.DB.QueryRow(`SELECT count(*) FROM actions a WHERE NOT EXISTS (SELECT 1 FROM change_log WHERE action_id = a.id)`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d actions that changed nothing, %v", left, err)
	}

	// Nor once it's cleared.
	cleared := did(t)(s.Clear(t.Context(), sam, id))
	unchanged(t)(s.LateAdd(t.Context(), alex, id, "", "Eggs", 3*time.Hour))
	s.want(t, id, "|")
	s.undo(t, cleared)

	// Cleared, but that was undone.
	clear := did(t)(s.Clear(t.Context(), sam, id))
	s.undo(t, clear)
	did(t)(s.Tick(t.Context(), sam, id, eggs, false))
	did(t)(s.RemoveItem(t.Context(), sam, id, eggs))
	did(t)(s.LateAdd(t.Context(), alex, id, "", "Eggs", 3*time.Hour))
}

func TestAddItem(t *testing.T) {
	s := newStore(t)
	id := s.with(t, "Market", "  Eggs ", "Milk")
	unchanged(t)(s.AddItem(t.Context(), sam, id, "eggs"))
	s.want(t, id, "Eggs Alex, Milk Alex |") // added twice, it's there once
	did(t)(s.Tick(t.Context(), alex, id, s.find(t, id, "Eggs"), true))
	back := did(t)(s.AddItem(t.Context(), sam, id, "éggs!"))
	s.want(t, id, "Milk Alex, Eggs Sam |") // put back at the end, by who asked for it
	s.undo(t, back)
	s.want(t, id, "Milk Alex | Eggs Alex")
	_, err := s.AddItem(t.Context(), alex, id, " ")
	refuses(t, err, "lists.error.item")
	if _, err := s.AddItem(t.Context(), alex, 99, "Eggs"); !errors.Is(err, house.ErrNotFound) {
		t.Errorf("no such list: %v", err)
	}
	// What's only marks is told apart by them.
	did(t)(s.AddItem(t.Context(), alex, id, "?"))
	did(t)(s.AddItem(t.Context(), alex, id, "!"))
	s.want(t, id, "Milk Alex, ? Alex, ! Alex | Eggs Alex")
}

func TestEditItem(t *testing.T) {
	s := newStore(t)
	market, tools := s.with(t, "Market", "Eggs", "Milk"), s.with(t, "Hardware store", "Nails")
	eggs := s.find(t, market, "Eggs")
	did(t)(s.EditItem(t.Context(), alex, market, eggs, "A dozen eggs", market))
	s.want(t, market, "A dozen eggs Alex, Milk Alex |")
	moved := did(t)(s.EditItem(t.Context(), sam, market, eggs, "Eggs", tools))
	s.want(t, market, "Milk Alex |")
	s.want(t, tools, "Nails Alex, Eggs Alex |")
	if act, _ := s.House.Action(t.Context(), moved); act.Kind != "item.move" || act.Subject != "Eggs (Hardware store)" {
		t.Errorf("%s %s", act.Kind, act.Subject)
	}
	s.undo(t, moved)
	s.want(t, market, "A dozen eggs Alex, Milk Alex |")

	_, err := s.EditItem(t.Context(), alex, market, eggs, "milk", market)
	refuses(t, err, "lists.error.there")
	_, err = s.EditItem(t.Context(), alex, market, eggs, "nails", tools)
	refuses(t, err, "lists.error.there")
	_, err = s.EditItem(t.Context(), alex, market, eggs, "", market)
	refuses(t, err, "lists.error.item")
	if _, err := s.EditItem(t.Context(), alex, market, eggs, "Eggs", 99); !errors.Is(err, house.ErrNotFound) {
		t.Errorf("no such list: %v", err)
	}
	if same, err := s.EditItem(t.Context(), alex, market, eggs, "a dozen eggs", market); same == 0 || err != nil {
		t.Errorf("its own name in small letters: %d, %v", same, err)
	}
	removed := did(t)(s.RemoveItem(t.Context(), alex, market, eggs))
	s.want(t, market, "Milk Alex |")
	s.undo(t, removed)
	s.want(t, market, "a dozen eggs Alex, Milk Alex |")
}

// Undoing never leaves something on a list twice.
func TestUndoTwice(t *testing.T) {
	s := newStore(t)
	market, tools := s.with(t, "Market", "Eggs"), s.with(t, "Hardware store")
	eggs := s.find(t, market, "Eggs")
	for name, do := range map[string]func() (int64, error){
		"removed": func() (int64, error) { return s.RemoveItem(t.Context(), alex, market, eggs) },
		"edited":  func() (int64, error) { return s.EditItem(t.Context(), alex, market, eggs, "Flour", market) },
		"moved":   func() (int64, error) { return s.EditItem(t.Context(), alex, market, eggs, "Eggs", tools) },
	} {
		action := did(t)(do())
		again := did(t)(s.AddItem(t.Context(), sam, market, "eggs"))
		if _, err := s.House.Undo(t.Context(), alex, action); !errors.Is(err, house.ErrChanged) {
			t.Errorf("%s, and there again: %v", name, err)
		}
		s.undo(t, again)
		s.undo(t, action)
		s.want(t, market, "Eggs Alex |")
	}
}

// Two ticked within a second are still one after the other.
func TestTickOrder(t *testing.T) {
	s := newStore(t)
	id := s.with(t, "Market", "Eggs", "Milk")
	now := time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)
	s.House.Now = func() time.Time { now = now.Add(20 * time.Millisecond); return now }
	did(t)(s.Tick(t.Context(), alex, id, s.find(t, id, "Eggs"), true))
	did(t)(s.Tick(t.Context(), alex, id, s.find(t, id, "Milk"), true))
	s.want(t, id, "| Milk Alex, Eggs Alex")
}

func TestLists(t *testing.T) {
	s := newStore(t)
	market, tools := s.with(t, "Market", "Eggs", "Milk"), s.with(t, "Hardware store")
	names := func(archived bool) string {
		all, err := s.Lists(t.Context(), archived)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, l := range all {
			out = append(out, l.Name)
		}
		return strings.Join(out, ", ")
	}
	want := func(used, archived string) {
		t.Helper()
		if u, a := names(false), names(true); u != used || a != archived {
			t.Errorf("lists %q and archived %q, want %q and %q", u, a, used, archived)
		}
	}
	want("Market, Hardware store", "")
	if id, action, err := s.NewList(t.Context(), sam, "márket"); id != market || action != 0 || err != nil {
		t.Errorf("one that's there: %d, %d, %v", id, action, err)
	}
	did(t)(s.Archive(t.Context(), alex, market))
	want("Hardware store", "Market")
	id, action, err := s.NewList(t.Context(), sam, " market ")
	did(t)(action, err)
	if act, _ := s.House.Action(t.Context(), action); id != market || act.Kind != "list.unarchive" || act.Subject != "Market" {
		t.Errorf("list %d, %s %s", id, act.Kind, act.Subject)
	}
	did(t)(s.Archive(t.Context(), alex, market))
	did(t)(s.Unarchive(t.Context(), alex, market))
	want("Market, Hardware store", "")
	s.want(t, market, "Eggs Alex, Milk Alex |")

	did(t)(s.Rename(t.Context(), alex, market, "Supermarket"))
	did(t)(s.Rename(t.Context(), alex, market, "supermarket"))
	want("supermarket, Hardware store", "")
	_, err = s.Rename(t.Context(), alex, market, "hardware  store")
	refuses(t, err, "lists.error.taken")
	_, err = s.Rename(t.Context(), alex, market, "")
	refuses(t, err, "lists.error.name")
	_, _, err = s.NewList(t.Context(), alex, "\n")
	refuses(t, err, "lists.error.name")

	did(t)(s.Tick(t.Context(), alex, market, s.find(t, market, "Eggs"), true))
	cleared := did(t)(s.Clear(t.Context(), alex, market))
	s.want(t, market, "Milk Alex |")
	if act, _ := s.House.Action(t.Context(), cleared); act.Subject != "supermarket" {
		t.Errorf("cleared %s", act.Subject)
	}
	s.undo(t, cleared)
	s.want(t, market, "Milk Alex | Eggs Alex")
	gone := did(t)(s.Delete(t.Context(), alex, market))
	want("Hardware store", "")
	s.undo(t, gone)
	want("supermarket, Hardware store", "")
	s.want(t, market, "Milk Alex | Eggs Alex")

	// Nor can undoing a rename take a name that's another's by now.
	renamed := did(t)(s.Rename(t.Context(), alex, market, "Greengrocer"))
	s.with(t, "Súpermarket")
	if _, err := s.House.Undo(t.Context(), alex, renamed); !errors.Is(err, house.ErrChanged) {
		t.Errorf("a second supermarket: %v", err)
	}

	// A number isn't given out twice.
	did(t)(s.Delete(t.Context(), alex, tools))
	if id := s.with(t, "Pharmacy"); id <= tools {
		t.Errorf("list %d after %d", id, tools)
	}
	for _, do := range []func(id int64) (int64, error){
		func(id int64) (int64, error) { return s.Delete(t.Context(), alex, id) },
		func(id int64) (int64, error) { return s.Rename(t.Context(), alex, id, "Garden") },
	} {
		if _, err := do(tools); !errors.Is(err, house.ErrNotFound) {
			t.Errorf("one that's gone: %v", err)
		}
	}
}
