package lists

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/i18n/i18ntest"
	"github.com/mechie/niuet/internal/web/webtest"
)

func TestPages(t *testing.T)    { webtest.CheckPages(t, webtest.New(t, Section()).App) }
func TestMessages(t *testing.T) { i18ntest.Check(t, Messages) }

var row = regexp.MustCompile(`<button name="on" value="(yes|no)" aria-label="[^"]*"[^>]*>|<a href="/lists/\d+/items/\d+" data-key="item-\d+"><span class="says">([^<]*)</span>|aria-label="Added by ([^"]*)"`)

// rows are what a list's page shows: "Eggs alex, x Milk sam", with an x
// before what's ticked.
func rows(r *webtest.Response) string {
	var b strings.Builder
	for _, m := range row.FindAllStringSubmatch(r.Body.String(), -1) {
		switch {
		case m[1] == "yes":
			b.WriteString(",")
		case m[1] == "no":
			b.WriteString(", x")
		default:
			b.WriteString(" " + m[2] + m[3])
		}
	}
	return strings.TrimPrefix(b.String(), ", ")
}

func TestListPages(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	other := b.As(webtest.Sam)
	b.Get("/lists").OK(200).Has(`<h1 id="name">Lists</h1>`, "No lists in use", `href="/lists/new"`).Lacks("[lists.", `action="/lists/0`)
	b.Get("/lists/new").OK(200).Has(`action="/lists/new"`, `<h1>New list</h1>`)
	b.Post("/lists/new", url.Values{"name": {" "}}).OK(422).Has("Give it a name.", `action="/lists/new"`)
	b.Post("/lists/new", url.Values{"name": {"Market"}}).To("/lists/1")
	b.Get("/lists/1").OK(200).Has(`<h1 id="name">Market</h1>`, "Nothing on this list", "Made the list Market", `placeholder="Add to Market"`).Lacks(`class="chips"`, "/lists/1/clear")

	add := func(c *webtest.Client, text string) {
		t.Helper()
		c.Post("/lists/1/items", url.Values{"text": {text}}).To("/lists/1#add")
	}
	add(b, "Eggs")
	add(other, "Milk")
	add(b, "Bread & butter")
	want := func(want string) *webtest.Response {
		t.Helper()
		page := b.Get("/lists/1").OK(200)
		if got := rows(page); got != want {
			t.Errorf("the list shows %q, want %q", got, want)
		}
		return page
	}
	want("Eggs alex, Milk sam, Bread &amp; butter alex").Has(`aria-label="Tick Eggs"`).Lacks("Undo", "/lists/1/clear")
	b.Post("/lists/1/items", url.Values{"text": {" "}}).OK(422).Has("Say what it is.", "Eggs")
	tick := func(item int, on string) {
		t.Helper()
		b.Post(fmt.Sprintf("/lists/1/items/%d/tick", item), url.Values{"on": {on}}).To("/lists/1")
	}
	b.Post("/lists/1/items/1/tick", url.Values{"on": {"yes"}, "ago": {"3600"}}).To("/lists/1") // from before it was there
	want("Eggs alex, Milk sam, Bread &amp; butter alex")
	tick(1, "yes")
	want("Milk sam, Bread &amp; butter alex, x Eggs alex").Has(`aria-label="Untick Eggs"`, `action="/lists/1/clear"`).Lacks("All done!", "Undo")
	tick(1, "no")
	want("Eggs alex, Milk sam, Bread &amp; butter alex")
	for i := 1; i <= 3; i++ {
		tick(i, "yes")
	}
	b.Get("/lists/1").Has("All done!", "Clear ticked items")
	b.Get("/history").OK(200).Has("Added Eggs (Market)", "Made the list Market").Lacks("icked Eggs")
	b.Post("/lists/1/clear", nil).To("/lists/1")
	b.Get("/lists/1").Has("Nothing on this list", "Cleared what was ticked on Market")
	b.Post("/lists/1/items/1/tick", url.Values{"on": {"yes"}}).OK(404)
	b.Post("/lists/9/items", url.Values{"text": {"Eggs"}}).OK(404)
	for _, path := range []string{"/lists/9", "/lists/x", "/lists/9/name", "/lists/1/items/1"} {
		b.Get(path).OK(404)
	}
}

// A phone that had no signal says how many seconds ago something was done:
// what another did since stands.
func TestLatePages(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	b.Post("/lists/new", url.Values{"name": {"Market"}})
	b.Post("/lists/1/items", url.Values{"text": {"Eggs"}})
	b.As(webtest.Sam).Post("/lists/1/items/1/tick", url.Values{"on": {"yes"}})
	want := func(want string) {
		t.Helper()
		if got := rows(b.Get("/lists/1")); got != want {
			t.Errorf("the list reads %q, want %q", got, want)
		}
	}
	b.Post("/lists/1/items/1/tick", url.Values{"on": {"no"}, "ago": {"5"}})
	b.Post("/lists/1/items", url.Values{"text": {"Eggs"}, "ago": {"5"}}).To("/lists/1#add")
	want("x Eggs alex")
	b.Post("/lists/1/items/1/tick", url.Values{"on": {"no"}, "ago": {"0"}})
	want("Eggs alex")
}

