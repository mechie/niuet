package cooking

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/house"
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
	b.Get(at+"&q=ste").OK(200).Has(`value="recipe:2"`, `value="cook:6"`).Lacks(`value="recipe:1"`)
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
