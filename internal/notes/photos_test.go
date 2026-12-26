package notes

import (
	"bytes"
	"encoding/json"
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

func TestPhotos(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	s := &Store{House: b.App.House}
	b.Get(home).OK(200)
	id := s.add(t, Details{}, "Paint", "")
	other := s.add(t, Details{}, "Plants", "Fern.")
	at, page := noteURL(id), noteURL(id)+"/photos/2"
	b.Get(at).OK(200).Has(`action="` + at + `/photos" enctype="multipart/form-data"`).Lacks("<img src=\"/photos/")

	b.Send(at+"/photos", nil, "photos", picture(t), picture(t)).To(at + "#photos")
	n, err := s.Note(t.Context(), id, 0)
	if err != nil || len(n.Photos) != 2 || n.Photos[1].W != 40 || n.Photos[1].H != 30 || n.Photos[1].By == "" || !n.Photos[1].At.Equal(webtest.Now) || n.Current != 1 {
		t.Fatalf("%+v, %v", n, err)
	}
	first, second := n.Photos[0], n.Photos[1]
	b.Get(at).OK(200).Has("Added photos to Paint", `<a href="`+at+`/photos/1"><img src="`+first.Thumb(), second.Thumb(), `alt="Photo of Paint"`)
	b.Get(home).OK(200).Has(first.Thumb()).Lacks(second.Thumb())
	b.Get(noteURL(other)).OK(200).Lacks(first.Thumb())

	b.Get(page).OK(200).Has(second.URL(), `width="40" height="30"`, "1 Mar 2026", `href="`+at+`"`)
	b.Post(page, url.Values{"caption": {" The  tin "}}).To(at)
	b.Get(page).Has("Changed a photo of Paint", `alt="The tin"`, `value="The tin"`)
	b.Post(page, url.Values{"was": {""}, "caption": {""}}).To(at) // opened before that, and saved as it was
	b.Get(page).Has(`alt="The tin"`, `name="was" value="The tin"`)
	if action, err := s.Caption(t.Context(), alex, id, 2, "", "The tin"); action != 0 || err != nil {
		t.Errorf("the same caption: %d, %v", action, err)
	}

	// Sent twice, they're added once.
	keys := regexp.MustCompile(`name="key" value="([^"]+)"`)
	twice := url.Values{"key": {keys.FindStringSubmatch(b.Get(noteURL(other)).OK(200).Body.String())[1]}}
	b.Send(noteURL(other)+"/photos", twice, "photos", picture(t)).To(noteURL(other) + "#photos")
	b.Send(noteURL(other)+"/photos", twice, "photos", picture(t)).To(noteURL(other) + "#photos")
	if n, err := s.Note(t.Context(), other, 0); err != nil || len(n.Photos) != 1 {
		t.Errorf("sent twice: %+v, %v", n.Photos, err)
	}
	b.Get(noteURL(other)).Has("Added photos to Plants")

	// What an assistant is told of them, and what the export has.
	tl := &tools{Store: s, c: web.Caller{URL: "https://niuet.example.ts.net"}}
	full, err := tl.search(t.Context(), json.RawMessage(`{"note": 1}`))
	if want := "\n\nPhotos, for the user to open\n- https://niuet.example.ts.net/notes/1/photos/1\n- https://niuet.example.ts.net/notes/1/photos/2: The tin"; err != nil || !strings.HasSuffix(full, want) {
		t.Errorf("%s, %v", full, err)
	}
	exported := func(name, want string) {
		t.Helper()
		if err := Export(t.Context(), s.House, func(file, text string) error {
			if file == name && text != want {
				t.Errorf("%s: %q", name, text)
			}
			if file == name {
				want = ""
			}
			return nil
		}); err != nil || want != "" {
			t.Errorf("no %s (%v)", name, err)
		}
	}
	exported("notes/1-paint.md", "# Paint\n\n![Photo](.."+first.URL()+")\n\n![The tin](.."+second.URL()+")\n")
	if _, err := s.Edit(t.Context(), alex, id, 0, func(d *Details, _ *Content) { d.Archived = true }); err != nil {
		t.Fatal(err)
	}
	exported("notes/archived/1-paint.md", "# Paint\n\n![Photo](../.."+first.URL()+")\n\n![The tin](../.."+second.URL()+")\n")

	// An earlier version hasn't its photos: they're the note's.
	if _, err := s.Edit(t.Context(), alex, id, 1, func(_ *Details, c *Content) { c.Text = "White." }); err != nil {
		t.Fatal(err)
	}
	b.Get(at).OK(200).Has(first.Thumb())
	b.Get(at+"?version=1").OK(200).Lacks(first.Thumb(), "enctype")

	// One is only found on its own note.
	b.Get(noteURL(other) + "/photos/2").OK(404)
	b.Get("/notes/9/photos/2").OK(404)
	b.Post(noteURL(other)+"/photos/2", url.Values{"remove": {"1"}}).OK(404)
	b.Post(noteURL(other)+"/photos/2", url.Values{"caption": {"Mine"}}).OK(404)
	b.Post(noteURL(other)+"/photos/2", url.Values{"was": {"x"}, "caption": {"x"}}).OK(404)
	b.Post(page, url.Values{"was": {""}, "caption": {"The lid"}}).OK(409) // it's "The tin" by now

	b.Post(page, url.Values{"remove": {"1"}}).To(at)
	b.Get(at).Has("Removed a photo of Paint", first.Thumb()).Lacks(second.Thumb())
	b.Get(page).OK(404)
	acts, err := s.House.History(t.Context(), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.House.Undo(t.Context(), alex, acts[0].ID); err != nil {
		t.Fatal(err)
	}
	b.Get(page).OK(200)

	// A photo of nothing isn't kept.
	files := func() int {
		all, err := os.ReadDir(b.App.Photos.Dir)
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	b.Send("/notes/9/photos", nil, "photos", picture(t)).OK(404)
	b.Send(at+"/photos", nil, "photos", picture(t), []byte("not one")).OK(422).Has("isn&#39;t a photo Niuet can open")
	b.Send(at+"/photos", nil, "photos", nil).OK(422).Has("Pick a photo first")
	if n := files(); n != 6 {
		t.Errorf("%d files, want 6", n)
	}

	// They go with the note, and come back with it.
	gone, err := s.Delete(t.Context(), alex, id)
	if err != nil {
		t.Fatal(err)
	}
	b.Get(page).OK(404)
	if _, err := s.House.Undo(t.Context(), house.By{User: 1}, gone); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Note(t.Context(), id, 0); err != nil || len(n.Photos) != 2 || n.Photos[1].Caption != "The tin" {
		t.Errorf("brought back: %+v, %v", n, err)
	}
}
