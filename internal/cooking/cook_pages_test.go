package cooking

import (
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web/webtest"
)

func TestLogCook(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{Ingredients: ingredients("500 g flour")})
	at := Path(id, "Buns")
	b.Get(at).OK(200).Has(`href="` + at + `/cook?version=1"`)
	page := b.Get(at + "/cook").OK(200)
	page.Has("How was it?", "Buns", `type="date" name="on" value="2026-03-01"`, `name="by" value="1" checked>alex`, `name="by" value="2">sam`,
		`name="rating" value="1" data-cat="yuck" data-dog="yuck" aria-label="0.5 stars"`, `value="10" data-cat="happy" data-dog="happy" aria-label="5 stars"`,
		`action="/cooking/r/1/cook"`, `<input type="hidden" name="version" value="1">`)
	page.Lacks("<select", "/delete", `data-cat="yuck" checked`, "[cooking.")

	b.edit(t, id, 1, "", func(_ *Details, c *Content) { c.Tips = "Warm." })
	b.Get(at + "?version=1").Has(`href="` + at + `/cook?version=1"`)
	b.Get(at+"/cook?version=1").OK(200).Has(`<option value="1" selected>Version 1`, `<option value="2">Version 2`)

	b.Post("/cooking/r/1/cook", url.Values{"on": {"2026-02-27"}, "by": {"1", "2", "77"}, "rating": {"9"}, "notes": {"Good."}, "changes": {"Less salt"}, "version": {"1"}}).To(at)
	b.Get(at).OK(200).Has("Cooked Buns", "27 Feb 2026", "Good.", "That day: Less salt", "Version 1 · alex and sam", `aria-label="4.5 stars"`,
		`href="/cooking/cooks/1">Edit`, "Keeper")
	b.As(webtest.Sam).Get(at).OK(200).Has(`href="/cooking/cooks/1">Rate it`)

	// Nothing but that it was made.
	b.Post("/cooking/r/1/cook", url.Values{}).To(at)
	b.Get(at).OK(200).Has("Some day", "Cooked 2 times", `href="/cooking/cooks/2">Rate it`)

	refused := b.Post("/cooking/r/1/cook", url.Values{"on": {"soon"}, "by": {"2"}, "rating": {"3"}, "notes": {"<Mine>"}, "version": {"1"}}).OK(422)
	refused.Has("That isn&#39;t a date.", `value="soon"`, `value="3" checked`, "&lt;Mine&gt;", `value="2" checked>sam`, `<option value="1" selected>`).Lacks(`value="1" checked>alex`)
	b.Post("/cooking/r/1/cook", url.Values{"rating": {"11"}}).OK(422).Has("half a star to five")
	b.Post("/cooking/r/1/cook", url.Values{"version": {"9"}}).OK(404)
	b.Get("/cooking/r/9/cook").OK(404)
	b.Post("/cooking/r/9/cook", url.Values{}).OK(404)
}

// The same form sent again, because its answer was lost, is the same cook;
// one with something else on it isn't, nor is another form's.
func TestLogCookTwice(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	at := Path(id, "Buns")
	keys := regexp.MustCompile(`name="key" value="([^"]+)"`)
	form := url.Values{"on": {"2026-02-27"}, "by": {"1"}, "rating": {"9"}, "version": {"1"},
		"key": {keys.FindStringSubmatch(b.Get(at + "/cook").OK(200).Body.String())[1]}}
	b.Post("/cooking/r/1/cook", form).To(at)
	b.Post("/cooking/r/1/cook", form).To(at)
	b.Get(at).OK(200).Has("Cooked once", "Cooked Buns", "Undo")
	undo(t, b.s, 2)
	b.Post("/cooking/r/1/cook", form).To(at)
	b.Get(at).OK(200).Has("Undone: Cooked Buns").Lacks("Cooked once")
	undo(t, b.s, 3)
	b.Post("/cooking/r/1/cook", form).To(at)
	b.Get(at).OK(200).Has("Cooked once").Lacks("Undone")
	form.Set("rating", "8")
	b.Post("/cooking/r/1/cook", form).To(at)
	b.Get(at).OK(200).Has("Cooked 2 times")
	other := keys.FindStringSubmatch(b.Get(at + "/cook").OK(200).Body.String())[1]
	if other == form.Get("key") {
		t.Error("two forms have the same key")
	}
	form.Set("key", other)
	b.Post("/cooking/r/1/cook", form).To(at)
	b.Get(at).OK(200).Has("Cooked 3 times")

	var f sentForms
	sent := func(key string) *sentForm {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.PostForm = url.Values{"key": {key}}
		return f.of(r)
	}
	first, none := sent("0"), sent("")
	if sent("0") != first || sent("") == none {
		t.Error("a form isn't itself, or one without a key is another")
	}
	for i := range sentKept {
		sent(fmt.Sprint(i + 1))
	}
	if len(f.saved) != sentKept || len(f.order) != sentKept || sent(fmt.Sprint(sentKept)) == first || sent("0") == first {
		t.Errorf("%d forms remembered", len(f.saved))
	}
}

