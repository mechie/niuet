package cooking

import (
	"bytes"
	"image"
	"image/png"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/web/webtest"
)

func picture(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// kept is how many files of photos there are, two for each.
func (b browser) kept(t *testing.T) int {
	t.Helper()
	files, err := os.ReadDir(b.App.Photos.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(files)
}

func TestRecipePhotos(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	at := Path(id, "Buns")
	b.Get(at).OK(200).Has(`action="`+at+`/photos" enctype="multipart/form-data"`, `accept="image/jpeg,image/png,image/webp" multiple required`).Lacks("<h2>Photos", "<img class")
	b.Get(home).OK(200).Lacks("<img class")

	b.Send(at+"/photos", nil, "photos", picture(t), nil, picture(t)).To("/cooking/r/1#photos")
	r := recipe(t, b.s, id, 0)
	if len(r.Photos) != 2 || r.Cover != r.Photos[0].File || r.Photos[1].Who != "alex" || r.Photos[1].W != 40 || r.Photos[1].H != 30 || !r.Photos[1].At.Equal(webtest.Now) {
		t.Fatalf("got %+v, cover %+v", r.Photos, r.Cover)
	}
	first, second := r.Photos[0], r.Photos[1]
	b.Get(at).OK(200).Has("Added photos to Buns", "<h2>Photos", `href="/cooking/photos/1"><img src="`+first.Thumb(), second.Thumb(), `alt="Photo of Buns"`, `<img class="dish" src="`+first.Thumb())
	b.Get(home).OK(200).Has(`<img class="dish" src="` + first.Thumb())
	b.Get(first.URL()).OK(200)

	const page = "/cooking/photos/2"
	b.Get(page).OK(200).Has(second.URL(), `width="40" height="30"`, "alex, 1 Mar 2026", "Use it as the recipe", `href="`+at+`"`).Lacks("Use the drawing")
	b.Post(page, url.Values{"caption": {" Out of  the oven "}}).To(at)
	b.Get(page).Has(`alt="Out of the oven"`, `name="caption" value="Out of the oven"`, `name="was" value="Out of the oven"`)
	b.Post(page, url.Values{"was": {""}, "caption": {""}}).To(at) // opened before that, and saved as it was
	b.Get(page).Has(`alt="Out of the oven"`)
	b.Post(page, url.Values{"was": {""}, "caption": {"Hot"}}).OK(409)
	b.Get(page).Has(`alt="Out of the oven"`)
	b.Post(page, url.Values{"cover": {"yes"}}).To(at)
	b.Get(at).Has("Changed the picture of Buns", `<img class="dish" src="`+second.Thumb(), `alt="Out of the oven"`)
	b.Get(page).Has("Use the drawing again").Lacks("Use it as")
	b.Get("/cooking/photos/1").Has("Use it as")
	b.Post(page, url.Values{"cover": {"no"}}).To(at)
	b.Get(at).Lacks("<img class")
	b.Send(at+"/photos", nil, "photos", picture(t)).To("/cooking/r/1#photos")
	b.Get(at).Lacks("<img class") // the drawing was picked
	b.Post("/cooking/photos/3", url.Values{"remove": {"1"}}).To(at)
	b.Post(page, url.Values{"cover": {"yes"}}).To(at)
	b.Post(page, url.Values{"remove": {"1"}}).To(at)
	b.Get(at).Has("Removed a photo of Buns").Lacks("<img class", second.Thumb())
	b.Get(page).OK(404)
	b.Post(page, url.Values{"remove": {"1"}}).OK(404)

	// The files stay, so that it can come back.
	acts, err := b.House.History(t.Context(), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	undo(t, b.s, acts[0].ID)
	if r := recipe(t, b.s, id, 0); r.Cover != second.File || len(r.Photos) != 2 || b.kept(t) != 6 {
		t.Errorf("brought back: %+v, %d files", r, b.kept(t))
	}

	// A photo of nothing isn't kept.
	b.Send("/cooking/r/9/photos", nil, "photos", picture(t)).OK(404)
	b.Send(at+"/photos", nil, "photos", picture(t), []byte("not one")).OK(422).Has("isn&#39;t a photo Niuet can open")
	b.Send(at+"/photos", nil, "photos", nil).OK(422).Has("Pick a photo first")
	b.Post(at+"/photos", url.Values{}).OK(422).Has("Pick a photo first")
	b.Send(at+"/photos", nil, "photos", make([][]byte, 13)...).OK(422).Has("12 is the most")
	if n := b.kept(t); n != 6 {
		t.Errorf("%d files, want 6", n)
	}

	action, err := b.s.Delete(t.Context(), house.By{User: 1}, id)
	if err != nil {
		t.Fatal(err)
	}
	b.Get("/cooking/photos/1").OK(404)
	undo(t, b.s, action)
	if r := recipe(t, b.s, id, 0); r.Cover != second.File || len(r.Photos) != 2 {
		t.Errorf("brought back: %+v", r)
	}
}

// Photos sent twice, their answer lost, are added once.
func TestPhotosSentTwice(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	at := Path(id, "Buns")
	keys := regexp.MustCompile(`name="key" value="([^"]+)"`)
	want := func(n int) {
		t.Helper()
		if r := recipe(t, b.s, id, 0); len(r.Photos) != n {
			t.Errorf("%d photos, want %d", len(r.Photos), n)
		}
	}
	twice := func(to, back string, form url.Values) {
		t.Helper()
		b.Send(to, form, "photos", picture(t)).To(back)
		b.Send(to, form, "photos", picture(t)).To(back)
		b.Get(at).OK(200).Has("Undo")
	}
	key := func(path string) string { return keys.FindStringSubmatch(b.Get(path).OK(200).Body.String())[1] }
	twice(at+"/photos", "/cooking/r/1#photos", url.Values{"key": {key(at)}})
	want(1)
	b.cook(t, id, CookLog{})
	const cook = "/cooking/cooks/1"
	twice(cook, at, url.Values{"was": {startedFrom(t, b.Get(cook))}, "notes": {"Good"}, "key": {key(cook)}})
	if c, err := b.s.Cook(t.Context(), 1); err != nil || len(c.Photos) != 1 {
		t.Errorf("%+v, %v", c.Photos, err)
	}
}

// With its cover removed, a recipe shows its drawing, but nobody picked
// it: a new photo takes its place, though there are others.
func TestCoverAfterRemoved(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	at := Path(id, "Buns")
	b.Send(at+"/photos", nil, "photos", picture(t), nil, picture(t)).To("/cooking/r/1#photos")
	b.Post("/cooking/photos/1", url.Values{"remove": {"1"}}).To(at)
	if r := recipe(t, b.s, id, 0); r.Cover.Name != "" {
		t.Errorf("removed, the cover is %+v", r.Cover)
	}
	b.Send(at+"/photos", nil, "photos", picture(t), nil, picture(t)).To("/cooking/r/1#photos")
	if r := recipe(t, b.s, id, 0); len(r.Photos) != 3 || r.Cover != r.Photos[1].File {
		t.Errorf("got %+v, cover %+v", r.Photos, r.Cover)
	}

	// Picked again after the drawing was, a cover that goes leaves the
	// place to the next one too.
	b.Post("/cooking/photos/3", url.Values{"cover": {"no"}}).To(at)
	b.Post("/cooking/photos/2", url.Values{"cover": {"yes"}}).To(at)
	b.Post("/cooking/photos/2", url.Values{"remove": {"1"}}).To(at)
	b.Send(at+"/photos", nil, "photos", picture(t)).To("/cooking/r/1#photos")
	if r := recipe(t, b.s, id, 0); len(r.Photos) != 3 || r.Cover != r.Photos[2].File {
		t.Errorf("got %+v, cover %+v", r.Photos, r.Cover)
	}
}

func TestCookPhotos(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	other := add(t, b.s, Details{Title: "Rolls"}, Content{})
	at := Path(id, "Buns")
	b.Send(at+"/cook", url.Values{"rating": {"9"}}, "photos", picture(t)).To(at)
	b.Send(at+"/cook", url.Values{"notes": {"Again"}}, "photos", nil).To(at)
	r := recipe(t, b.s, id, 0)
	if len(r.Photos) != 0 || len(r.Cooks) != 2 || len(r.Cooks[1].Photos) != 1 || len(r.Cooks[0].Photos) != 0 || r.Cover != r.Cooks[1].Photos[0].File {
		t.Fatalf("got %+v", r)
	}
	b.Get(at).OK(200).Has(`<a href="/cooking/photos/1">`).Lacks("<h2>Photos")

	cook := cookURL(r.Cooks[1].ID)
	b.Get(cook).OK(200).Has(`<a href="/cooking/photos/1">`, `enctype="multipart/form-data"`)
	b.Send(cook, url.Values{"was": {startedFrom(t, b.Get(cook))}, "rating": {"9"}}, "photos", picture(t)).To(at)
	c, err := b.s.Cook(t.Context(), r.Cooks[1].ID)
	if err != nil || len(c.Photos) != 2 || c.Photos[1].Cook != c.ID {
		t.Errorf("got %+v (%v)", c, err)
	}

	// Refused for whatever reason, no photo is left behind.
	before := b.kept(t)
	b.Send(at+"/cook", url.Values{"on": {"soon"}}, "photos", picture(t)).OK(422).Has("That isn&#39;t a date.", "Pick the photos again")
	b.Send(at+"/cook", url.Values{"on": {"soon"}}, "photos", nil).OK(422).Lacks("Pick the photos again")
	b.Send(at+"/cook", url.Values{"notes": {"Mine"}}, "photos", []byte("no")).OK(422).Has("can open", "Mine")
	b.Send(cook, url.Values{"was": {startedFrom(t, b.Get(cook))}, "on": {"soon"}}, "photos", picture(t)).OK(422)
	b.Send(cook, url.Values{"was": {startedFrom(t, b.Get(cook))}, "notes": {"Mine"}}, "photos", []byte("no")).OK(422).Has("can open", "Mine")
	b.Send(at+"/cook", url.Values{"version": {"7"}}, "photos", picture(t)).OK(404)
	if n := b.kept(t); n != before {
		t.Errorf("%d files, want %d", n, before)
	}

	// Another recipe's cover is its own.
	b.Send(Path(other, "Rolls")+"/photos", nil, "photos", picture(t))
	action, err := b.s.DeleteCook(t.Context(), house.By{User: 1}, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r := recipe(t, b.s, id, 0); r.Cover.Name != "" {
		t.Errorf("the cover is still %+v", r.Cover)
	}
	if r := recipe(t, b.s, other, 0); r.Cover.Name == "" || len(r.Photos) != 1 {
		t.Errorf("the other recipe: %+v", r)
	}
	undo(t, b.s, action)
	if c, err := b.s.Cook(t.Context(), c.ID); err != nil || len(c.Photos) != 2 {
		t.Errorf("brought back: %+v (%v)", c, err)
	}
}

// Doing nothing to a photo is no action.
func TestPhotoUnchanged(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	b.Send(Path(id, "")+"/photos", nil, "photos", picture(t), picture(t))
	by := house.By{User: 1}
	for name, do := range map[string]func() (int64, error){
		"same caption":   func() (int64, error) { return b.s.Caption(t.Context(), by, 1, "", "") },
		"already cover":  func() (int64, error) { return b.s.Cover(t.Context(), by, 1, true) },
		"not the cover":  func() (int64, error) { return b.s.Cover(t.Context(), by, 2, false) },
		"no such photo ": func() (int64, error) { return b.s.RemovePhoto(t.Context(), by, 3) },
	} {
		if action, err := do(); action != 0 || (err != nil) != (name == "no such photo ") {
			t.Errorf("%s: action %d (%v)", name, action, err)
		}
	}
}

func TestPhotosForAssistant(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	b.Send(Path(id, "")+"/photos", nil, "photos", picture(t))
	b.Send(Path(id, "")+"/cook", nil, "photos", picture(t))
	if _, err := b.s.Caption(t.Context(), house.By{User: 1}, 2, "", "Risen"); err != nil {
		t.Fatal(err)
	}
	tl := &tools{Store: b.s, c: web.Caller{URL: "https://niuet.example.ts.net"}}
	const want = "\nPhotos, for the user to open\n- https://niuet.example.ts.net/cooking/photos/1\n- https://niuet.example.ts.net/cooking/photos/2: Risen\n"
	if got := tl.text(recipe(t, b.s, id, 0)); !strings.HasSuffix(got, want) {
		t.Errorf("got %s", got)
	}
}
