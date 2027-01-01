package main

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ncruces/go-sqlite3"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/demo"
	"github.com/mechie/niuet/internal/export"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/sections"
	"github.com/mechie/niuet/internal/web"
)

// A rig is the whole app on the demo house. What an input does to it goes
// back before the next, so a failing input fails again on its own.
type rig struct {
	seed   []byte // the database
	photos string // the folder of its photos, and one shared to the app
	// actions is how many there are: the last one's number.
	actions int
	n       int
	dir     string
	log     bytes.Buffer // errors only
	d       *sql.DB
	app     *web.App
}

const alexLogin = "alex@example.com"

var rigTime = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func newRig(f *testing.F) *rig {
	f.Helper()
	r := &rig{dir: f.TempDir()}
	r.photos = filepath.Join(r.dir, "photos")
	d := dbtest.Migrated(f)
	if err := demo.Seed(f.Context(), &house.House{DB: d}, &photos.Files{Dir: r.photos}, alexLogin, rigTime); err != nil {
		f.Fatal(err)
	}
	if err := d.QueryRow(`SELECT max(id) FROM actions`).Scan(&r.actions); err != nil {
		f.Fatal(err)
	}
	out := filepath.Join(r.dir, "seed.db")
	if _, err := d.Exec(`VACUUM INTO ?`, out); err != nil {
		f.Fatal(err)
	}
	var err error
	if r.seed, err = os.ReadFile(out); err != nil {
		f.Fatal(err)
	}
	photo, err := r.photo()
	if err != nil {
		f.Fatal(err)
	}
	for _, name := range (photos.File{Name: shared}).Files() {
		if err := os.WriteFile(filepath.Join(r.photos, name), photo, 0o600); err != nil {
			f.Fatal(err)
		}
	}
	f.Cleanup(r.discard)
	return r
}

