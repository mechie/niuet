package notes

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n/i18ntest"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/web/webtest"
)

func TestPages(t *testing.T)    { webtest.CheckPages(t, webtest.New(t, Section()).App) }
func TestMessages(t *testing.T) { i18ntest.Check(t, Messages) }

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

func (s *Store) add(t *testing.T, d Details, title, text string) int64 {
	t.Helper()
	id, action, err := s.Add(t.Context(), alex, d, Content{title, text})
	if err != nil || action == 0 {
		t.Fatalf("action %d, %v", action, err)
	}
	return id
}

// kind is an action's kind and subject.
func (s *Store) kind(t *testing.T, action int64, err error) string {
	t.Helper()
	if err != nil || action == 0 {
		t.Fatalf("action %d, %v", action, err)
	}
	a, err := s.House.Action(t.Context(), action)
	if err != nil {
		t.Fatal(err)
	}
	return a.Kind + " " + a.Subject
}

func (s *Store) want(t *testing.T, id int64, version int, title, text, by string) {
	t.Helper()
	n, err := s.Note(t.Context(), id, 0)
	if err != nil || n.Number != version || n.Current != version || n.Title != title || n.Text != text || n.By != by {
		t.Errorf("%+v, %v", n, err)
	}
}

func TestVersions(t *testing.T) {
	s := newStore(t)
	id := s.add(t, Details{}, " Plants ", "Fern every two days.\r\n")
	s.want(t, id, 1, "Plants", "Fern every two days.", "Alex")
	to := func(text string) func(*Details, *Content) { return func(_ *Details, c *Content) { c.Text = text } }
	second, err := s.Edit(t.Context(), sam, id, 1, to("Fern every three days."))
	if got := s.kind(t, second, err); got != "note.edit Plants" {
		t.Error(got)
	}
	s.want(t, id, 2, "Plants", "Fern every three days.", "Sam")
	if same, err := s.Edit(t.Context(), alex, id, 2, to("Fern every three days. ")); same != 0 || err != nil {
		t.Errorf("as it was: %d, %v", same, err)
	}
	for _, base := range []int{0, 1, 3} {
		if _, err := s.Edit(t.Context(), alex, id, base, to("Never.")); !errors.Is(err, house.ErrChanged) {
			t.Errorf("from version %d: %v", base, err)
		}
	}
	back, err := s.Restore(t.Context(), alex, id, 1)
	if got := s.kind(t, back, err); got != "note.restore Plants" {
		t.Error(got)
	}
	s.want(t, id, 3, "Plants", "Fern every two days.", "Alex")
	if same, err := s.Restore(t.Context(), alex, id, 1); same != 0 || err != nil {
		t.Errorf("restoring it twice did %d, %v", same, err)
	}
	if same, err := s.Restore(t.Context(), alex, id, 3); same != 0 || err != nil {
		t.Errorf("the newest again: %d, %v", same, err)
	}
	if n, err := s.Note(t.Context(), id, 2); err != nil || n.Number != 2 || n.Current != 3 || n.Text != "Fern every three days." {
		t.Errorf("%+v, %v", n, err)
	}
	all, err := s.Versions(t.Context(), id)
	if err != nil || len(all) != 3 || all[0].Number != 3 || all[2].Number != 1 {
		t.Errorf("%+v, %v", all, err)
	}
	if _, err := s.House.Undo(t.Context(), alex, second); !errors.Is(err, house.ErrChanged) {
		t.Errorf("undoing the second from under the third: %v", err)
	}
	if _, err := s.House.Undo(t.Context(), alex, back); err != nil {
		t.Error(err)
	}
	s.want(t, id, 2, "Plants", "Fern every three days.", "Sam")
	// What comes next isn't the third again, which an edit may have
	// started from.
	next, err := s.Edit(t.Context(), alex, id, 2, to("Fern on Sundays."))
	if got := s.kind(t, next, err); got != "note.edit Plants" {
		t.Error(got)
	}
	s.want(t, id, 4, "Plants", "Fern on Sundays.", "Alex")
	if _, err := s.Edit(t.Context(), sam, id, 3, to("Never.")); !errors.Is(err, house.ErrChanged) {
		t.Errorf("from the one undone: %v", err)
	}
	if _, err := s.House.Undo(t.Context(), alex, next); err != nil {
		t.Error(err)
	}

	gone, err := s.Delete(t.Context(), alex, id)
	if got := s.kind(t, gone, err); got != "note.delete Plants" {
		t.Error(got)
	}
	for _, try := range []func() error{
		func() error { _, err := s.Note(t.Context(), id, 0); return err },
		func() error { _, err := s.Versions(t.Context(), id); return err },
		func() error { _, err := s.Delete(t.Context(), alex, id); return err },
		func() error { _, err := s.Restore(t.Context(), alex, id, 1); return err },
		func() error { _, err := s.Edit(t.Context(), alex, id, 2, to("")); return err },
	} {
		if err := try(); !errors.Is(err, house.ErrNotFound) {
			t.Errorf("one that's gone: %v", err)
		}
	}
	if _, err := s.House.Undo(t.Context(), alex, gone); err != nil {
		t.Error(err)
	}
	s.want(t, id, 2, "Plants", "Fern every three days.", "Sam")
	if _, err := s.Note(t.Context(), id, 4); !errors.Is(err, house.ErrNotFound) {
		t.Errorf("no such version: %v", err)
	}
}

