package cooking

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/web/webtest"
)

func TestLogCook(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{Ingredients: ingredients("500 g flour")})
	at := Path(id, "Buns")
	b.Get(at).OK(200).Has(`href="` + at + `/cook"`)
	page := b.Get(at + "/cook").OK(200)
	page.Has("How was it?", "Buns", `type="date" name="on" value="2026-03-01"`, `name="by" value="1" checked>alex`, `name="by" value="2">sam`,
		`name="rating" value="1" data-cat="yuck" data-dog="yuck" aria-label="0.5 stars"`, `value="10" data-cat="happy" data-dog="happy" aria-label="5 stars"`,
		`action="/cooking/r/1/cook"`)
	page.Lacks(`name="version"`, "/delete", `data-cat="yuck" checked`, "[cooking.")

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
	sams.Post(cook, url.Values{"on": {"2025-06"}, "by": {"2"}, "notes": {"Dense."}, "rating": {"8"}}).To(at)
	c, err := b.s.Cook(t.Context(), 1)
	if got := fmt.Sprint(c.Ratings); err != nil || got != "[{0  4} {1 alex 5} {2 sam 8}]" || c.On != "2025-06" || c.Changes != "" || c.Notes != "Dense." {
		t.Errorf("after Sam's: %+v, %v", c, err)
	}
	// And takes it back.
	sams.Post(cook, url.Values{"on": {"2025-06"}, "by": {"2"}, "rating": {"0"}}).To(at)
	if c, _ = b.s.Cook(t.Context(), 1); len(c.Ratings) != 2 {
		t.Errorf("after taking it back: %+v", c.Ratings)
	}
	b.Post(cook, url.Values{"on": {"2025-13"}, "rating": {"6"}}).OK(422).Has("That isn&#39;t a date.", `action="`+cook+`"`, `value="6" checked`)

	b.Post(cook+"/delete", nil).To(at)
	b.Get(at).OK(200).Has("Removed a cook of Buns").Lacks("Cooked once")
	for _, path := range []string{cook, "/cooking/cooks/x"} {
		b.Get(path).OK(404)
		b.Post(path, url.Values{}).OK(404)
		b.Post(path+"/delete", nil).OK(404)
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