// A version that was undone can't have been made.
func TestCookVersionsThereAre(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	second, err := b.s.Edit(t.Context(), alex, id, 1, "", func(_ *Details, c *Content) { c.Tips = "Warm." })
	if err != nil {
		t.Fatal(err)
	}
	undo(t, b.s, second.Action)
	b.edit(t, id, 1, "", func(_ *Details, c *Content) { c.Tips = "Cold." })
	at := Path(id, "Buns") + "/cook"
	b.Get(at).OK(200).Has(`value="3" selected>`, `<option value="1">`).Lacks(`value="2">Version`)
	b.Get(at + "?version=2").OK(200).Has(`value="3" selected>`)
}

// Someone living alone doesn't become who cooked by rating an old cook,
// and a date typed by hand may have spaces around it.
func TestEditCookAlone(t *testing.T) {
	t.Parallel()
	c := webtest.New(t, Section())
	c.Get("/settings").OK(200)
	s := &Store{House: c.House}
	id := add(t, s, Details{Title: "Buns"}, Content{})
	c.Get(Path(id, "Buns") + "/cook").OK(200).Has(`type="hidden" name="by" value="1"`)
	if _, _, err := s.LogCook(t.Context(), alex, id, CookLog{On: "2025"}); err != nil {
		t.Fatal(err)
	}
	page := c.Get("/cooking/cooks/1").OK(200)
	page.Lacks(`name="by"`)
	c.Post("/cooking/cooks/1", url.Values{"was": {startedFrom(t, page)}, "on": {" 2024 "}, "rating": {"8"}, "version": {"1"}}).To(Path(id, "Buns"))
	if k, err := s.Cook(t.Context(), 1); err != nil || k.On != "2024" || len(k.By) != 0 || len(k.Ratings) != 1 {
		t.Errorf("%+v, %v", k, err)
	}
}

