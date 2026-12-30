package cooking

import (
	"errors"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/house"
)

func importing(t *testing.T, s *Store, file string, check bool) Imported {
	t.Helper()
	did, err := s.Import(t.Context(), strings.NewReader(file), check)
	if err != nil {
		t.Fatal(err)
	}
	return did
}

// The file the docs show, whole, so that both are true.
func TestImport(t *testing.T) {
	t.Parallel()
	doc, err := os.ReadFile("../../docs/self-hosting.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?s)```json\n({\n  \"recipes\".*?)```").FindSubmatch(doc)
	if m == nil {
		t.Fatal("no example in the docs")
	}
	file := string(m[1])
	s := newStore(t)
	const text = `R4 Lentil stew (keeper): 2 versions, 1 cook, 1 note
Miso: added, always, out right now
raw onion (Sam): added, avoid
peanuts (everyone): added, never
shellfish (Kim, a new guest): added, never
Pressure cooker: added
Blender: added
Batches: added
`
	counts := func() (n int) {
		t.Helper()
		if err := s.House.DB.QueryRow(`SELECT (SELECT count(*) FROM cooking_recipes) + (SELECT count(*) FROM cooking_stock) + (SELECT count(*) FROM actions)`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if did := importing(t, s, file, true); did.Text() != text || did.Action != 0 || counts() != 0 {
		t.Errorf("a check: %+v, %s; %d rows", did, did.Text(), counts())
	}
	did := importing(t, s, file, false)
	if did.Text() != text {
		t.Errorf("got\n%s", did.Text())
	}

	r, err := s.Recipe(t.Context(), 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	day := func(d int, m time.Month) time.Time { return time.Date(2026, m, d, 12, 0, 0, 0, time.UTC) }
	if v := r.Version; r.Current != 2 || v.Author != "Sam" || v.Reason != "Too thick" || !v.At.Equal(day(2, 2)) || len(v.Ingredients) != 4 ||
		len(v.Steps) != 2 || !strings.HasSuffix(v.Tips, "splash of water.") || v.Total != 75 {
		t.Errorf("version 2: %+v", v)
	}
	if len(r.Tags) != 1 || r.Dish.Vessel != "bowl" || r.Source == "" {
		t.Errorf("%+v", r.Details)
	}
	if n := r.Notes; len(n) != 1 || n[0].Who != "Sam" || n[0].Text != "Freezes well" || !n[0].At.Equal(day(20, 1)) {
		t.Errorf("notes: %+v", n)
	}
	c := r.Cooks[0]
	if len(r.Cooks) != 1 || c.Version != 1 || c.On != "2026-01-18" || len(c.By) != 2 || c.Changes != "Red lentils" || c.Notes != "Very thick" ||
		!reflect.DeepEqual(c.Ratings, []Rating{{0, "", 8}, {1, "Alex", 7}}) {
		t.Errorf("cook: %+v", c)
	}
	first, err := s.Recipe(t.Context(), 4, 1)
	if err != nil || first.Version.Author != "Alex" || first.Version.Tips != "Better the next day." || !first.Version.At.Equal(day(18, 1)) {
		t.Errorf("version 1: %+v, %v", first.Version, err)
	}

	// Again, it's all there already.
	_, err = s.Import(t.Context(), strings.NewReader(file), false)
	if err == nil || err.Error() != "recipe 1 (Lentil stew): there's already R4 Lentil stew" {
		t.Errorf("twice: %v", err)
	}
	// One undo takes it all out.
	a, err := s.House.Action(t.Context(), did.Action)
	if err != nil || a.Kind != "cooking.import" || a.Subject != "Lentil stew +7" || a.Who != "" {
		t.Errorf("%+v, %v", a, err)
	}
	if _, err := s.House.Undo(t.Context(), house.By{User: 1}, did.Action); err != nil {
		t.Fatal(err)
	}
	if n := counts(); n != 2 {
		t.Errorf("%d rows after the undo", n)
	}
}

func TestImportDefaults(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	did := importing(t, s, `{"recipes": [
		{"title": "Plain rice", "versions": [{"ingredients": [{"name": "rice", "amount": "to taste"}, {"name": "salt"}]}]},
		{"title": "Rice salad", "versions": [{"tips": "Cold."}], "cooks": [
			{"on": "2026", "ratings": [{"stars": 2}]},
			{"on": "2025-03", "ratings": [{"stars": 5}]},
			{"ratings": [{"stars": 5}]}]},
		{"title": "Rice pudding", "versions": [{}], "cooks": [{"ratings": [{"person": "sam", "stars": 4}]}]},
		{"title": "Old rice", "status": "archived", "versions": [{"by": "alex", "on": "2026-03-01"}], "cooks": [{}]}
	]}`, false)
	want := []ImportedRecipe{
		{Named: Named{1, "Plain rice"}, Status: Queued, Versions: 1, AsWritten: []string{`rice ("to taste")`}},
		{Named: Named{2, "Rice salad"}, Status: ToRetry, Versions: 1, Cooks: 3},
		{Named: Named{3, "Rice pudding"}, Status: Keeper, Versions: 1, Cooks: 1},
		{Named: Named{4, "Old rice"}, Status: Archived, Versions: 1, Cooks: 1},
	}
	if !reflect.DeepEqual(did.Recipes, want) {
		t.Errorf("got %+v", did.Recipes)
	}
	if text := did.Text(); !strings.HasPrefix(text, "R1 Plain rice (queued): 1 version, 0 cooks, 0 notes\n  kept as written, so they don't scale: rice (\"to taste\")\nR2 ") {
		t.Errorf("%s", text)
	}
	r, err := s.Recipe(t.Context(), 1, 0)
	if err != nil || r.Version.Author != "" || r.Version.At.Before(t0) {
		t.Errorf("%+v, %v", r.Version, err)
	}
	// What was said of today is from now, not from later today.
	early := &Store{House: &house.House{DB: s.House.DB, Now: func() time.Time { return time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC) }}}
	importing(t, early, `{"recipes": [{"title": "Toast", "versions": [{"on": "2026-12-24"}], "cooks": [{"on": "2026-12-24"}]}]}`, false)
	if r, err := s.Recipe(t.Context(), 5, 0); err != nil || r.Version.At.Hour() != 8 {
		t.Errorf("%+v, %v", r.Version, err)
	}
	// Nor is it from before what has no day, and is from now.
	east := time.FixedZone("", 14*60*60)
	late := &Store{House: &house.House{DB: s.House.DB, Now: func() time.Time { return time.Date(2026, 12, 25, 20, 0, 0, 0, east) }}}
	importing(t, late, `{"recipes": [{"title": "Pancakes", "versions": [{}, {"tips": "a", "on": "2026-12-25"}, {"tips": "b"}]}]}`, false)
	for n := 1; n <= 3; n++ {
		if r, err := s.Recipe(t.Context(), 6, n); err != nil || !r.Version.At.Equal(late.House.Today()) {
			t.Errorf("version %d: %+v, %v", n, r.Version, err)
		}
	}
	if _, err := late.Import(t.Context(), strings.NewReader(`{"recipes": [{"title": "Waffles", "versions": [{}, {"tips": "a", "on": "2026-12-24"}]}]}`), true); err == nil {
		t.Error("a version from the day before the last one's")
	}
	// A kitchen that's already so is no action, and one thing has no count.
	kitchen := `{"kitchen": {"stock": [{"name": "Miso", "tier": "always"}]}}`
	did = importing(t, s, kitchen, false)
	if a, err := s.House.Action(t.Context(), did.Action); err != nil || a.Subject != "Miso" {
		t.Errorf("%+v, %v", a, err)
	}
	if _, err := s.House.EnsureUser(t.Context(), "kim@example.com", "Kim Vila"); err != nil {
		t.Fatal(err)
	}
	did = importing(t, s, `{"kitchen": {"tastes": [{"person": "kim", "subject": "beets", "strength": "avoid"}, {"person": "Kim Vila", "subject": "figs", "strength": "loves"}]}}`, false)
	if a, err := s.House.Action(t.Context(), did.Action); err != nil || a.Subject != "beets +1" {
		t.Errorf("%+v, %v", a, err)
	}
	if did = importing(t, s, kitchen, false); did.Action != 0 || did.Text() != "Miso: as it was\n" {
		t.Errorf("%+v", did)
	}
}

// A recipe without a number leaves those the others have to them, and
// notes come oldest first.
// Midnight doesn't come halfway: what an import says of today goes by when
// the action began.
func TestImportAtMidnight(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	clock := time.Date(2026, 3, 1, 23, 59, 59, 0, time.UTC)
	s.House.Now = func() time.Time {
		defer func() { clock = clock.Add(time.Second) }()
		return clock
	}
	_, err := s.Import(t.Context(), strings.NewReader(`{"recipes": [{"title": "Stew", "versions": [{"on": "2026-03-02"}]}]}`), false)
	if err == nil || !strings.Contains(err.Error(), "2026-03-02 hasn't come yet") {
		t.Errorf("a version from tomorrow: %v", err)
	}
}

// A day a country left out, to be on the other side of the date line, isn't
// taken for the one before.
func TestImportSkippedDay(t *testing.T) {
	t.Parallel()
	apia, err := time.LoadLocation("Pacific/Apia")
	if err != nil {
		t.Skip(err)
	}
	s := newStore(t)
	s.House.Now = func() time.Time { return time.Date(2026, 3, 1, 12, 0, 0, 0, apia) }
	for with, want := range map[string]string{
		`"versions": [{"on": "2011-12-29"}]`:                                "",
		`"versions": [{"on": "2011-12-30"}]`:                                `recipe 1 (Stew), version 1: there was no 2011-12-30 here`,
		`"versions": [{}], "cooks": [{"on": "2012"}, {"on": "2011-12-30"}]`: `recipe 1 (Stew), cook 2: there was no 2011-12-30 here`,
	} {
		_, err := s.Import(t.Context(), strings.NewReader(`{"recipes": [{"title": "Stew", `+with+`}]}`), true)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v", with, err)
		}
	}
}

func TestImportOrder(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	did := importing(t, s, `{"recipes": [{"title": "Rice", "versions": [{}]}, {"title": "Beans", "number": 1, "versions": [{}],
		"notes": [{"text": "b", "on": "2026-02-01"}, {"text": "a", "on": "2026-01-01"}]}]}`, false)
	if len(did.Recipes) != 2 || did.Recipes[0].Named != (Named{2, "Rice"}) || did.Recipes[1].Named != (Named{1, "Beans"}) {
		t.Errorf("%+v", did.Recipes)
	}
	if n := recipe(t, s, 1, 0).Notes; len(n) != 2 || n[0].Text != "a" || n[1].Text != "b" {
		t.Errorf("notes: %+v", n)
	}
}

// A number that was a recipe's stays its own.
func TestImportNumberTaken(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	file := func(title string) string {
		return `{"recipes": [{"title": "` + title + `", "number": 1000000, "versions": [{}]}]}`
	}
	undo(t, s, importing(t, s, file("Rice"), false).Action)
	if _, err := s.Import(t.Context(), strings.NewReader(file("Beans")), false); err == nil || !strings.Contains(err.Error(), "number 1000000 was Rice") {
		t.Errorf("given to another: %v", err)
	}
	undo(t, s, importing(t, s, file("rice"), false).Action)
	if id := add(t, s, Details{Title: "Beans"}, Content{}); id != 1000001 {
		t.Errorf("the next is R%d", id)
	}
}

// The versions of an import that was undone don't leave their numbers to
// others, or an edit of one of them could save over another.
func TestImportVersionsUndone(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	file := func(versions string) string {
		return `{"recipes": [{"title": "Rice", "number": 5, "versions": [` + versions + `]}]}`
	}
	undo(t, s, importing(t, s, file(`{}, {"tips": "Salt"}, {"tips": "Rinse it"}`), false).Action)
	importing(t, s, file(`{}, {"tips": "Salt"}`), false)
	edit := func(base int, tips string) (Saved, error) {
		return s.Edit(t.Context(), alex, 5, base, "", func(_ *Details, c *Content) { c.Tips = tips })
	}
	if got, err := edit(2, "Toast it"); err != nil || got.Version != 4 {
		t.Errorf("the next version: %+v, %v", got, err)
	}
	if got, err := edit(3, "Soak it"); !errors.Is(err, house.ErrChanged) {
		t.Errorf("from one that was undone: %+v, %v", got, err)
	}
}

// Once the log has forgotten what was deleted, a number that was given may
// have been another recipe's, and only the numbers after it are free.
func TestImportNumberForgotten(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	file := func(recipes string) string { return `{"recipes": [` + recipes + `]}` }
	undo(t, s, importing(t, s, file(`{"title": "Rice", "number": 5, "versions": [{}]}`), false).Action)
	importing(t, s, file(`{"title": "Beans", "number": 3, "versions": [{}]}`), true) // the log says it wasn't
	if _, err := s.House.Forget(t.Context(), s.House.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, number := range []string{"3", "5"} {
		in := file(`{"title": "Beans", "number": ` + number + `, "versions": [{}]}`)
		if _, err := s.Import(t.Context(), strings.NewReader(in), true); err == nil || !strings.Contains(err.Error(), "number "+number+" may have been") {
			t.Errorf("number %s: %v", number, err)
		}
	}
	// What the file itself adds first doesn't count.
	got := importing(t, s, file(`{"title": "Beans", "number": 9, "versions": [{}]}, {"title": "Soup", "number": 6, "versions": [{}]}`), false)
	if len(got.Recipes) != 2 || got.Recipes[0].ID != 9 || got.Recipes[1].ID != 6 {
		t.Errorf("%+v", got.Recipes)
	}
}

func TestImportRefused(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	add(t, s, Details{Title: "Tomato soup"}, Content{})
	recipe := func(rest string) string { return `{"recipes": [{"title": "Rice", "versions": [{}]` + rest + `}]}` }
	for file, want := range map[string]string{
		"{\n\"recipes\": [\n}":      "the file: line 3 isn't JSON",
		"{\n\"recipes\": \"a\nb\"}": "the file: line 2 isn't JSON",
		``:                          "the file: EOF",
		`{}`:                        `the file: it has neither "recipes" nor a "kitchen"`,
		`{"recipes": []} {}`:        "the file: there's something after the end",
		`{"recipe": []}`:            `the file: json: unknown field "recipe"`,
		`{"recipes": [{"a": 1}]}`:   `recipe 1: json: unknown field "a"`,
		`{"recipes": [{}]}`:         `recipe 1: it needs at least one of "versions"`,
		`{"recipes": [{"title": " Rice ", "versions": []}]}`: `recipe 1 (Rice): it needs`,
		`{"recipes": [{"versions": [{}]}]}`:                  `recipe 1: title: cooking.error.title`,

		recipe(`, "number": 1`):                                             `recipe 1 (Rice): there's already R1 Tomato soup`,
		recipe(`, "number": -1`):                                            `recipe 1 (Rice): "number" has to be from 1 to 1000000`,
		recipe(`, "number": 1000001`):                                       `recipe 1 (Rice): "number" has to be from 1 to 1000000`,
		recipe(`, "status": "eaten"`):                                       `recipe 1 (Rice): status: error.choice`,
		recipe(`}, {"title": "rice", "versions": [{}]`):                     `recipe 2 (rice): there's already R2 Rice`,
		recipe(`, "cooks": [{}, {"version": 2}]`):                           `recipe 1 (Rice), cook 2: say in "version" which one they made, from 1 to 1`,
		recipe(`, "cooks": [{"version": -1}]`):                              `cook 1: say in "version"`,
		recipe(`, "cooks": [{"by": ["Kim"]}]`):                              `cook 1: nobody here is called "Kim": there's Alex and Sam`,
		recipe(`, "cooks": [{"on": "May"}]`):                                `cook 1: on: cooking.error.date`,
		recipe(`, "cooks": [{"on": "2027"}]`):                               `cook 1: 2027 hasn't come yet`,
		recipe(`, "cooks": [{"ratings": [{"stars": 6}]}]`):                  `cook 1: rating: cooking.error.rating`,
		recipe(`, "cooks": [{"ratings": [{"person": "Kim", "stars": 5}]}]`): `cook 1: nobody here`,
		recipe(`, "cooks": [{"ratings": [{"stars": 5}, {"stars": 4}]}]`):    `cook 1: rating: cooking.error.rating`,
		recipe(`, "notes": [{"text": "a"}, {"text": " "}]`):                 `recipe 1 (Rice), note 2: text: cooking.error.note`,
		recipe(`, "notes": [{"text": "a", "by": "Kim"}]`):                   `note 1: nobody here`,
		recipe(`, "notes": [{"text": "a", "on": "2026-05"}]`):               `note 1: "2026-05" isn't a day, as 2026-03-09`,
		recipe(`, "notes": [{"text": "a", "on": "2027-05-01"}]`):            `note 1: 2027-05-01 hasn't come yet`,

		`{"recipes": [{"title": "Rice", "versions": [{"makes": "lots"}]}]}`:                     `recipe 1 (Rice), version 1: makes: cooking.error.yield`,
		`{"recipes": [{"title": "Rice", "versions": [{"active_minutes": -1}]}]}`:                `version 1: time: cooking.error.time`,
		`{"recipes": [{"title": "Rice", "versions": [{"by": "Kim"}]}]}`:                         `version 1: nobody here`,
		`{"recipes": [{"title": "Rice", "versions": [{"tips": "a"}, {"reason": "why"}]}]}`:      `version 2: it says the same as the one before`,
		`{"recipes": [{"title": "Rice", "versions": [{}, {"tips": "a", "on": "2026-01-01"}]}]}`: `version 2: it's from before the last one`,
		`{"recipes": [{"title": "Rice", "versions": [{}, {"tips": "a"}], "cooks": [{}]}]}`:      `cook 1: say in "version" which one they made, from 1 to 2`,

		`{"kitchen": {"stoc": []}}`:                 `the kitchen: json: unknown field "stoc"`,
		`{"kitchen": {"stock": [{"name": "Tea"}]}}`: `the kitchen, stock 1 (Tea): "Tea" isn't on the list. To add it, say its tier or strength`,
		`{"kitchen": {"stock": [{"name": "Miso", "tier": "always"}, {"name": "Tea", "tier": "daily"}]}}`:       `the kitchen, stock 2 (Tea): tier: error.choice`,
		`{"kitchen": {"guests": [{"name": "Kim"}, {"name": "alex"}]}}`:                                         `the kitchen, guests 2 (alex): name: cooking.error.lives_here`,
		`{"kitchen": {"tastes": [{"person": "Kim", "subject": "onion"}]}}`:                                     `the kitchen, tastes 1 (onion): nobody here`,
		`{"kitchen": {"equipment": [{"name": " ", "have": true}]}}`:                                            `the kitchen, equipment 1: name: cooking.error.name`,
		`{"kitchen": {"house_notes": [{"topic": "Batches", "text": ""}]}}`:                                     `the kitchen, house_notes 1 (Batches): `,
		`{"recipes": [{"title": "Rice", "versions": [{"on": "0026-01-18"}]}]}`:                                 `version 1: "0026-01-18" isn't a day`,
		recipe(`}], "kitchen": {"stock": [{"name": "Tea"}]}, "recipes": [{"title": "Beans", "versions": [{}]`): `the kitchen, stock 1 (Tea): "Tea"`,
	} {
		did, err := s.Import(t.Context(), strings.NewReader(file), false)
		var in *ImportError
		if !errors.As(err, &in) || !strings.Contains(err.Error(), want) || !reflect.DeepEqual(did, Imported{}) {
			t.Errorf("%s: %+v, %v; want %s", file, did, err, want)
		}
	}
	empty := &Store{House: &house.House{DB: dbtest.Migrated(t)}}
	if _, err := empty.Import(t.Context(), strings.NewReader(recipe(`, "cooks": [{"by": ["Alex"]}]`)), false); err == nil || !strings.HasSuffix(err.Error(), "Alex has to open the app once first: nobody has yet") {
		t.Errorf("into an empty house: %v", err)
	}
	if found, err := s.Find(t.Context(), Query{}); err != nil || len(found) != 1 {
		t.Errorf("something was saved: %+v, %v", found, err)
	}
}