func TestDetails(t *testing.T) {
	s := newStore(t)
	id := s.add(t, Details{}, "Plants", "Fern.")
	set := func(d Details) string {
		t.Helper()
		action, err := s.Edit(t.Context(), alex, id, 0, func(was *Details, _ *Content) { *was = d })
		return s.kind(t, action, err)
	}
	for _, tc := range []struct {
		d    Details
		want string
	}{
		{Details{Pinned: true}, "note.pin Plants"},
		{Details{Pinned: true, Colour: "teal"}, "note.edit Plants"},
		{Details{Colour: "teal"}, "note.unpin Plants"},
		{Details{Archived: true, Colour: "teal"}, "note.archive Plants"},
		{Details{Pinned: true}, "note.unarchive Plants"},
	} {
		if got := set(tc.d); got != tc.want {
			t.Errorf("%+v: %s", tc.d, got)
		}
		if n, _ := s.Note(t.Context(), id, 0); n.Details != tc.d || n.Current != 1 {
			t.Errorf("%+v", n)
		}
	}
	action, err := s.Edit(t.Context(), alex, id, 1, func(d *Details, c *Content) { d.Pinned, c.Text = false, "Two ferns." })
	if got := s.kind(t, action, err); got != "note.edit Plants" {
		t.Errorf("with a new text: %s", got)
	}
	refuses(t, "error.choice", func() error {
		_, err := s.Edit(t.Context(), alex, id, 0, func(d *Details, _ *Content) { d.Colour = "red" })
		return err
	})
	refuses(t, "error.choice", func() error {
		_, _, err := s.Add(t.Context(), alex, Details{Colour: "red"}, Content{Title: "x"})
		return err
	})
}

func refuses(t *testing.T, msg string, do func() error) {
	t.Helper()
	var v *house.ValidationError
	if err := do(); !errors.As(err, &v) || v.Msg != msg {
		t.Errorf("got %v, want %s", err, msg)
	}
}

// A note without a title takes its first line for one.
func TestNoTitle(t *testing.T) {
	exact := strings.Repeat("é", 60)
	for _, tc := range []struct{ in, title, text string }{
		{"Spare key\n\nUnder the gnome.", "Spare key", "Under the gnome."},
		{"Spare key", "Spare key", ""},
		{exact + "\nx", exact, "x"},
		{"- Tent\n- Stove", "Tent", "- Tent\n- Stove"},
		{"3. Pack & go\n4. Eat", "Pack & go", "3. Pack & go\n4. Eat"},
		{"**Paint** <the> shed\nGreen", "Paint <the> shed", "Green"},
		{"---\nx", "---", "x"},
		{"[Oven *manual*](https://example.com/oven)", "Oven manual", "[Oven *manual*](https://example.com/oven)"},
		{"See [the manual](https://example.com/oven)\nPage 12", "See the manual", "See [the manual](https://example.com/oven)\nPage 12"},
		{exact + "é", exact + "…", exact + "é"},
		{"The spare key is under the ugly gnome that we got from the neighbours\nx", "The spare key is under the ugly gnome that we got from the…", "The spare key is under the ugly gnome that we got from the neighbours\nx"},
	} {
		if c, err := (Content{Text: tc.in}).clean(); err != nil || c.Title != tc.title || c.Text != tc.text {
			t.Errorf("%q: %+v, %v", tc.in, c, err)
		}
	}
	refuses(t, "notes.error.empty", func() error { _, err := Content{Title: " ", Text: "\n"}.clean(); return err })
}