// One sent again because its answer was lost doesn't bring back what was
// done with it since.
func TestAddSentTwice(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	b.Post("/lists/new", url.Values{"name": {"Market"}}).To("/lists/1")
	send := func(key, ago string) {
		t.Helper()
		b.Post("/lists/1/items", url.Values{"text": {"Egs"}, "key": {key}, "ago": {ago}}).To("/lists/1#add")
	}
	send("a", "0")
	b.Post("/lists/1/items/1", url.Values{"text": {"Eggs"}, "list": {"1"}}).To("/lists/1")
	send("a", "60")
	if got := rows(b.Get("/lists/1").OK(200)); got != "Eggs alex" {
		t.Errorf("sent twice: %q", got)
	}
	send("b", "0")
	if got := rows(b.Get("/lists/1").OK(200)); got != "Eggs alex, Egs alex" {
		t.Errorf("then another: %q", got)
	}
}

func TestManageLists(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	for _, name := range []string{"Market", "Hardware store"} {
		b.Post("/lists/new", url.Values{"name": {name}})
	}
	b.Post("/lists/1/items", url.Values{"text": {"Nails"}})

	// The list opened last is the one that opens.
	b.Get("/lists").OK(200).Has(`<h1 id="name">Market</h1>`, `<a class="chip" href="/lists/1" aria-current="page">Market</a>`, `<a class="chip" href="/lists/2">Hardware store</a>`)
	b.Get("/lists/2")
	b.Get("/lists").Has(`<h1 id="name">Hardware store</h1>`)
	b.As(webtest.Sam).Get("/lists").Has(`<h1 id="name">Market</h1>`)
	// One a script asked for isn't one that was opened.
	b.Headers["Sec-Fetch-Mode"] = "cors"
	if got := b.Get("/lists/1").OK(200).Header().Get("Niuet-Page"); got != "/lists/1" { // the tab's copy may be this answer
		t.Errorf("the page says it's %q", got)
	}
	b.Headers["Sec-Fetch-Mode"] = "navigate"
	b.Get("/lists").Has(`<h1 id="name">Hardware store</h1>`)
	b.Get("/lists/1")
	b.Get("/lists").Has(`<h1 id="name">Market</h1>`)

	b.Get("/lists/1/items/1").OK(200).Has(`<h1>Nails</h1>`, `name="text" value="Nails"`, `value="1" checked>Market`, `value="2">Hardware store`)
	b.Post("/lists/1/items/1", url.Values{"text": {""}, "list": {"2"}}).OK(422).Has("Say what it is.", `value="2" checked`, `value="1">Market`)
	b.Post("/lists/1/items/1", url.Values{"text": {"Long nails"}, "list": {"2"}}).To("/lists/1")
	b.Get("/lists/1").Has("Moved Long nails (Hardware store)").Lacks("/items/1")
	b.Get("/lists/2").Has("Long nails")
	b.Post("/lists/2/items/1", url.Values{"text": {"Nails"}}).To("/lists/2") // with one list there's none to pick
	b.Post("/lists/2/items/1/remove", nil).To("/lists/2")
	b.Get("/lists/2").Has("Removed Nails").Lacks("/items/1")
	b.Post("/lists/2/items/1", url.Values{"text": {"Nails"}}).OK(404)
	b.Post("/lists/2/items/1/remove", nil).OK(404)

	b.Get("/lists/2/name").OK(200).Has(`name="name" value="Hardware store"`, `action="/lists/2/name"`)
	b.Post("/lists/2/name", url.Values{"name": {"market"}}).OK(422).Has("There&#39;s already a list called Market.", `value="market"`, `action="/lists/2/name"`)
	b.Post("/lists/2/name", url.Values{"name": {"DIY"}}).To("/lists/2")
	b.Post("/lists/9/name", url.Values{"name": {"DIY"}}).OK(404)

	b.Get("/lists/archived").OK(200).Has("Nothing is archived")
	b.Post("/lists/2/archive", nil).To("/lists")
	b.Get("/lists").Has(`<h1 id="name">Market</h1>`, "Archived the list DIY").Lacks(`href="/lists/2"`)
	b.Get("/lists/archived").Has(`href="/lists/2"`, `action="/lists/2/unarchive"`)
	b.Get("/lists/2").OK(200).Has("This list is archived.").Lacks(`action="/lists/2/items"`, `action="/lists/2/archive"`)
	b.Post("/lists/2/unarchive", nil).To("/lists/2")
	b.Get("/lists/2").Lacks("This list is archived.")
	b.Post("/lists/2/delete", nil).To("/lists")
	b.Get("/lists/2").OK(404)
	b.Post("/lists/2/delete", nil).OK(404)
}

// An archived list's items can be changed where they are.
func TestArchivedItem(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	for _, name := range []string{"Market", "Party"} {
		b.Post("/lists/new", url.Values{"name": {name}})
	}
	b.Post("/lists/2/items", url.Values{"text": {"Balloons"}})
	b.Post("/lists/2/archive", nil)
	b.Get("/lists/2/items/1").OK(200).Has(`value="2" checked>Party`, `value="1">Market`)
}

// A list is kept to read without signal, with what's drawn on it.
func TestDrawingsKept(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	shell := b.Get("/sw.js").OK(200)
	b.Post("/lists/new", url.Values{"name": {"Market"}}).To("/lists/1")
	art := regexp.MustCompile(`<img src="(/static/art/[^"]+)"`)
	drawn := func() {
		t.Helper()
		all := art.FindAllStringSubmatch(b.Get("/lists/1").OK(200).Body.String(), -1)
		if len(all) == 0 {
			t.Error("nothing is drawn")
		}
		for _, m := range all {
			shell.Has(`"` + m[1] + `"`)
		}
	}
	drawn()
	b.Post("/lists/1/items", url.Values{"text": {"Eggs"}}).To("/lists/1#add")
	b.Post("/lists/1/items/1/tick", url.Values{"on": {"yes"}}).To("/lists/1")
	drawn()
}