// use returns the app, on a new copy of the house unless the last input
// left it as it was.
func (r *rig) use(t *testing.T) *web.App {
	t.Helper()
	r.log.Reset()
	if r.app != nil {
		return r.app
	}
	r.n++
	dir := filepath.Join(r.dir, fmt.Sprint(r.n))
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "niuet.db")
	if err := os.WriteFile(path, r.seed, 0o600); err != nil {
		t.Fatal(err)
	}
	files := filepath.Join(dir, "photos")
	if err := os.CopyFS(files, os.DirFS(r.photos)); err != nil {
		t.Fatal(err)
	}
	var err error
	if r.d, err = db.Open(context.Background(), path); err != nil { // it outlives t
		t.Fatal(err)
	}
	now := func() time.Time { return rigTime }
	h := &house.House{DB: r.d, Now: now}
	auth, err := signIn(config{
		MCPAddr: "unix:/x", MCPURL: "https://niuet-mcp.example.ts.net", AppURL: "https://niuet.example.ts.net",
		MCPRedirectURIs: []string{"https://claude.ai/api/mcp/auth_callback"}, AllowedLogins: []string{alexLogin},
	}, h, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	r.app, err = web.New(web.Config{
		House: h, OAuth: auth, Photos: &photos.Files{Dir: files}, Sections: sections.All(), AllowedLogins: []string{alexLogin},
		Log: slog.New(slog.NewTextHandler(&r.log, &slog.HandlerOptions{Level: slog.LevelError})), Now: now, Version: "v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	return r.app
}

func (r *rig) discard() {
	if r.d != nil {
		r.d.Close()
		os.RemoveAll(filepath.Join(r.dir, fmt.Sprint(r.n)))
	}
	r.d, r.app = nil, nil
}

// state says how much has been done to the house, ever.
func (r *rig) state(t *testing.T) string {
	t.Helper()
	var rows, actions int
	if err := r.d.QueryRow(`SELECT (SELECT count(*) FROM change_log), (SELECT count(*) FROM actions)`).Scan(&rows, &actions); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(r.app.Photos.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%d changes, %d actions, %d photos", rows, actions, len(files))
}

// opens reads a page, which may answer with less than limit.
func (r *rig) opens(t *testing.T, path string, limit int) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "https://niuet.example.ts.net"+path, nil)
	if err != nil {
		t.Fatalf("sent to %q: %v", path, err)
	}
	if code := r.serve(req).Code; code >= limit {
		t.Fatalf("afterwards %s answers %d\n%s", path, code, &r.log)
	}
}

// works checks that the house can still be read, whatever was put in it.
func (r *rig) works(t *testing.T) {
	t.Helper()
	for _, path := range []string{"/history", "/cooking", "/cooking/kitchen", "/lists", "/notes"} {
		r.opens(t, path, http.StatusBadRequest)
	}
	var b bytes.Buffer
	if err := export.Write(t.Context(), &b, r.app.House, r.app.Photos, web.Exports(sections.All()), "v1"); err != nil {
		t.Fatalf("the export: %v", err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		if !filepath.IsLocal(f.Name) || strings.ContainsAny(f.Name, `\:`) || len(filepath.Base(f.Name)) > 255 {
			t.Fatalf("the export has a file called %q", f.Name)
		}
	}
}

func (r *rig) serve(req *http.Request) *httptest.ResponseRecorder {
	req.Header.Set("Tailscale-User-Login", alexLogin)
	w := httptest.NewRecorder()
	r.app.ServeHTTP(w, req)
	return w
}

// shared is a photo shared to the app that waits for someone to say what
// it's of.
const shared = "aaaaaaaaaaaaaaaaaaaaaaaaaa.jpg"

// forms are where a form is sent, on the demo house, and one it takes; but
// for allowing a connection, which only a page the app itself showed can
// do, undoing what has changed since, and photos, which have seeds of
// their own.
var forms = [][2]string{
	{"/settings", "theme=dark&locale=ca"},
	{"/settings/connections/1/disconnect", ""},
	{"/history/1/undo", ""},
	{"/oauth/authorize", "response_type=code&client_id=demo-claude&redirect_uri=https%3A%2F%2Fclaude.ai%2Fapi%2Fmcp%2Fauth_callback&code_challenge=" + strings.Repeat("x", 43) + "&code_challenge_method=S256&state=y&decision=allow&access=write"},
	{"/cooking/new", "title=Lentil+stew&makes=4-6+bowls&active=10&total=60&ingredients=300+g+lentils%2C+rinsed+(optional)%0ASauce%3A%0A1%C2%BD+cups+water&steps=Boil.%0A%0ARest+10+min.&tips=Good&source=https%3A%2F%2Fexample.com&tags=Dinner%2C+quick&status=queued"},
	{"/cooking/r/2/edit", "base=2&title=Chili&makes=6&active=20&total=55&ingredients=2+onions&steps=Fry+at+350F&tags=Tex-Mex&status=keeper&reason=Too+mild"},
	{"/cooking/r/2/restore", "version=1"},
	{"/cooking/r/2/dish", "vessel=tray&food=bake&colour=brown&topping=cheese&topping=herbs"},
	{"/cooking/r/2/status", "status=archived"},
	{"/cooking/r/3/delete", ""},
	{"/cooking/r/2/notes", "text=Good+cold"},
	{"/cooking/notes/1", "text=Good+hot&remove=1"},
	{"/cooking/r/2/cook", "on=2026-02-27&by=1&by=2&rating=9&notes=Good.&changes=Less+salt&version=1"},
	{"/cooking/cooks/1", "was=%7B%7D&on=2025-06&by=2&notes=Dense.&rating=8"},
	{"/cooking/cooks/1/delete", ""},
	{"/cooking/r/2/photos", ""},
	{"/cooking/photos/1", "caption=Out+of+the+oven&cover=yes"},
	{"/cooking/shared", ""},
	{"/cooking/shared/keep", "to=recipe:2&photo=" + shared},
	{"/cooking/kitchen/stock", "was=Eggs&name=Eggs&tier=usually&category=Fridge&note=six&out=yes"},
	{"/cooking/kitchen/tastes", "name=Lime&strength=loves&who=2&note=always"},
	{"/cooking/kitchen/tastes", "name=Nuts&strength=never&who=g:&guest=Kim"},
	{"/cooking/kitchen/guests", "name=Kim"},
	{"/cooking/r/1/contains", "version=1&shown=milk&icon=milk&icon=1"},
	{"/cooking/icons", "icon=milk&icon=egg"},
	{"/cooking/icons/own", "name=Cinnamon&drawing=spice&words=canyella, garam masala"},
	{"/cooking/icons/own/remove", "icon=1"},
	{"/cooking/kitchen/equipment", "name=Wok&have=yes"},
	{"/cooking/kitchen/notes", "was=Batches&name=Batch+size&text=Six."},
	{"/cooking/kitchen/stock/remove", "was=Eggs"},
	{"/lists/new", "name=Camping"},
	{"/lists/1/name", "name=Shop"},
	{"/lists/1/archive", ""},
	{"/lists/4/unarchive", ""},
	{"/lists/1/delete", ""},
	{"/lists/1/clear", ""},
	{"/lists/1/items", "text=Oat+milk"},
	{"/lists/1/put", "text=Berries&back=/cooking/kitchen/stock"},
	{"/lists/1/order", "by=shop"},
	{"/lists/1/items/1", "text=Tomatoes&list=2"},
	{"/lists/1/items/1/tick", "on=yes"},
	{"/lists/1/items/1/remove", ""},
	{"/lists/1/items/1/unremind", ""},
	{"/lists/1/items/1", "text=Tomatoes&day=2027-02-28&time=18%3A00&repeat=fixed&every=2&unit=month&who=1&was="},
	{"/settings/devices", "endpoint=https%3A%2F%2Fweb.push.apple.com%2Fa&p256dh=BCVx&auth=BTBZMqHH6r4Tts7J_aSIgg&origin=https%3A%2F%2Fexample.com&was="},
	{"/settings/devices/1/off", ""},
	{"/notifications/timer-1", "endpoint=https%3A%2F%2Fweb.push.apple.com%2Fa&title=Simmer&path=%2Fcooking&in=300"},
	{"/notifications/timer-1", "off=yes"},
	{"/notes/new", "title=Fern&text=**Water**+it&colour=teal"},
	{"/notes/1", "pinned=yes&archived=no"},
	{"/notes/1/edit", "base=1&title=Paint&text=Blue&colour=straw"},
	{"/notes/1/restore", "version=1"},
	{"/notes/1/delete", ""},
	{"/notes/1/photos", ""},
	{"/notes/1/photos/1", "caption=The+tin"},
}

type patterns struct {
	*http.ServeMux
	all []string
}

func (p *patterns) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	p.all = append(p.all, pattern)
	p.ServeMux.HandleFunc(pattern, h)
}

// FuzzForms sends anything, as a form or with a file, to any address. The
// app never breaks: one it refuses changes nothing, and after one it takes
// every page and the export still work.
func FuzzForms(f *testing.F) {
	r := newRig(f)
	mux, seeded := &patterns{ServeMux: http.NewServeMux()}, map[string]bool{}
	(&web.App{}).Routes(mux)
	for _, s := range sections.All() {
		s.Routes(&web.App{}, mux)
	}
	for _, form := range forms {
		f.Add(form[0], form[1], []byte(nil))
		_, pattern := mux.Handler(httptest.NewRequest(http.MethodPost, form[0], nil))
		if pattern == "" {
			f.Errorf("nothing answers %s", form[0])
		}
		seeded[pattern] = true
	}
	for _, p := range mux.all {
		if strings.HasPrefix(p, "POST ") && !seeded[p] {
			f.Errorf("%s has no form in forms", p)
		}
	}
	photo, err := r.photo()
	if err != nil {
		f.Fatal(err)
	}
	f.Add(fmt.Sprintf("/history/%d/undo", r.actions), "", []byte(nil))
	f.Add("/cooking/r/2/photos", "", photo)
	f.Add("/cooking/r/2/cook", "on=2026&rating=3", photo)
	f.Add("/cooking/shared", "", photo)
	f.Add("/cooking/r/2/photos", "", []byte("not a photo"))
	f.Add("/lists/1/put", "text=Berries&back=/nowhere", []byte(nil))

	f.Fuzz(func(t *testing.T, path, form string, file []byte) {
		req, err := request(path, form, file)
		if err != nil {
			t.Skip()
		}
		r.use(t)
		before := r.state(t)
		w := r.serve(req)
		if w.Code >= 500 || r.log.Len() > 0 {
			r.discard()
			t.Fatalf("%s %q: %d\n%s", path, form, w.Code, &r.log)
		}
		if w.Code >= 400 || w.Code == http.StatusTemporaryRedirect || w.Code == http.StatusMovedPermanently { // refused, or "/a//b" sent to "/a/b"
			if after := r.state(t); after != before {
				r.discard()
				t.Fatalf("%s %q: %d, but %s are now %s", path, form, w.Code, before, after)
			}
			return
		}
		defer r.discard()
		if to := w.Header().Get("Location"); to != "" {
			limit := http.StatusBadRequest
			if to == backTo(form) { // whoever sends the form says where to
				limit = http.StatusInternalServerError
			}
			r.opens(t, to, limit)
		}
		r.works(t)
	})
}

// backTo is where the app goes after a form that says where to, as its
// redirect writes it; "": the form doesn't say. It's read from what was
// sent, since the app reads a request's form into a copy of the request.
func backTo(form string) string {
	sent, _ := url.ParseQuery(form)
	if !sent.Has("back") {
		return ""
	}
	w := httptest.NewRecorder()
	web.SeeOther(w, httptest.NewRequest(http.MethodGet, "/", nil), sent.Get("back"))
	return w.Header().Get("Location")
}

// photo is one of the demo house's.
func (r *rig) photo() ([]byte, error) {
	all, err := os.ReadDir(r.photos)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(r.photos, all[0].Name()))
}

