package cooking

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/web/webtest"
)

var shelved = regexp.MustCompile(`<h2>([^<]*)</h2>|<span class="says[^"]*">([^<]*)(?:<span class="meta(?: prose)?">([^<]*)</span>)?</span>\s*(?:<span class="(?:mark|out)">(?:<svg.*?</svg>)?([^<]*)</span>)?`)

// shelves is what a kitchen page shows: "Always: miso (Asian) Out right
// now, rice".
func shelves(r *webtest.Response) string {
	var b strings.Builder
	for _, m := range shelved.FindAllStringSubmatch(r.Body.String(), -1) {
		if m[1] != "" {
			b.WriteString(" | " + m[1] + ":")
			continue
		}
		b.WriteString(" " + m[2])
		if m[3] != "" {
			b.WriteString(" (" + m[3] + ")")
		}
		if m[4] != "" {
			b.WriteString(" " + m[4])
		}
		b.WriteString(",")
	}
	return strings.TrimPrefix(b.String(), " | ")
}

func TestKitchenPages(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	b.Get("/cooking/kitchen").OK(200).Has("Nothing here yet", `href="/cooking/kitchen/stock/item"`, `href="/cooking/kitchen" aria-current="page">Stock`).Lacks("[cooking.")

	// do posts a form and compares what the page it leads to shows.
	do := func(path string, form url.Values, want string) {
		t.Helper()
		part := strings.TrimSuffix(strings.TrimPrefix(path, "/cooking/kitchen/"), "/remove")
		to := kitchenURL(part)
		if part == "tastes" {
			want += " | Guests:" // where there are any tastes
		}
		b.Post(path, form).To(to)
		if got := shelves(b.Get(to).OK(200).Lacks("[cooking.")); got != want {
			t.Errorf("after %v on %s:\n%s\nwant\n%s", form, path, got, want)
		}
	}
	const stock, tastes, tools, notes = "/cooking/kitchen/stock", "/cooking/kitchen/tastes", "/cooking/kitchen/equipment", "/cooking/kitchen/notes"
	do(stock, url.Values{"name": {"Rice"}, "tier": {"always"}, "category": {""}, "note": {""}}, "Always: Rice,")
	do(stock, url.Values{"name": {"Miso"}, "tier": {"usually"}, "category": {"Jars"}, "note": {"white"}}, "Always: Rice, | Usually: Miso (Jars · white),")
	do(stock, url.Values{"was": {"Miso"}, "tier": {"always"}}, "Always: Rice, Miso (Jars · white),")
	do(stock, url.Values{"was": {"Miso"}, "out": {"yes"}}, "Always: Rice, Miso (Jars · white) Out right now,")
	b.Get(stock).Has(`name="out" value="no"`, `name="tier" value="always" aria-pressed="true"`, `name="tier" value="usually" aria-pressed="false"`)
	do(stock, url.Values{"was": {"Miso"}, "out": {"no"}}, "Always: Rice, Miso (Jars · white),")
	b.Get(stock+"/item?name=Miso").OK(200).Has(`name="was" value="Miso"`, `name="name" value="Miso"`, `value="always" checked`, `name="category" value="Jars"`, `name="note" value="white"`, `<option value="Jars">`).Lacks(`<option value="">`)
	do(stock, url.Values{"was": {"Miso"}, "name": {"White miso"}, "tier": {"always"}, "category": {""}, "note": {"sweet"}}, "Always: Rice, White miso (sweet),")
	b.Post(stock, url.Values{"name": {"white miso"}, "tier": {"sometimes"}, "category": {""}, "note": {""}}).OK(422).
		Has("White miso is already there", `value="sometimes" checked`).Lacks(`name="was"`)
	do(stock, url.Values{"was": {"White miso"}, "tier": {"sometimes"}}, "Always: Rice, | Sometimes: White miso (sweet),")
	b.Post(stock, url.Values{"was": {"White miso"}, "name": {" "}, "tier": {"always"}}).OK(422).Has("Give it a name", `name="was" value="White miso"`)
	b.Post(stock, url.Values{"was": {"Rice"}, "name": {"White miso"}, "tier": {"usually"}, "note": {"<x>"}}).OK(422).
		Has("White miso is already there", `name="was" value="Rice"`, `value="usually" checked`, "&lt;x&gt;")
	b.Post(stock, url.Values{"name": {" "}, "tier": {"usually"}}).OK(422).Has("Give it a name", "Add to the stock").Lacks(`name="was"`)
	b.Post(stock, url.Values{"was": {"Rice"}, "tier": {"daily"}}).OK(422).Lacks(`name="category"`)
	b.Post(stock, url.Values{"was": {"Rice"}, "out": {"maybe"}}).OK(422)
	do(stock+"/remove", url.Values{"was": {"Rice"}}, "Sometimes: White miso (sweet),")
	b.Post(stock+"/remove", url.Values{"was": {"Rice"}}).OK(404)

	b.Get(tastes+"/item").OK(200).Has(`name="who" value="0" checked`, `name="who" value="2">sam`, `value="never" checked`)
	do(tastes, url.Values{"name": {"Lime"}, "strength": {"loves"}, "who": {"2"}}, "sam: Lime Loves,")
	do(tastes, url.Values{"name": {"Lime"}, "strength": {"avoid"}, "who": {"0"}, "note": {"Tuesdays"}}, "All of us: Lime (Tuesdays) Avoid, | sam: Lime Loves,")
	b.Get(tastes).Has(`href="/cooking/kitchen/tastes/item?name=Lime&amp;who=2"`, `href="/cooking/kitchen/tastes/item?name=Lime"`, `name="who" value="2"`).Lacks(`name="out"`)
	b.Get(tastes+"/item?name=Lime&who=2").OK(200).Has(`value="loves" checked`, `type="hidden" name="who" value="2"`).Lacks("Tuesdays")
	do(tastes, url.Values{"was": {"Lime"}, "who": {"2"}, "strength": {"never"}}, "All of us: Lime (Tuesdays) Avoid, | sam: Lime Never,")
	do(tastes+"/remove", url.Values{"was": {"Lime"}, "who": {"2"}}, "All of us: Lime (Tuesdays) Avoid,")
	b.Post(tastes, url.Values{"name": {"Lime"}, "strength": {"avoid"}, "who": {"9"}}).OK(404)
	b.Get(tastes + "/item?who=9").OK(404)
	b.Post(tastes, url.Values{"name": {"lime"}, "strength": {"loves"}, "who": {"0"}}).OK(422).Has("Lime is already there")
	b.Get(tastes + "/item?name=Lime&who=2").OK(404)
	b.Get(tastes + "/item?name=Lime&who=sam").OK(404) // not everyone's
	b.Post(tastes+"/remove", url.Values{"was": {"Lime"}, "who": {"sam"}}).OK(404)
	do(tastes, url.Values{"name": {"Nuts"}, "strength": {"never"}, "who": {"2"}}, "All of us: Lime (Tuesdays) Avoid, | sam: Nuts Never,")
	b.Get(tastes+"/item?name=N%C3%BCts&who=2").OK(200).Has(`name="was" value="Nuts"`, `value="never" checked`)
	// Two people who go by one name aren't one.
	b.Exec(`INSERT INTO users (display_name, auth_subject) VALUES ('sam', 'sam@other.example')`)
	do(tastes, url.Values{"name": {"Lime"}, "strength": {"loves"}, "who": {"3"}}, "All of us: Lime (Tuesdays) Avoid, | sam: Nuts Never, | sam: Lime Loves,")

	do(tools, url.Values{"name": {"Wok"}, "have": {"yes"}}, "We have: Wok,")
	do(tools, url.Values{"name": {"Oven"}, "have": {"no"}, "note": {"broken"}}, "We have: Wok, | We don&#39;t: Oven (broken),")
	do(tools, url.Values{"was": {"Oven"}, "have": {"yes"}}, "We have: Oven (broken), Wok,")
	b.Get(tools+"/item?name=Oven").OK(200).Has(`name="have" value="yes" checked`, `value="broken"`)
	b.Get(tools+"/item?name=oven").OK(200).Has(`name="was" value="Oven"`, `name="name" value="Oven"`)
	b.Post(tools, url.Values{"was": {"Oven"}, "have": {"maybe"}}).OK(422).Has("Pick one")
	b.Post(tools, url.Values{"name": {"oven"}, "have": {"no"}}).OK(422).Has("Oven is already there")
	do(tools+"/remove", url.Values{"was": {"Oven"}}, "We have: Wok,")

	b.Get(notes+"/item").OK(200).Has("Add a house note", `name="text"`).Lacks(`type="radio"`)
	do(notes, url.Values{"name": {"Batches"}, "text": {"Four portions."}}, " Batches (Four portions.),")
	b.Get(notes).Lacks(`name="tier"`, `class="seg"`)
	b.Get(notes + "/item?name=Batches").OK(200).Has(">Four portions.</textarea>").Lacks(`name="note"`)
	do(notes, url.Values{"was": {"Batches"}, "name": {"Batch size"}, "text": {"Six."}}, " Batch size (Six.),")
	b.Post(notes, url.Values{"name": {"Empty"}, "text": {""}}).OK(422).Has("Write something first")
	b.Post(notes, url.Values{"was": {"Batch size"}, "name": {"Batch size"}, "text": {" "}}).OK(422).Has("Write something first")
	b.Post(notes, url.Values{"name": {"batch size"}, "text": {"Two."}}).OK(422).Has("Batch size is already there")
	do(notes+"/remove", url.Values{"was": {"Batch size"}}, "")

	for _, path := range []string{"/cooking/kitchen/attic", "/cooking/kitchen/attic/item", stock + "/item?name=Gravel", tools + "/item?name=Gravel", notes + "/item?name=Gravel"} {
		b.Get(path).OK(404)
	}
	b.Post("/cooking/kitchen/attic", url.Values{"name": {"x"}}).OK(404)
	b.Post("/cooking/kitchen/attic/remove", url.Values{"was": {"x"}}).OK(404)
}

