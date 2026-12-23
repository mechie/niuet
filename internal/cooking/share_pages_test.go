package cooking

import (
	"bytes"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
)

func TestSharedPhotos(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	buns := add(t, b.s, Details{Title: "Buns"}, Content{})
	stew := add(t, b.s, Details{Title: "Stew"}, Content{})
	gone := add(t, b.s, Details{Title: "Gone", Status: Archived}, Content{})
	b.cook(t, gone, CookLog{On: "2026-02-28"})
	for range lately {
		b.cook(t, buns, CookLog{On: "2026-01-10", By: []int64{1}})
	}
	b.cook(t, stew, CookLog{On: "2026-02-20", By: []int64{1, 2}}) // 7
	b.Get(share).OK(200).Has("What is it of?", `accept="image/jpeg,image/png,image/webp" multiple required`).Lacks("Cooked lately")
	b.Send(share, nil, "photos", nil).To(share)
	b.Send(share, nil, "photos", []byte("no")).OK(422).Has("can open")

	// A phone shares them as large as they are.
	large := append(picture(t), make([]byte, 5<<20)...)
	b.Send(share, nil, "photos", large, large, large, large, large, large, large).OK(303)
	b.Send("/cooking/r/1/photos", nil, "photos", large, large, large, large, large, large, large).OK(413)

	send := func() (at string, names []string) {
		at = b.Send(share, nil, "photos", picture(t), picture(t)).OK(303).Header().Get("Location")
		u, err := url.Parse(at)
		if err != nil || u.Path != share || len(u.Query()["photo"]) != 2 {
			t.Fatalf("led to %s (%v)", at, err)
		}
		return at, u.Query()["photo"]
	}
	at, names := send()
	page := b.Get(at).OK(200).Has("Cooked lately", `name="photo" value="`+names[0]+`"`, `src="/photos/`+strings.TrimSuffix(names[1], ".jpg")+`-t.jpg"`,
		"20 Feb 2026", "alex and sam", `value="recipe:1"`, `value="recipe:2"`).Lacks("Gone", "recipe:3", `value="cook:2"`)
	if s := page.Body.String(); strings.Index(s, `value="cook:7"`) > strings.Index(s, `value="cook:6"`) || strings.Count(s, `value="cook:`) != lately {
		t.Errorf("the cooks aren't the last %d, latest first:\n%s", lately, s)
	}
	b.Get(at+"&q=ste").OK(200).Has(`value="recipe:2"`, `value="cook:6"`, "<p data-say hidden>One recipe</p>").Lacks(`value="recipe:1"`)
	b.Get(at + "&q=xyz").OK(200).Has("not-found.svg")

	keep := func(to string, names ...string) url.Values { return url.Values{"to": {to}, "photo": names} }
	b.Post(share+"/keep", keep("cook:7", names...)).To("/cooking/r/2")
	if r := recipe(t, b.s, stew, 0); len(r.Photos) != 0 || len(r.Cooks[0].Photos) != 2 || r.Cover.Name != names[0] || r.Cover.W != 40 || r.Cover.H != 30 {
		t.Errorf("got %+v", r)
	}
	// Sent twice, the second changes nothing.
	b.Post(share+"/keep", keep("cook:7", names...)).OK(409)

	_, names = send()
	b.Post(share+"/keep", keep("recipe:9", names...)).OK(404)
	b.Post(share+"/keep", keep("cook:9", names...)).OK(404)
	b.Post(share+"/keep", keep("", names...)).OK(404)
	b.Post(share+"/keep", keep("recipe:1", "../niuet.db")).OK(404)
	b.Get(share + "?photo=abcdefghijklmnopqrstuvwxyz.jpg").OK(404)
	b.Post(share+"/keep", keep("recipe:1", names...)).To("/cooking/r/1")
	if r := recipe(t, b.s, buns, 0); len(r.Photos) != 2 {
		t.Errorf("got %+v", r)
	}
}

// What a photo ever was in keeps its file.
func TestPhotosKept(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	id := add(t, b.s, Details{Title: "Buns"}, Content{})
	b.Send(Path(id, "")+"/photos", nil, "photos", picture(t))
	b.Send(share, nil, "photos", picture(t))
	action, err := b.s.RemovePhoto(t.Context(), house.By{User: 1}, 1)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now() // the files are really of now
	for _, c := range []struct{ hours, deleted, left int }{{23, 0, 4}, {25, 2, 2}, {900, 0, 2}} {
		if n, err := b.App.Photos.Prune(t.Context(), b.House.DB, now.Add(time.Duration(c.hours)*time.Hour)); n != c.deleted || err != nil || b.kept(t) != c.left {
			t.Errorf("after %d hours: deleted %d (%v), %d are left", c.hours, n, err, b.kept(t))
		}
	}
	undo(t, b.s, action)
	b.Get(recipe(t, b.s, id, 0).Photos[0].URL()).OK(200)
}

// One someone is about to say what of isn't deleted then, however long ago
// it came, and neither is it left without its thumbnail.
func TestPruneSpares(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	files := b.App.Photos
	old := time.Now().Add(-48 * time.Hour)
	age := func(names ...string) {
		t.Helper()
		for _, n := range names {
			if err := os.Chtimes(filepath.Join(files.Dir, n), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	var kept []photos.File
	for range 2 {
		f, err := files.Save(bytes.NewReader(picture(t)))
		if err != nil {
			t.Fatal(err)
		}
		age(f.Name, path.Base(f.Thumb()))
		kept = append(kept, f)
	}
	cut := kept[0].Name + ".1234567.tmp"
	if err := os.WriteFile(filepath.Join(files.Dir, cut), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	age(cut)
	if _, err := files.File(kept[1].Name); err != nil {
		t.Fatal(err)
	}
	if n, err := files.Prune(t.Context(), b.House.DB, time.Now()); n != 3 || err != nil {
		t.Errorf("deleted %d (%v), want the first one's 3", n, err)
	}
	b.Get(kept[1].URL()).OK(200)
	b.Get(kept[1].Thumb()).OK(200)
	if _, err := files.File(kept[0].Name); err == nil {
		t.Error("the first is still there")
	}
}

// Once what someone took away can't be brought back, its photos go. Those
// still there stay, though the log no longer says how they came.
func TestPruneForgotten(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	files := b.App.Photos
	id := add(t, b.s, Details{Title: "Stew"}, Content{})
	for range 2 {
		f, err := files.Save(bytes.NewReader(picture(t)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.s.AddPhotos(t.Context(), alex, id, 0, []photos.File{f}); err != nil {
			t.Fatal(err)
		}
	}
	both := recipe(t, b.s, id, 0).Photos
	if _, err := b.s.RemovePhoto(t.Context(), alex, both[0].ID); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(48 * time.Hour)
	prune := func(want int) {
		t.Helper()
		if n, err := files.Prune(t.Context(), b.House.DB, later); n != want || err != nil {
			t.Errorf("deleted %d (%v), want %d", n, err, want)
		}
	}
	prune(0)
	if _, err := b.House.Forget(t.Context(), later); err != nil {
		t.Fatal(err)
	}
	prune(2)
	b.Get(both[0].URL()).OK(404)
	b.Get(both[1].URL()).OK(200)
}