// request is a form as a browser on the site sends it, with file in the
// field for photos if there is one.
func request(path, form string, file []byte) (*http.Request, error) {
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("%q is no path", path)
	}
	body, ctype := bytes.NewBufferString(form), "application/x-www-form-urlencoded"
	if len(file) > 0 { // the fuzzer makes nil into no bytes
		fields, err := url.ParseQuery(form)
		if err != nil {
			return nil, err
		}
		body = &bytes.Buffer{}
		m := multipart.NewWriter(body)
		for name, values := range fields {
			for _, v := range values {
				m.WriteField(name, v)
			}
		}
		w, err := m.CreateFormFile("photos", "photo.jpg")
		if err != nil {
			return nil, err
		}
		w.Write(file)
		m.Close()
		ctype = m.FormDataContentType()
	}
	req, err := http.NewRequest(http.MethodPost, "https://niuet.example.ts.net"+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", ctype)
	return req, nil
}

// calls are a call an assistant makes of each tool, on the demo house.
var calls = [][2]string{
	{"kitchen_context", `{}`},
	{"search_recipes", `{"text": "chili", "with": ["beans"], "without": ["egg"], "tags": ["Dinner"], "min_stars": 2.5, "status": ["to_retry"], "not_cooked_since": "2026"}`},
	{"get_recipe", `{"recipe": 2, "version": 1}`},
	{"add_recipe", `{"title": "Lentil stew", "source": "https://example.com/stew", "makes": "4-6 servings", "active_minutes": 20, "total_minutes": 75, "ingredients": [{"name": "lentils", "amount": "300 g"}, {"group": "Sauce", "name": "water", "amount": "1½ cups", "fixed_because": "the pot needs it", "note": "hot", "optional": true}], "steps": ["Fry.", "Rest 10 min."], "tips": "Good."}`},
	{"edit_recipe", `{"recipe": 2, "version": 2, "reason": "Too thin", "title": "Thick chili", "makes": "5", "total_minutes": 80, "tips": ""}`},
	{"log_cook", `{"recipe": 2, "date": "2026-02-10", "stars": 4.5, "others": [{"person": "sam", "stars": 3.5}], "by": ["Sam", "me"], "changes": "Less salt", "notes": "Lovely"}`},
	{"add_note", `{"recipe": 2, "text": "Try it with rice"}`},
	{"update_kitchen", `{"stock": [{"name": "Eggs", "tier": "usually", "out": true}]}`},
	{"get_lists", `{}`},
	{"update_lists", `{"create": ["Camping"]}`},
	{"search_notes", `{"text": "paint"}`},
	{"save_note", `{"title": "Fern", "text": "Water it"}`},
	{"undo_action", `{"action": 1}`},
}