func TestEditCook(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	at := Path(id, "Buns")
	b.cook(t, id, CookLog{On: "2025", By: []int64{2}, Notes: "Dense.", Changes: "Rye", Ratings: []Rating{{User: 0, Score: 4}, {User: 1, Score: 5}}})
	const cook = "/cooking/cooks/1"
	b.Get(cook).OK(200).Has(`type="text" name="on" value="2025"`, "Dense.", "Rye", `value="5" checked data-cat="fine" data-dog="fine"`,
		`aria-label="2 stars"`, `value="2" checked>sam`, `action="`+cook+`"`, `action="`+cook+`/delete"`)

	// Sam rates it: what Alex and nobody in particular thought stays.
	sams := b.As(webtest.Sam)
	sams.Get(cook).OK(200).Has(`<span>alex</span>`, `aria-label="2.5 stars"`).Lacks(" checked data-cat")
	sams.Post(cook, url.Values{"was": {startedFrom(t, sams.Get(cook))}, "on": {"2025-06"}, "by": {"2"}, "notes": {"Dense."}, "rating": {"8"}}).To(at)
	c, err := b.s.Cook(t.Context(), 1)
	if got := fmt.Sprint(c.Ratings); err != nil || got != "[{0  4} {1 alex 5} {2 sam 8}]" || c.On != "2025-06" || c.Changes != "" || c.Notes != "Dense." {
		t.Errorf("after Sam's: %+v, %v", c, err)
	}
	// And takes it back.
	sams.Post(cook, url.Values{"was": {startedFrom(t, sams.Get(cook))}, "on": {"2025-06"}, "by": {"2"}, "rating": {"0"}}).To(at)
	if c, _ = b.s.Cook(t.Context(), 1); len(c.Ratings) != 2 {
		t.Errorf("after taking it back: %+v", c.Ratings)
	}
	b.Post(cook, url.Values{"was": {startedFrom(t, b.Get(cook))}, "on": {"2025-13"}, "rating": {"6"}}).OK(422).Has("That isn&#39;t a date.", `action="`+cook+`"`, `value="6" checked`)

	before, _ := b.s.Cook(t.Context(), 1)
	for _, was := range []string{"", "null", "{}", `{"Version":-1}`} { // which don't say what it changes
		b.Post(cook, url.Values{"was": {was}, "on": {"2025-07"}, "version": {"1"}}).OK(400)
		if c, err = b.s.Cook(t.Context(), 1); err != nil || !reflect.DeepEqual(c, before) {
			t.Errorf("%q changed it all the same: %+v, %v", was, c, err)
		}
	}

	// Sent again once it's been undone, it isn't made again.
	page := b.Get(cook)
	key := regexp.MustCompile(`name="key" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
	form := url.Values{"was": {startedFrom(t, page)}, "key": {key[1]}, "on": {"2025-07"}, "by": {"2"}, "version": {"1"}}
	b.Post(cook, form).To(at)
	var action int64
	if err := b.s.House.DB.QueryRow(`SELECT max(id) FROM actions`).Scan(&action); err != nil {
		t.Fatal(err)
	}
	undo(t, b.s, action)
	b.Post(cook, form).To(at)
	if c, err = b.s.Cook(t.Context(), 1); err != nil || c.On != "2025-06" {
		t.Errorf("sent again after it was undone: %+v, %v", c, err)
	}

	b.Post(cook+"/delete", nil).To(at)
	b.Get(at).OK(200).Has("Removed a cook of Buns").Lacks("Cooked once")
	for _, path := range []string{cook, "/cooking/cooks/x"} {
		b.Get(path).OK(404)
		b.Post(path, url.Values{}).OK(404)
		b.Post(path+"/delete", nil).OK(404)
	}
}

// startedFrom is what a cook's form says it started from.
func startedFrom(t *testing.T, page *webtest.Response) string {
	t.Helper()
	_, rest, ok := strings.Cut(page.Body.String(), `name="was" value="`)
	if !ok {
		t.Fatal("the form doesn't say what it started from")
	}
	v, _, _ := strings.Cut(rest, `"`)
	return html.UnescapeString(v)
}

// Two people have the same cook open.
func TestEditCookTogether(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	b.cook(t, id, CookLog{On: "2025-06-01", By: []int64{1}})
	const cook = "/cooking/cooks/1"
	sams := b.As(webtest.Sam)
	opened := startedFrom(t, b.Get(cook).OK(200))
	form := func(more url.Values) url.Values {
		v := url.Values{"was": {opened}, "on": {"2025-06-01"}, "by": {"1"}, "notes": {""}, "changes": {""}, "rating": {"0"}}
		maps.Copy(v, more)
		return v
	}
	// They change different things: both stay.
	b.Post(cook, form(url.Values{"notes": {"Dense.\r\nRise longer."}, "rating": {"5"}})).To(Path(id, "Buns"))
	sams.Post(cook, form(url.Values{"on": {"2025-06-02"}, "by": {"1", "2"}, "changes": {"Rye"}, "rating": {"8"}})).To(Path(id, "Buns"))
	c, err := b.s.Cook(t.Context(), 1)
	if got := fmt.Sprintf("%s %d %q %q %v", c.On, len(c.By), c.Notes, c.Changes, c.Ratings); err != nil || got != `2025-06-02 2 "Dense.\nRise longer." "Rye" [{1 alex 5} {2 sam 8}]` {
		t.Errorf("got %s, %v", got, err)
	}
	// And then the same one.
	page := sams.Post(cook, form(url.Values{"notes": {"Lovely & soft."}})).OK(409)
	page.Has("Someone has changed this since you opened it", "<p>Note: Dense.\nRise longer.</p>", ">Lovely &amp; soft.</textarea>", ">Rye</textarea>",
		`value="2025-06-02"`, `value="2" checked>sam`, `value="8" checked`).Lacks("Rye</p>")
	again := form(url.Values{"was": {startedFrom(t, page)}, "on": {"2025-06-02"}, "by": {"1", "2"}, "changes": {"Rye"}, "notes": {"Lovely & soft."}, "rating": {"8"}})
	sams.Post(cook, again).To(Path(id, "Buns"))
	if c, _ = b.s.Cook(t.Context(), 1); c.Notes != "Lovely & soft." || c.Changes != "Rye" || len(c.Ratings) != 2 {
		t.Errorf("after saving over it: %+v", c)
	}
	// Only what they changed too is shown, not what you alone did.
	start := startedFrom(t, b.Get(cook).OK(200))
	b.Post(cook, form(url.Values{"was": {start}, "on": {"2025-03"}, "version": {"1"}, "by": {}, "notes": {"Lovely & soft."}, "changes": {"Rye"}, "rating": {"5"}})).To(Path(id, "Buns"))
	sams.Post(cook, form(url.Values{"was": {start}, "on": {"2025-04"}, "by": {"2"}, "notes": {"Mine"}, "changes": {"Rye"}, "rating": {"8"}})).OK(409).
		Has("<p>When: Mar 2025</p>", "<p>Who cooked: left empty</p>", ">Mine</textarea>").Lacks("Note: Lovely")
	// A refused one still knows what it started from.
	refused := b.Post(cook, form(url.Values{"on": {"2025-02-30"}})).OK(422)
	if got := startedFrom(t, refused); got != opened {
		t.Errorf("started from %s, not %s", got, opened)
	}
	refused.Has(`type="text" name="on" value="2025-02-30"`) // a date field would lose it
}

// What's said is only what they changed, and to something else than you did.
func TestTheirs(t *testing.T) {
	t.Parallel()
	b, err := i18n.Merge(Messages)
	if err != nil {
		t.Fatal(err)
	}
	was := CookLog{Version: 1, On: "2025", By: []int64{1}, Changes: "a", Notes: "b"}
	theirCook := Cook{Version: 2, On: "2026", By: []house.User{{ID: 2, Name: "sam"}}, Changes: "c", Notes: "d"}
	yours := CookLog{Version: 3, On: "2024", Changes: "e", Notes: "f"}
	all := "Note: d|That day: c|When: 2026|Version 2|Who cooked: sam"
	asWas := Cook{Version: 1, On: "2025", By: []house.User{{ID: 1, Name: "alex"}}, Changes: "a", Notes: "b"}
	for _, tt := range []struct {
		name string
		c    Cook
		l    CookLog
		want string
	}{
		{"both", theirCook, yours, all},
		{"only them", theirCook, was, all},
		{"only you", asWas, yours, ""},
		{"both the same", theirCook, theirCook.log(), ""},
		{"they emptied it", Cook{Version: 1}, yours, "Note: left empty|That day: left empty|When: left empty"},
	} {
		if got := strings.Join(theirs(b.For("en"), tt.c, was, tt.l), "|"); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestCookLogOver(t *testing.T) {
	t.Parallel()
	was := CookLog{Version: 1, On: "2025", By: []int64{1}, Changes: "a", Notes: "b", Ratings: []Rating{{User: 1, Score: 2}, {User: 2, Score: 3}}}
	yours := CookLog{Version: 2, On: "2026", By: []int64{2}, Changes: "c", Notes: "d", Ratings: []Rating{{User: 1, Score: 4}}}
	for _, tc := range []struct {
		name         string
		l, now, want CookLog
		ok           bool
	}{
		{"only you", yours, was, yours, true},
		{"only they", was, yours, yours, true},
		{"the same", yours, yours, yours, true},
		{"version", CookLog{Version: 3, On: "2025", By: was.By, Changes: "a", Notes: "b", Ratings: was.Ratings}, yours,
			CookLog{Version: 3, On: "2026", By: yours.By, Changes: "c", Notes: "d", Ratings: yours.Ratings}, false},
		{"date", CookLog{On: "2024", By: was.By, Changes: "a", Notes: "b", Ratings: was.Ratings}, yours,
			CookLog{Version: 2, On: "2024", By: yours.By, Changes: "c", Notes: "d", Ratings: yours.Ratings}, false},
		{"who", CookLog{On: "2025", By: []int64{1, 2}, Changes: "a", Notes: "b", Ratings: was.Ratings}, yours,
			CookLog{Version: 2, On: "2026", By: []int64{1, 2}, Changes: "c", Notes: "d", Ratings: yours.Ratings}, false},
		{"changes", CookLog{On: "2025", By: was.By, Changes: "x", Notes: "b", Ratings: was.Ratings}, yours,
			CookLog{Version: 2, On: "2026", By: yours.By, Changes: "x", Notes: "d", Ratings: yours.Ratings}, false},
		{"notes", CookLog{On: "2025", By: was.By, Changes: "a", Notes: "x", Ratings: was.Ratings}, yours,
			CookLog{Version: 2, On: "2026", By: yours.By, Changes: "c", Notes: "x", Ratings: yours.Ratings}, false},
		{"rating", CookLog{On: "2025", By: was.By, Changes: "a", Notes: "b", Ratings: []Rating{{User: 1, Score: 9}, {User: 2, Score: 3}}}, yours,
			CookLog{Version: 2, On: "2026", By: yours.By, Changes: "c", Notes: "d", Ratings: []Rating{{User: 1, Score: 9}}}, true},
	} {
		if got, ok := tc.l.over(was, tc.now); ok != tc.ok || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v, %v\nwant %+v, %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestFaces(t *testing.T) {
	t.Parallel()
	var got []string
	for s := range Score(11) {
		cat, dog := faces(s)
		got = append(got, cat+" "+dog)
	}
	want := "fine fine, yuck yuck, yuck sad, sad sad, sad fine, fine fine, fine fine, happy fine, happy fine, happy happy, happy happy"
	if s := strings.Join(got, ", "); s != want {
		t.Errorf("faces are %s\nwant      %s", s, want)
	}
}
