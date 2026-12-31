package export_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/cooking"
	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/demo"
	"github.com/mechie/niuet/internal/export"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/lists"
	"github.com/mechie/niuet/internal/notes"
	"github.com/mechie/niuet/internal/photos"
)

var now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func write(t *testing.T, h *house.House, files *photos.Files) map[string]string {
	t.Helper()
	var b bytes.Buffer
	if err := export.Write(t.Context(), &b, h, files, []export.Section{cooking.Export, lists.Export, notes.Export}, "v9"); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if _, again := out[f.Name]; again || !filepath.IsLocal(f.Name) {
			t.Errorf("a file called %q", f.Name)
		}
		if !f.Modified.Equal(now) {
			t.Errorf("%s is from %s", f.Name, f.Modified)
		}
		out[f.Name] = string(text)
	}
	return out
}

type everything struct {
	App, Version, Exported string
	People                 []map[string]any
	History                []map[string]any
	Tables                 map[string][]map[string]any
}

func TestWrite(t *testing.T) {
	t.Parallel()
	h := &house.House{DB: dbtest.Migrated(t), Now: func() time.Time { return now }}
	files := &photos.Files{Dir: t.TempDir()}
	if err := demo.Seed(t.Context(), h, files, "alex@example.com", now); err != nil {
		t.Fatal(err)
	}
	// One that was taken away stays for an undo, and out of the export.
	var id int64
	var taken photos.File
	if err := h.DB.QueryRow(`SELECT id, file FROM cooking_photos ORDER BY id LIMIT 1`).Scan(&id, &taken.Name); err != nil {
		t.Fatal(err)
	}
	if _, err := (&cooking.Store{House: h}).RemovePhoto(t.Context(), house.By{User: 1}, id); err != nil {
		t.Fatal(err)
	}
	got := write(t, h, files)
	for _, name := range taken.Files() {
		if _, err := os.Stat(filepath.Join(files.Dir, name)); err != nil {
			t.Errorf("an undo has no photo to bring back: %v", err)
		}
		if _, ok := got["photos/"+name]; ok {
			t.Errorf("%s was taken away, and is in it", name)
		}
	}

	var all everything
	if err := json.Unmarshal([]byte(got["niuet.json"]), &all); err != nil {
		t.Fatal(err)
	}
	if all.App != "niuet" || all.Version != "v9" || all.Exported != "2026-03-01T12:00:00Z" {
		t.Errorf("%q %q %q", all.App, all.Version, all.Exported)
	}
	if len(all.People) != 2 || all.People[0]["name"] != "Alex" {
		t.Errorf("people: %v", all.People)
	}
	count := func(table string) (n int) {
		if err := h.DB.QueryRow(`SELECT count(*) FROM ` + db.QuoteIdent(table)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count("actions"); n == 0 || len(all.History) != n || all.History[0]["id"] != 1.0 {
		t.Errorf("%d actions of %d", len(all.History), n)
	}
	if len(all.Tables) != len(db.Audited()) {
		t.Errorf("%d tables of %d", len(all.Tables), len(db.Audited()))
	}
	for name, rows := range all.Tables {
		if n := count(name); n == 0 || len(rows) != n {
			t.Errorf("%s: %d rows of %d", name, len(rows), n)
		}
	}
	for name, text := range got {
		if strings.Contains(text, "@example.com") {
			t.Errorf("a login is in %s", name)
		}
	}

	for _, name := range []string{"README.md", "kitchen.md", "lists.md", "recipes/2-smoky-black-bean-chili.md", "notes/archived/7-old-boiler.md"} {
		if got[name] == "" {
			t.Errorf("no %s", name)
		}
	}
	var kept []string
	for _, p := range slices.Concat(all.Tables["cooking_photos"], all.Tables["notes_photos"]) {
		kept = append(kept, photos.File{Name: p["file"].(string)}.Files()...)
	}
	if len(kept) == 0 {
		t.Error("the demo has no photos")
	}
	inZip := 0
	for name := range got {
		if strings.HasPrefix(name, "photos/") {
			inZip++
		}
	}
	if inZip != len(kept) {
		t.Errorf("%d photo files of %d", inZip, len(kept))
	}
	for _, name := range kept {
		want, err := os.ReadFile(filepath.Join(files.Dir, name))
		if err != nil || got["photos/"+name] != string(want) {
			t.Errorf("%s isn't the photo (%v)", name, err)
		}
	}
	for _, p := range slices.Concat(all.Tables["cooking_photos"], all.Tables["notes_photos"]) {
		if !strings.Contains(strings.Join(texts(got), ""), "](../photos/"+p["file"].(string)+")") {
			t.Errorf("no recipe shows %s", p["file"])
		}
	}
	// One that was cut short to nothing is left out, as if it were gone.
	if err := os.Truncate(filepath.Join(files.Dir, kept[0]), 0); err != nil {
		t.Fatal(err)
	}
	got = write(t, h, files)
	if _, ok := got["photos/"+kept[0]]; ok || got["photos/"+kept[1]] == "" {
		t.Error("an empty file is in the export, or what comes after isn't")
	}
}

func texts(files map[string]string) (out []string) {
	for name, text := range files {
		if strings.HasSuffix(name, ".md") {
			out = append(out, text)
		}
	}
	return out
}

func TestWriteEmpty(t *testing.T) {
	t.Parallel()
	h := &house.House{DB: dbtest.Migrated(t), Now: func() time.Time { return now }}
	got := write(t, h, &photos.Files{Dir: filepath.Join(t.TempDir(), "none")})
	var all everything
	if err := json.Unmarshal([]byte(got["niuet.json"]), &all); err != nil {
		t.Fatal(err)
	}
	if rows, ok := all.Tables["notes_notes"]; !ok || rows == nil || len(rows) != 0 {
		t.Errorf("%v, %v", rows, ok)
	}
}

// What's deleted while it's being written is in all of it, or in none.
func TestWriteMeanwhile(t *testing.T) {
	t.Parallel()
	h := &house.House{DB: dbtest.Migrated(t), Now: func() time.Time { return now }}
	u, err := h.EnsureUser(t.Context(), "alex@example.com", "Alex")
	if err != nil {
		t.Fatal(err)
	}
	s, by := &cooking.Store{House: h}, house.By{User: u.ID}
	for _, title := range []string{"Buns", "Stew"} {
		if _, err := s.Add(t.Context(), by, cooking.Details{Title: title, Status: cooking.Statuses()[0]}, cooking.Content{}, false); err != nil {
			t.Fatal(err)
		}
	}
	deleting := func(ctx context.Context, h *house.House, file func(string, string) error) error {
		return cooking.Export(ctx, h, func(name, text string) error {
			if strings.HasPrefix(name, "recipes/1-") {
				if _, err := s.Delete(ctx, by, 2); err != nil {
					return err
				}
			}
			return file(name, text)
		})
	}
	var b bytes.Buffer
	if err := export.Write(t.Context(), &b, h, &photos.Files{Dir: t.TempDir()}, []export.Section{deleting}, "v9"); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := z.Open("recipes/2-stew.md"); err != nil {
		t.Error(err)
	}
	f, err := z.Open("niuet.json")
	if err != nil {
		t.Fatal(err)
	}
	if text, err := io.ReadAll(f); err != nil || !strings.Contains(string(text), `"Stew"`) {
		t.Errorf("it isn't in the data (%v): %s", err, text)
	}
}

type full struct{ left int }

func (f *full) Write(p []byte) (int, error) {
	if f.left -= len(p); f.left < 0 {
		return 0, errors.New("disk full")
	}
	return len(p), nil
}

// An export that couldn't be written whole never looks as if it was.
func TestWriteFails(t *testing.T) {
	t.Parallel()
	h := &house.House{DB: dbtest.Migrated(t), Now: func() time.Time { return now }}
	files := &photos.Files{Dir: t.TempDir()}
	var whole bytes.Buffer
	if err := export.Write(t.Context(), &whole, h, files, nil, "v9"); err != nil {
		t.Fatal(err)
	}
	for _, room := range []int{0, whole.Len() / 2, whole.Len() - 1} {
		if err := export.Write(t.Context(), &full{room}, h, files, nil, "v9"); err == nil {
			t.Errorf("wrote %d bytes in %d", whole.Len(), room)
		}
	}
	broken := func(context.Context, *house.House, func(string, string) error) error { return errors.New("broken") }
	if err := export.Write(t.Context(), io.Discard, h, files, []export.Section{broken}, "v9"); err == nil {
		t.Error("a section's error was lost")
	}
	if _, err := h.DB.Exec(`DROP TABLE lists_items; CREATE TABLE lists_items (id INTEGER PRIMARY KEY, x BLOB); INSERT INTO lists_items (x) VALUES (x'ff')`); err != nil {
		t.Fatal(err)
	}
	if err := export.Write(t.Context(), io.Discard, h, files, nil, "v9"); err == nil {
		t.Error("a row JSON can't hold was lost")
	}
}

func TestFileName(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Crème brûlée!":           "7-creme-brulee",
		"🍋":                       "7",
		strings.Repeat("a", 251):  "7-" + strings.Repeat("a", 100),
		strings.Repeat("ab ", 99): "7" + strings.Repeat("-ab", 33) + "-a",
		strings.Repeat("я", 99):   "7-" + strings.Repeat("я", 50),
	} {
		if got := export.FileName(7, title); got != want {
			t.Errorf("%.20s: %s, want %s", title, got, want)
		}
	}
}

func TestName(t *testing.T) {
	t.Parallel()
	if got := export.Name(now); got != "niuet-20260301.zip" {
		t.Error(got)
	}
}