// broken reports whether an error comes from the database or the code,
// rather than from a check of what was asked. It goes by the kind of error:
// what one says may repeat what was asked.
func broken(err error) bool {
	var inDB *sqlite3.Error
	var code sqlite3.ErrorCode
	var extended sqlite3.ExtendedErrorCode
	var inGo runtime.Error
	if errors.As(err, &inDB) || errors.As(err, &code) || errors.As(err, &extended) || errors.As(err, &inGo) {
		return true
	}
	for _, e := range []error{sql.ErrNoRows, sql.ErrTxDone, sql.ErrConnDone, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, e) {
			return true
		}
	}
	return strings.HasPrefix(err.Error(), "sql: Scan error on column index") // has no kind of its own
}

func TestBroken(t *testing.T) {
	d := dbtest.Migrated(t)
	_, constraint := d.ExecContext(t.Context(), `INSERT INTO users (id, id) VALUES (1)`)
	var n int
	scan := d.QueryRowContext(t.Context(), `SELECT 'x'`).Scan(&n)
	none := d.QueryRowContext(t.Context(), `SELECT 1 WHERE 0`).Scan(&n)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	for _, err := range []error{constraint, scan, none, gone.Err()} {
		if err == nil || !broken(err) || !broken(fmt.Errorf("saving: %w", err)) && err != scan {
			t.Errorf("%v isn't taken for broken", err)
		}
	}
	if err := fmt.Errorf("nobody here is %q", "\runtime sql"); broken(err) {
		t.Errorf("%v is taken for broken", err)
	}
}