func TestGuestPages(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	const tastes, guests = "/cooking/kitchen/tastes", "/cooking/kitchen/guests"
	do := func(path string, form url.Values, want string) {
		t.Helper()
		b.Post(path, form).To(tastes)
		if got := shelves(b.Get(tastes).OK(200).Lacks("[cooking.", "[act.")); got != want {
			t.Errorf("after %v on %s:\n%s\nwant\n%s", form, path, got, want)
		}
	}
	b.Get(tastes).OK(200).Has("Nothing here yet").Lacks("Guests")
	b.Get(tastes+"/item").OK(200).Has("Add a taste", `value="0" checked`, `name="who" value="g:">Someone new`, `name="guest" value=""`)
	b.Get(tastes+"/item?who=g:").OK(200).Has("<h1>Add a guest</h1>", `value="g:" checked`).Lacks(`value="0" checked`)
	b.Post(tastes, url.Values{"name": {"Nuts"}, "strength": {"never"}, "who": {"g:"}, "guest": {" "}}).OK(422).
		Has("Say who visits", `value="g:" checked`, `name="name" value="Nuts"`)
	b.Post(tastes, url.Values{"name": {"Nuts"}, "strength": {"never"}, "who": {"g:"}, "guest": {"SAM"}}).OK(422).
		Has("SAM lives here", `value="g:" checked`, `name="guest" value="SAM"`)
	do(tastes, url.Values{"name": {"Nuts"}, "strength": {"never"}, "who": {"g:"}, "guest": {"Kim & Co"}, "note": {"all"}}, "Guests: Kim &amp; Co, Nuts (all) Never,")
	b.Get(tastes + "/item").Has(`value="g:Kim &amp; Co">Kim &amp; Co (guest)</label>`) // someone who lives here may have the name too
	do(tastes, url.Values{"name": {"Figs"}, "strength": {"loves"}, "who": {"g:Kim & Co"}}, "Guests: Kim &amp; Co, Nuts (all) Never, Figs Loves,")
	b.Post(tastes, url.Values{"name": {"figs"}, "strength": {"loves"}, "who": {"g:Kim & Co"}}).OK(422).Has("Figs is already there", `value="g:Kim &amp; Co" checked`)
	b.Get(tastes).Has(`href="/cooking/kitchen/tastes/item?who=g%3AKim&#43;%26&#43;Co"`, `href="/cooking/kitchen/guests/item?name=Kim&#43;%26&#43;Co"`,
		`href="/cooking/kitchen/tastes/item?name=Figs&amp;who=g%3AKim&#43;%26&#43;Co"`, `href="/cooking/kitchen/tastes/item?who=g%3A"`)
	b.Get(tastes+"/item?who=g:Kim+%26+Co").OK(200).Has("Add a taste", `value="g:Kim &amp; Co" checked`)
	b.Get(tastes+"/item?name=figs&who=g:kim+%26+co").OK(200).Has(`name="was" value="Figs"`, `type="hidden" name="who" value="g:Kim &amp; Co"`, `value="loves" checked`)
	b.Get(tastes + "/item?name=Figs&who=g:Jo").OK(404)
	b.Get(tastes + "/item?name=Figs").OK(404) // not everyone's
	do(tastes, url.Values{"was": {"Figs"}, "who": {"g:Kim & Co"}, "strength": {"avoid"}}, "Guests: Kim &amp; Co, Nuts (all) Never, Figs Avoid,")
	do(tastes+"/remove", url.Values{"was": {"Figs"}, "who": {"g:Kim & Co"}}, "Guests: Kim &amp; Co, Nuts (all) Never,")

	b.Get(guests).To(tastes)
	b.Get(guests+"/item").OK(200).Has("Add a guest").Lacks(`name="note"`, `type="radio"`)
	do(guests, url.Values{"name": {"Jo"}}, "Guests: Jo, Kim &amp; Co, Nuts (all) Never,")
	b.Post(guests, url.Values{"name": {"jo"}}).OK(422).Has("Jo is already there")
	b.Get(guests+"/item?name=jo").OK(200).Has(`name="was" value="Jo"`, "<h1>Jo</h1>").Lacks("shown_")
	b.Get(guests + "/item?name=Robin").OK(404)
	b.Post(guests, url.Values{"was": {"Jo"}, "name": {"Sam"}}).OK(422).Has("Sam lives here", `name="was" value="Jo"`)
	do(guests, url.Values{"was": {"Jo"}, "name": {"Joan"}}, "Guests: Joan, Kim &amp; Co, Nuts (all) Never,")

	// A guest who's removed while a taste of theirs is written: it's still
	// theirs, not everyone's.
	do(guests+"/remove", url.Values{"was": {"Kim & Co"}}, "Guests: Joan,")
	b.Post(guests+"/remove", url.Values{"was": {"Kim & Co"}}).OK(404)
	b.Post(tastes, url.Values{"was": {"Nuts"}, "name": {"All nuts"}, "strength": {"never"}, "who": {"g:Kim & Co"}}).OK(422).
		Has("Nuts isn&#39;t in the kitchen any more", `value="g:" checked`, `name="guest" value="Kim &amp; Co"`).Lacks(`value="0" checked`)
	do(tastes, url.Values{"name": {"Soup"}, "strength": {"loves"}, "who": {"0"}}, "All of us: Soup Loves, | Guests: Joan,")
	b.Get("/history").Has("Removed a guest: Kim &amp; Co", "Renamed a guest: Joan", "Added a guest: Jo")
}