func TestFind(t *testing.T) {
	s := newStore(t)
	s.add(t, Details{}, "Plants", "Water the férn.")
	s.add(t, Details{Pinned: true}, "Games", "")
	s.add(t, Details{}, "Trip", "Tent")
	s.add(t, Details{}, "🪴", "")
	s.add(t, Details{Archived: true}, "Old plants", "")
	for _, tc := range []struct {
		text     string
		archived bool
		want     string
	}{
		{"", false, "Games, 🪴, Trip, Plants"},
		{"", true, "Old plants"},
		{"plant", false, "Plants"},
		{"FER wat", false, "Plants"},
		{"fern tent", false, ""},
		{" 🪴 ", false, "🪴"},
		{"🍋", false, ""},
	} {
		found, err := s.Find(t.Context(), tc.text, tc.archived)
		var titles []string
		for _, n := range found {
			titles = append(titles, n.Title)
		}
		if got := strings.Join(titles, ", "); err != nil || got != tc.want {
			t.Errorf("%q: %q, %v, want %q", tc.text, got, err, tc.want)
		}
	}
}

func TestExcerpt(t *testing.T) {
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{
		{"Two **coats** & <b>\nof [white](https://example.com)", 100, "Two coats & <b>\nof white"},
		{"- tent\n- stove\n\n> rain", 100, "• tent\n• stove\nrain"},
		{"3. Pack\n4. Go\n   - by train", 100, "3. Pack\n4. Go\n• by train"},
		{"1. One\n2. Two\n\nThen\n\n- three", 100, "1. One\n2. Two\nThen\n• three"},
		{"éééé", 4, "éééé"},
		{"ééé éé", 4, "ééé…"},
		{"", 4, ""},
	} {
		if got := excerpt(tc.in, tc.n); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.in, got, tc.want)
		}
	}
}

// An answer has the version its own change left, whatever someone else
// saves right after.
func TestAnswerIsOwn(t *testing.T) {
	s := newStore(t)
	id := s.add(t, Details{}, "Plants", "0")
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 40 {
			if _, err := s.Edit(t.Context(), sam, id, i+1, func(_ *Details, c *Content) { c.Text = strconv.Itoa(i + 1) }); err != nil {
				t.Error(err)
			}
		}
	})
	for i := range 40 {
		n, action, err := s.editNote(t.Context(), alex, id, 0, true, func(d *Details, _ *Content) { d.Pinned = i%2 == 0 })
		if err != nil {
			t.Fatal(err)
		}
		var by int // how many of Sam's were saved before
		if err := s.House.DB.QueryRow(`SELECT count(DISTINCT action_id) FROM change_log WHERE table_name = 'notes_versions' AND action_id < ?`, action).Scan(&by); err != nil {
			t.Fatal(err)
		}
		if n.Number != by || n.Pinned != (i%2 == 0) {
			t.Errorf("version %d of %d, pinned %v", n.Number, by, n.Pinned)
		}
	}
	wg.Wait()
}