// FuzzTools calls an assistant's tools with anything. A call that's
// refused changes nothing and is told why, and after one that isn't every
// page and the export still work.
func FuzzTools(f *testing.F) {
	r := newRig(f)
	seeded := map[string]bool{}
	for _, c := range calls {
		f.Add(c[0], c[1])
		seeded[c[0]] = true
	}
	f.Add("log_cook", `{"recipe": 2, "by": ["\u000duntime"]}`)
	caller := web.Caller{By: house.By{User: 1, Grant: 1}, Name: "Alex", URL: "https://niuet.example.ts.net"}
	app, err := web.New(web.Config{House: &house.House{}, Photos: &photos.Files{}, Sections: sections.All(), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		f.Fatal(err)
	}
	for _, tool := range app.Assistant(caller, true).Tools {
		if !seeded[tool.Name] {
			f.Errorf("%s has no call in calls", tool.Name)
		}
	}
	f.Fuzz(func(t *testing.T, name, args string) {
		for _, tool := range r.use(t).Assistant(caller, true).Tools {
			if tool.Name != name {
				continue
			}
			before := r.state(t)
			_, err := tool.Call(t.Context(), json.RawMessage(args))
			after := r.state(t)
			if err == nil {
				defer r.discard()
				r.works(t)
				return
			}
			if after != before {
				r.discard()
				t.Fatalf("%s %s: %v, but %s are now %s", name, args, err, before, after)
			}
			if broken(err) {
				t.Fatalf("%s %s: %v", name, args, err)
			}
			return
		}
	})
}

// rows are what the household has: every row of every table that undo
// puts back.
func (r *rig) rows(t *testing.T) string {
	t.Helper()
	var out strings.Builder
	for _, table := range db.Audited() {
		cols, err := db.Columns(t.Context(), r.d, table)
		if err != nil {
			t.Fatal(err)
		}
		all, err := db.Collect(t.Context(), r.d, func(rows *sql.Rows, s *string) error { return rows.Scan(s) },
			`SELECT `+db.RowJSON("t", cols)+` FROM `+db.QuoteIdent(table)+` t ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "%s:\n%s\n", table, strings.Join(all, "\n"))
	}
	return out.String()
}

// undo takes back every action after the one numbered last, the latest
// first.
func (r *rig) undo(t *testing.T, last int64) {
	t.Helper()
	ids, err := db.Collect(t.Context(), r.d, func(rows *sql.Rows, id *int64) error { return rows.Scan(id) },
		`SELECT id FROM actions WHERE id > ? ORDER BY id DESC`, last)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if _, err := r.app.House.Undo(t.Context(), house.By{User: 1}, id); err != nil {
			t.Fatalf("undoing %d, after %d: %v", id, last, err)
		}
	}
}

// FuzzUndo sends a series of forms. Undone one after the other, the last
// first, they leave everything as it was, and undoing that brings
// everything back.
func FuzzUndo(f *testing.F) {
	r := newRig(f)
	all := make([]byte, len(forms))
	for i := range forms {
		all[i] = byte(i)
	}
	f.Add(all[:len(all)/2])
	f.Add(all[len(all)/2:])
	f.Fuzz(func(t *testing.T, series []byte) {
		if len(series) > 2*len(forms) {
			t.Skip()
		}
		r.use(t)
		defer r.discard()
		last := func() (id int64) {
			t.Helper()
			if err := r.d.QueryRow(`SELECT max(id) FROM actions`).Scan(&id); err != nil {
				t.Fatal(err)
			}
			return id
		}
		before, start := r.rows(t), last()
		for _, n := range series {
			form := forms[int(n)%len(forms)]
			req, err := request(form[0], form[1], nil)
			if err != nil {
				t.Fatal(err)
			}
			if w := r.serve(req); w.Code >= 500 {
				t.Fatalf("%s: %d\n%s", form[0], w.Code, &r.log)
			}
		}
		after, done := r.rows(t), last()
		r.undo(t, start)
		if got := r.rows(t); got != before {
			t.Fatalf("undone, it was\n%s\nand is\n%s", before, got)
		}
		r.undo(t, done)
		if got := r.rows(t); got != after {
			t.Fatalf("redone, it was\n%s\nand is\n%s", after, got)
		}
	})
}