var hiddenField = regexp.MustCompile(`<input type="hidden" name="([^"]*)" value="([^"]*)">`)

// TestKitchenFormTogether: a form changes what its user changed in it, not
// what someone else did since it was opened.
func TestKitchenFormTogether(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	const at = "/cooking/kitchen/"
	// open is the hidden part of a thing's form.
	open := func(r *webtest.Response) url.Values {
		f := url.Values{}
		for _, m := range hiddenField.FindAllStringSubmatch(r.Body.String(), -1) {
			f.Set(m[1], html.UnescapeString(m[2]))
		}
		return f
	}
	with := func(f url.Values, more ...string) url.Values {
		for i := 0; i < len(more); i += 2 {
			f.Set(more[i], more[i+1])
		}
		return f
	}
	for _, c := range []struct {
		part, field string
		new         url.Values
		other       url.Values // someone else's change meanwhile
		sent        []string   // the form, with one change of ours
		want        string
	}{
		{"stock", "tier", url.Values{"tier": {"always"}, "category": {"Jars"}, "note": {"white"}}, url.Values{"tier": {"usually"}, "category": {"Asian"}},
			[]string{"tier", "always", "category", "Jars", "note", "red"}, "Usually: Miso (Asian · red),"},
		{"stock", "note", url.Values{"tier": {"always"}, "note": {"white"}}, url.Values{"note": {"red"}},
			[]string{"tier", "sometimes", "category", "", "note", "white"}, "Sometimes: Miso (red),"},
		{"tastes", "strength", url.Values{"strength": {"loves"}, "who": {"2"}}, url.Values{"strength": {"never"}, "who": {"2"}},
			[]string{"strength", "loves", "note", "raw"}, "sam: Miso (raw) Never, | Guests:"},
		{"equipment", "have", url.Values{"have": {"yes"}}, url.Values{"have": {"no"}},
			[]string{"have", "yes", "note", "lent"}, "We don&#39;t: Miso (lent),"},
		{"notes", "text", url.Values{"text": {"One\nTwo"}}, url.Values{"text": {"Three"}},
			[]string{"name", "Paste", "text", "One\r\nTwo"}, " Paste (Three),"},
	} {
		c.new.Set("name", "Miso")
		b.Post(at+c.part, c.new).To(kitchenURL(c.part))
		item := at + c.part + "/item?name=Miso"
		if c.part == "tastes" {
			item += "&who=2"
		}
		f := open(b.Get(item).OK(200))
		if !f.Has("shown_" + c.field) {
			t.Fatalf("%s: the form doesn't say what %s was: %v", c.part, c.field, f)
		}
		c.other.Set("was", "Miso")
		b.Post(at+c.part, c.other).To(kitchenURL(c.part))
		f = with(with(f, "name", "Miso"), c.sent...)
		b.Post(at+c.part, f).To(kitchenURL(c.part))
		if got := shelves(b.Get(kitchenURL(c.part))); got != c.want {
			t.Errorf("%s: %s\nwant %s", c.part, got, c.want)
		}
		b.Post(at+c.part+"/remove", url.Values{"was": {f.Get("name")}, "who": {f.Get("who")}}).To(kitchenURL(c.part))
	}
	// Gone meanwhile, it isn't put back by a form that says more of it.
	for part, f := range map[string]url.Values{
		"stock":     {"tier": {"sometimes"}, "shown_tier": {"always"}, "note": {"red"}, "shown_note": {"white"}},
		"tastes":    {"strength": {"never"}, "shown_strength": {"loves"}, "who": {"2"}},
		"equipment": {"have": {"no"}, "shown_have": {"yes"}},
		"notes":     {"text": {"Four"}, "shown_text": {"Three"}},
	} {
		page := b.Post(at+part, with(f, "was", "Miso", "name", "Miso paste")).OK(422).
			Has("Miso isn&#39;t in the kitchen any more", `value="Miso paste"`).Lacks("shown_", `name="was"`)
		if part == "notes" {
			page.Has(">Four</textarea>")
		}
	}
	b.Post(at+"stock", url.Values{"was": {"Miso"}, "out": {"yes"}}).OK(404) // no form to show
	// Two texts for a note: the second says what it goes over.
	b.Post(at+"notes", url.Values{"name": {"Miso"}, "text": {"One"}}).To(kitchenURL("notes"))
	note := open(b.Get(at + "notes/item?name=Miso").OK(200))
	theirs := url.Values{"was": {"Miso"}, "name": {"Miso"}, "text": {"Two\r\nlines"}, "shown_text": {"One"}}
	b.Post(at+"notes", theirs).To(kitchenURL("notes"))
	b.Post(at+"notes", theirs).To(kitchenURL("notes")) // the same again isn't another's
	note = open(b.As(webtest.Sam).Post(at+"notes", with(note, "name", "Miso", "text", "Three")).OK(422).
		Has("Someone has changed this", ">Three</textarea>"))
	b.As(webtest.Sam).Post(at+"notes", with(note, "name", "Miso", "text", "Three")).To(kitchenURL("notes"))
	if got := shelves(b.Get(kitchenURL("notes"))); got != " Miso (Three)," {
		t.Error(got)
	}

	// A save sent again, its answer lost, is one, with its new name too.
	twice := with(open(b.Get(at+"notes/item?name=Miso").OK(200)), "name", "Paste", "text", "Three")
	b.Post(at+"notes", twice).To(kitchenURL("notes"))
	b.Post(at+"notes", twice).To(kitchenURL("notes"))
	b.Get(kitchenURL("notes")).Has("Undo")

	// A name left alone stays as someone else has put it.
	b.Post(at+"stock", url.Values{"name": {"Miso"}, "tier": {"always"}}).To(kitchenURL("stock"))
	b.Post(at+"stock", url.Values{"was": {"Miso"}, "name": {"miso"}}).To(kitchenURL("stock"))
	b.Post(at+"stock", url.Values{"was": {"Miso"}, "name": {"Miso"}, "note": {"red"}}).To(kitchenURL("stock"))
	if got := shelves(b.Get(kitchenURL("stock"))); got != "Always: miso (red)," {
		t.Error(got)
	}
	// Refused, the form still knows what it showed.
	b.Post(at+"stock", url.Values{"was": {"Miso"}, "name": {" "}, "tier": {"daily"}, "shown_tier": {"always"}, "shown_note": {"white"}, "note": {"red"}}).OK(422).
		Has(`name="shown_tier" value="always"`, `name="shown_note" value="white"`, `name="was" value="Miso"`).Lacks("shown_text")
	b.Get(at + "stock/item").OK(200).Lacks("shown_")
}