func TestTools(t *testing.T) {
	s := newStore(t)
	call := func(tool, args string) (string, error) {
		t.Helper()
		for _, tl := range Tools(s.House, web.Caller{By: alex, Name: "Alex", URL: "https://niuet.example.ts.net"}) {
			if tl.Name == tool {
				return tl.Call(t.Context(), json.RawMessage(args))
			}
		}
		t.Fatalf("no tool %s", tool)
		return "", nil
	}
	says := func(tool, args, want string) {
		t.Helper()
		if got, err := call(tool, args); err != nil || got != want {
			t.Errorf("%s %s:\n%s\n%v\nwant:\n%s", tool, args, got, err, want)
		}
	}
	fails := func(tool, args, want string) {
		t.Helper()
		if got, err := call(tool, args); err == nil || err.Error() != want {
			t.Errorf("%s %s: %q\n%v\nwant:\n%s", tool, args, got, err, want)
		}
	}
	says("search_notes", `{}`, "No notes match.")
	says("save_note", `{"title": "Plants", "text": "Fern every **two** days."}`,
		"Saved note 1, Plants, for Alex: version 1.\nhttps://niuet.example.ts.net/notes/1\nAction 1: undo_action takes it back.")
	fails("save_note", `{"text": "Plants\nWater weekly."}`, "not saved: there's note 1, Plants. Change that one, or send again: true if they want another")
	says("save_note", `{"text": "Hallway is the warm white.", "pinned": true}`,
		"Saved note 2, Hallway is the warm white., for Alex: version 1, pinned.\nhttps://niuet.example.ts.net/notes/2\nAction 2: undo_action takes it back.")
	fails("save_note", `{"title": "plants!", "text": "Cactus."}`, "not saved: there's note 1, Plants. Change that one, or send again: true if they want another")
	fails("save_note", `{"note": 1, "text": "Fern every three days."}`, "say which version you're changing: read the note with search_notes first")
	fails("save_note", `{"note": 1, "title": "Ferns"}`, "say which version you're changing: read the note with search_notes first")
	says("save_note", `{"note": 1, "version": 1, "title": "Plants", "text": "Fern every three days."}`,
		"Changed note 1, Plants, for Alex: version 2.\nhttps://niuet.example.ts.net/notes/1\nAction 3: undo_action takes it back.")
	fails("save_note", `{"note": 1, "version": 1, "text": "Never."}`, "refused: someone has changed the note since. Read it again with search_notes, and make the change on that")
	says("save_note", `{"note": 2, "pinned": true}`, "Nothing changed: it was already so.")
	says("search_notes", `{}`, "Note 2: Hallway is the warm white. (pinned)\nNote 1: Plants | Fern every three days.\n")
	full := "Plants\nNote 1, version 2, last written by Alex on 2026-03-01\nhttps://niuet.example.ts.net/notes/1\n\nFern every three days."
	says("search_notes", `{"text": "fern"}`, full)
	says("search_notes", `{"text": "th"}`, "Note 2: Hallway is the warm white. (pinned)\nNote 1: Plants | Fern every three days.\n")
	says("search_notes", `{"note": 1}`, full)
	says("search_notes", `{"text": "cactus"}`, "No notes match.")
	says("save_note", `{"note": 1, "archived": true, "pinned": true}`,
		"Changed note 1, Plants, for Alex: pinned, archived.\nhttps://niuet.example.ts.net/notes/1\nAction 4: undo_action takes it back.")
	says("search_notes", `{"text": "fern"}`, "No notes match, but for 1 in the archive.")
	says("search_notes", `{"text": "fern", "archived": true}`, strings.Replace(full, "2026-03-01", "2026-03-01, pinned, archived", 1))
	says("search_notes", `{"text": "cactus", "archived": true}`, "No archived notes match.")
	fails("save_note", `{"title": "Plants"}`, "not saved: there's note 1, Plants, in the archive. Change that one, or send again: true if they want another")
	for _, args := range []string{`{"title": "Plants", "again": true}`, `{"title": "🪴"}`} {
		if _, err := call("save_note", args); err != nil {
			t.Error(err)
		}
	}
	fails("save_note", `{"title": "🪴"}`, "not saved: there's note 4, 🪴. Change that one, or send again: true if they want another")
	fails("save_note", `{"note": 2, "version": 1, "title": "PLANTS"}`, "not saved: there's note 3, Plants. Change that one, or send again: true if they want another")
	for _, args := range []string{ // its own, though another has it too; and once they say so
		`{"note": 3, "version": 1, "title": "plants"}`, `{"note": 3, "pinned": true}`, `{"note": 2, "version": 1, "title": "Plants", "again": true}`,
	} {
		if _, err := call("save_note", args); err != nil {
			t.Error(err)
		}
	}
	// Who hasn't read what a note says now isn't told its version.
	says("save_note", `{"note": 1, "archived": false, "version": 1}`,
		"Changed note 1, Plants, for Alex: pinned. Someone has changed its text since the version you read: read it again before you change that.\nhttps://niuet.example.ts.net/notes/1\nAction 10: undo_action takes it back.")
	says("save_note", `{"note": 1, "pinned": false}`, "Changed note 1, Plants, for Alex.\nhttps://niuet.example.ts.net/notes/1\nAction 11: undo_action takes it back.")
	says("save_note", `{"note": 1, "archived": true, "version": 2}`, "Changed note 1, Plants, for Alex: version 2, archived.\nhttps://niuet.example.ts.net/notes/1\nAction 12: undo_action takes it back.")
	says("save_note", `{"note": 1, "title": "Green plants", "version": 2}`, "Changed note 1, Green plants, for Alex: version 3, archived.\nhttps://niuet.example.ts.net/notes/1\nAction 13: undo_action takes it back.")
	// Nor is one who sends some of it, or what it said before.
	for args, want := range map[string]struct{ told, refused bool }{
		`"title": "Green plants"`:                                   {},
		`"title": "Plants", "text": "Fern every **two** days."`:     {},
		`"title": "Green plants", "text": "Fern every three days."`: {told: true},
		`"text": " Fern every three days.\n"`:                       {told: true},
		`"title": "Green plants", "text": "Fern every three days?"`: {refused: true},
	} {
		n, err := s.Note(t.Context(), 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		got, err := call("save_note", fmt.Sprintf(`{"note": 1, "version": 1, "pinned": %t, %s}`, !n.Pinned, args))
		if strings.Contains(got, "version 3") != want.told || (err != nil) != want.refused {
			t.Errorf("%s: %q, %v", args, got, err)
		}
	}
	// The day it was written is the household's.
	s.House.Now = func() time.Time { return time.Date(2026, 3, 2, 0, 30, 0, 0, time.FixedZone("CET", 3600)) }
	if _, err := s.Edit(t.Context(), sam, 4, 0, func(d *Details, _ *Content) { d.Pinned = true }); err != nil {
		t.Error(err)
	}
	if _, err := s.Edit(t.Context(), sam, 4, 1, func(_ *Details, c *Content) { c.Text = "Dry." }); err != nil {
		t.Error(err)
	}
	if got, err := call("search_notes", `{"note": 4}`); err != nil || !strings.Contains(got, "by Sam on 2026-03-02") {
		t.Errorf("%s, %v", got, err)
	}
	if _, err := call("search_notes", `{"note": 9}`); !errors.Is(err, house.ErrNotFound) {
		t.Error(err)
	}
}

func TestNotePages(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	b.Get("/notes").OK(200).Has("No notes yet", `href="/notes/new"`).Lacks("[notes.", `name="q"`)
	form := b.Get("/notes/new").OK(200)
	key := regexp.MustCompile(`name="key" value="([^"]+)"`).FindStringSubmatch(form.Body.String())
	if key == nil {
		t.Fatal("the form has no key")
	}
	form.Has(`action="/notes/new"`, `name="key" value="`, `name="colour" value="" checked`).Lacks(`name="base"`)
	b.Post("/notes/new", url.Values{"title": {""}, "text": {" "}, "colour": {"teal"}}).OK(422).Has("Write something first.", `value="teal" checked`)
	b.Post("/notes/new", url.Values{"title": {"Plants"}, "text": {"Fern & **cactus**"}, "colour": {"teal"}, "key": {key[1]}}).To("/notes/1")
	b.Post("/notes/new", url.Values{"title": {"Plants"}, "text": {"Fern & **cactus**"}, "colour": {"teal"}, "key": {key[1]}}).To("/notes/1") // its answer was lost
	b.Get("/notes/1").OK(200).Has("<h1>Plants</h1>", "<p>Fern &amp; <strong>cactus</strong></p>", `class="paper reading teal"`, "Wrote the note Plants", "alex · ", `name="pinned" value="yes"`).Lacks("/notes/1/versions")
	b.Get("/notes").Has(`class="paper teal" href="/notes/1"`, "Fern &amp; cactus", `name="q"`).Lacks(`aria-label="Pinned"`)
	b.Post("/notes/1", url.Values{"pinned": {"yes"}}).To("/notes/1")
	b.Get("/notes/1").Has("Pinned Plants", `name="pinned" value="no"`)
	b.Get("/notes").Has(`aria-label="Pinned"`)
	b.Get("/notes?q=nothing").Has("No notes with that", `href="/notes"`)
	b.Get("/notes?q=plants").Has("<p data-say hidden>One note</p>")

	b.Get("/notes/1/edit").OK(200).Has(`name="base" value="1"`, `value="Plants"`, "Fern &amp; **cactus**</textarea>", `value="teal" checked`)
	edit := func(base, text string) *webtest.Response {
		return b.Post("/notes/1/edit", url.Values{"base": {base}, "title": {"Plants"}, "text": {text}, "colour": {"straw"}})
	}
	edit("1", "Fern").To("/notes/1")
	b.Get("/notes/1").Has(`class="paper reading straw"`, `href="/notes/1/versions"`)
	// Someone has changed it since: what was typed is kept, over the new one.
	edit("1", "Only the fern").OK(409).Has(`name="base" value="2"`, "Only the fern", "Someone has changed this note")
	edit("2", "Only the fern").To("/notes/1")
	// The same save sent again, as after a lost answer, is only one.
	edit("2", "Only the fern").To("/notes/1")
	b.Get("/notes/1/edit").Has(`name="base" value="3"`)
	// Someone who changed only the colour doesn't put the old text back.
	edit("2", "Fern").To("/notes/1")
	b.Get("/notes/1").Has("Only the fern")
	edit("9", "Fern").OK(409)
	// A colour left as it was stays as someone else has made it.
	b.Post("/notes/1/edit", url.Values{"base": {"3"}, "title": {"Plants"}, "text": {"Only the fern"}, "colour": {"teal"}, "was": {"teal"}}).To("/notes/1")
	b.Get("/notes/1/edit").Has(`value="straw" checked`, `name="was" value="straw"`)
	b.Post("/notes/1/edit", url.Values{"base": {"3"}, "title": {"Plants"}, "text": {"Only the fern"}, "colour": {"teal"}, "was": {"straw"}}).To("/notes/1")
	b.Get("/notes/1/edit").Has(`value="teal" checked`)
	b.Post("/notes/1/edit", url.Values{"base": {"3"}, "title": {""}, "text": {""}}).OK(422).Has("Write something first.", `name="base" value="3"`, `action="/notes/1/edit"`)

	b.Get("/notes/1/versions").OK(200).Has("Version 3", "Newest", `href="/notes/1?version=1"`, `name="version" value="2"`).Lacks(`name="version" value="3"`)
	b.Get("/notes/1?version=1").OK(200).Has("cactus", "This is an old one. The newest is version 3.").Lacks("/notes/1/edit")
	b.Post("/notes/1/restore", url.Values{"version": {"1"}}).To("/notes/1")
	b.Get("/notes/1").Has("<strong>cactus</strong>", "Went back to an earlier version of Plants")
	b.Post("/notes/1/restore", url.Values{"version": {"0"}}).OK(404)
	b.Post("/notes/1/restore", url.Values{"version": {"9"}}).OK(404)

	b.Get("/notes/archived").OK(200).Has("Nothing is archived")
	b.Post("/notes/1", url.Values{"archived": {"yes"}}).To("/notes")
	b.Get("/notes").Has("No notes yet")
	b.Get("/notes/archived").Has(`href="/notes/1"`, `action="/notes/archived"`)
	b.Get("/notes/1").Has("This note is archived.")
	b.Post("/notes/1", url.Values{"archived": {"no"}}).To("/notes/1")
	b.Post("/notes/1/delete", nil).To("/notes")
	// What was being written when it went isn't lost.
	edit("3", "Two ferns").OK(409).Has("Someone has deleted this note", `action="/notes/new"`, "Two ferns", `value="straw" checked`).Lacks(`name="base"`)
	for _, path := range []string{"/notes/1", "/notes/x", "/notes/1/edit", "/notes/1/versions"} {
		b.Get(path).OK(404)
	}
	for _, path := range []string{"/notes/1", "/notes/1/edit", "/notes/1/delete"} {
		b.Post(path, nil).OK(404)
	}
}

// Side by side, and in the page in their order.
func TestOrder(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	for _, title := range []string{"Third", "Second", "First"} {
		b.Post("/notes/new", url.Values{"title": {title}})
	}
	page := b.Get("/notes").OK(200).Body.String()
	first, second, third := strings.Index(page, "First"), strings.Index(page, "Second"), strings.Index(page, "Third")
	if first < 0 || first > second || second > third || strings.Count(page, `class="paper"`) != 3 {
		t.Errorf("%d, %d, %d in\n%s", first, second, third, page)
	}
}
