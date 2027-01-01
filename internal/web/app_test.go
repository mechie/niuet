package web_test

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/i18n/i18ntest"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/web/webtest"
)

// shelves is a section with a table of its own, for the shell to hold.
func shelves() web.Section {
	return web.Section{
		Name: "store",
		Templates: fstest.MapFS{
			"shelves.html": {Data: []byte(`{{define "content"}}{{range .Data}}{{template "shelf" .}}{{end}}` +
				`<form method="post">{{.Form.Get "name"}}|{{.Field}}</form>{{end}}`)},
			"_shared.html": {Data: []byte(`{{define "shelf"}}<b>{{shout .}}</b>{{end}}`)},
		},
		Pages: map[string]reflect.Type{"shelves": reflect.TypeFor[[]string]()},
		Messages: i18n.Catalog{
			"en": {"store.title": "Shelves", "act.shelf.add": "Added %s", "store.taken": "%s is taken"},
			"ca": {"store.title": "Prestatges", "act.shelf.add": "%s afegit", "store.taken": "%s ja hi és"},
		},
		Tabs:  []web.Tab{{Path: "/shelves", Label: "store.title", Icon: "history"}},
		Kinds: []string{"shelf.add"},
		Funcs: func(*i18n.Printer) template.FuncMap { return template.FuncMap{"shout": strings.ToUpper} },
		Routes: func(a *web.App, mux web.Router) {
			page := func(r *http.Request) *web.Page {
				var names []string
				rows, _ := a.House.DB.Query(`SELECT name FROM shelves ORDER BY id`)
				for rows.Next() {
					var n string
					rows.Scan(&n)
					names = append(names, n)
				}
				if err := rows.Err(); err != nil {
					panic(err)
				}
				return &web.Page{Title: a.Printer(r).T("store.title"), Tab: "/shelves", Data: names}
			}
			mux.HandleFunc("GET /shelves", func(w http.ResponseWriter, r *http.Request) {
				a.Render(w, r, http.StatusOK, "store/shelves", page(r))
			})
			mux.HandleFunc("POST /shelves", func(w http.ResponseWriter, r *http.Request) {
				name := r.PostForm.Get("name")
				if name == "Taken" {
					a.FormError(w, r, &house.ValidationError{Field: "name", Msg: "store.taken", Args: []any{name}}, "store/shelves", page(r))
					return
				}
				id, err := a.House.Do(r.Context(), a.By(r), "shelf.add", name, func(act *house.Act) error {
					if name == "" {
						return nil
					}
					_, err := act.Exec(`INSERT INTO shelves (name) VALUES (?)`, name)
					return err
				})
				if err != nil {
					a.Fail(w, r, err)
					return
				}
				a.Toast(w, id, "shelf.add", name)
				web.Redirect(w, r, "/shelves")
			})
			mux.HandleFunc("GET /shelves/{id}/jars", func(w http.ResponseWriter, r *http.Request) {
				var there bool
				if err := a.House.DB.QueryRow(`SELECT EXISTS (SELECT 1 FROM shelves WHERE id = ?)`, r.PathValue("id")).Scan(&there); err != nil || !there {
					a.NotFound(w, r)
					return
				}
				w.WriteHeader(http.StatusOK)
			})
			mux.HandleFunc("GET /fail/{how}", func(w http.ResponseWriter, r *http.Request) {
				a.Fail(w, r, map[string]error{
					"gone": house.ErrNotFound, "changed": house.ErrChanged, "undone": house.ErrUndone, "forgotten": house.ErrForgotten, "broken": errors.New("secret cause"),
					"refused": &house.ValidationError{Msg: "store.taken", Args: []any{"Oils"}},
				}[r.PathValue("how")])
			})
			mux.HandleFunc("GET /wrong", func(w http.ResponseWriter, r *http.Request) {
				a.Render(w, r, http.StatusOK, "store/shelves", &web.Page{Data: 3})
			})
		},
	}
}

func newShelves(t *testing.T) *webtest.Client {
	t.Helper()
	c := webtest.New(t, shelves())
	if _, err := c.House.DB.Exec(`CREATE TABLE shelves (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL) STRICT`); err != nil {
		t.Fatal(err)
	}
	tx, err := c.House.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Audit(t.Context(), tx, "shelves"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMessages(t *testing.T) {
	t.Parallel()
	i18ntest.Check(t, web.Messages)
}

func TestIdentity(t *testing.T) {
	t.Parallel()
	c := webtest.NewWith(t, func(c *web.Config) { c.AllowedLogins = []string{webtest.Alex, " Sam@github "} })
	for login, want := range map[string]int{
		webtest.Alex: 200, "ALEX@example.com": 200, "sam@github": 200, "": 403, "  ": 403, "eve@example.com": 403, "alex@example.org": 403,
	} {
		c.Login = login
		for _, path := range []string{"/", "/static/app.css", "/sw.js", "/nowhere"} {
			got := c.Get(path).Code
			if want == 200 && path == "/nowhere" {
				got -= 204
			}
			if got != want {
				t.Errorf("%q asking for %s: %d, want %d", login, path, got, want)
			}
		}
	}
	c = webtest.NewWith(t, func(c *web.Config) { c.AllowedLogins = nil })
	c.Get("/").OK(403)
}

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	for path, login := range map[string]string{"/": webtest.Alex, "/healthz": "", "/settings": "eve@example.com", "/static/app.js": webtest.Alex} {
		c.Login = login
		h := c.Get(path).Header()
		csp := h.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "frame-ancestors 'none'", "require-trusted-types-for 'script'", "trusted-types niuet"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: no %q in %q", path, want, csp)
			}
		}
		if strings.Contains(csp, "unsafe") {
			t.Errorf("%s: %q", path, csp)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "same-origin" || h.Get("Cross-Origin-Resource-Policy") != "same-origin" {
			t.Errorf("%s: %v", path, h)
		}
	}
}

func TestCrossOriginProtection(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	for site, want := range map[string]int{"cross-site": 403, "same-site": 403, "same-origin": 303, "none": 303, "": 303} {
		c.Headers["Sec-Fetch-Site"] = site
		if got := c.Post("/settings", url.Values{"theme": {"dark"}}).Code; got != want {
			t.Errorf("%q: %d, want %d", site, got, want)
		}
	}
}

func TestHealthz(t *testing.T) {
	t.Parallel()
	var failing []string
	c := webtest.NewWith(t, func(c *web.Config) { c.Health = func(context.Context) []string { return failing } })
	c.Login = ""
	c.Get("/healthz").OK(200).Has("ok")
	failing = []string{"disk", "backups"}
	c.Get("/healthz").OK(503).Has("unhealthy: disk, backups")
	failing = nil
	c.House.DB.Close()
	c.Get("/healthz").OK(503).Has("unhealthy: database")
}

func TestLogs(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	c := webtest.NewWith(t, func(c *web.Config) {
		c.Log = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo}))
	})
	c.Headers["Cookie"] = "private=1"
	c.Get("/settings?q=private").OK(200)
	c.Get("/healthz").OK(200)
	if got := logs.String(); !strings.Contains(got, `"path":"/settings","status":200`) || !strings.Contains(got, `"login":"alex@example.com"`) ||
		strings.Contains(got, "private") || strings.Contains(got, "healthz") {
		t.Errorf("logged %s", got)
	}
	logs.Reset()
	c.Login = "eve@example.com"
	c.Get("/").OK(403)
	if got := logs.String(); !strings.Contains(got, `"login":"eve@example.com"`) || !strings.Contains(got, "NIUET_ALLOWED_LOGINS") {
		t.Errorf("refused, logged %s", got)
	}
}

func TestEmptyApp(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	c.Get("/").OK(200).Has("Nothing here yet", `href="/settings"`).Lacks(`<nav class="tabs"`)
	c.Get("/settings").OK(200).Has(`<a class="back" href="/">`)
	c.Get("/nowhere").OK(404).Has("There&#39;s nothing here", "/static/art/not-found.svg")
}

func TestSettings(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	c.Get("/settings").OK(200).Has(`<html lang="en" data-tz="UTC">`, `name="theme" value="" checked`, `name="locale" value="" checked`, "1.2.3")
	c.Post("/settings", url.Values{"theme": {"dark"}, "locale": {"ca"}}).To("/settings")
	c.Get("/settings").OK(200).Has(`<html lang="ca" data-theme="dark"`, `value="dark" checked`, `value="ca" checked`, "Configuració", `content="#33302c">`)
	// Only what the form has is saved, and each person has their own.
	c.Post("/settings", url.Values{"theme": {"light"}}).To("/settings")
	c.Get("/settings").Has(`<html lang="ca" data-theme="light"`, `content="#f6f1e9">`)
	c.As(webtest.Sam).Get("/settings").Has(`<html lang="en" data-tz`)
	c.Post("/settings", url.Values{"locale": {""}}).To("/settings")
	c.Get("/settings").Has(`<html lang="en" data-theme="light"`)

	c.Post("/settings", url.Values{"theme": {"pink"}, "locale": {"ca"}}).OK(422).Has("Pick one of the options.")
	c.Post("/settings", url.Values{"theme": {"dark"}, "locale": {"xx"}}).OK(422).Has("Pick one of the options.")
	c.Get("/settings").Has(`<html lang="en" data-theme="light"`)
}

func TestLanguage(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	c.Headers["Accept-Language"] = "ca-ES,ca;q=0.9,en;q=0.8"
	c.Get("/").Has(`lang="ca"`, "Encara no hi ha res")
	c.Post("/settings", url.Values{"locale": {"en"}}).To("/settings")
	c.Get("/").Has(`lang="en"`)
}

func TestTimeZone(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	for cookie, want := range map[string]string{
		"": "UTC", "Pacific%2FAuckland": "Pacific/Auckland", "Nowhere%2FElse": "UTC", "..%2F..%2Fetc%2Fpasswd": "UTC", "%zz": "UTC",
		strings.Repeat("a", 65): "UTC",
	} {
		c.Cookies["tz"] = cookie
		c.Get("/").Has(`data-tz="` + want + `"`)
	}
}

// The app opens where it was left, as the browser says.
func TestReopen(t *testing.T) {
	t.Parallel()
	c := newShelves(t)
	c.Get("/shelves").OK(200).Has(` data-at="/shelves">`)
	c.Get("/settings").OK(200).Lacks("data-at")
	c.Get("/nowhere").OK(404).Lacks("data-at")
	for _, tc := range []struct{ at, tab, to string }{
		{"%2Fshelves%3Fq%3Da%2520b", "", "/shelves?q=a%20b"},
		{"/history", "/shelves", "/history"},
		{"", "/shelves", "/shelves"},
		{"", "/history", "/shelves"}, // not a tab
		{"//evil.example", "", "/shelves"},
		{"%2F", "", "/shelves"},
		{"%zz", "", "/shelves"},
	} {
		c.Cookies["at"], c.Cookies["tab"] = tc.at, tc.tab
		c.Get("/").To(tc.to)
	}
	// A page that's gone is tried once.
	c.Cookies["at"] = "/nowhere"
	c.Get("/").To("/nowhere")
	if v, ok := c.Cookies["at"]; ok {
		t.Errorf("still at %q", v)
	}
	// Which it says, for the page to know if there's no signal to try it.
	c.Cookies["at"] = "%2Fshelves%3Fq%3Da%2520b+c"
	c.Get("/")
	if v := c.Cookies["going"]; v != "%2Fshelves%3Fq%3Da%2520b%20c" {
		t.Errorf("going to %q", v)
	}
	c.Get("/").To("/shelves")
}

func TestSection(t *testing.T) {
	t.Parallel()
	c := newShelves(t)
	c.Get("/").To("/shelves")
	c.Get("/shelves").OK(200).Has(`<a href="/shelves" aria-current="page">`, "<title>Shelves · Niuet</title>", "<h1>Shelves</h1>").Lacks(`data-hook="toast"`)
	c.Get("/settings").Has(`<a class="back" href="/shelves">`, `<a href="/shelves">`)

	c.Post("/shelves", url.Values{"name": {"Oils & <teas>"}}).To("/shelves")
	page := c.Get("/shelves").Has("OILS &amp; &lt;TEAS&gt;", `<span>Added Oils &amp; &lt;teas&gt;</span>`, `action="/history/1/undo"`)
	if page.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("a page may be kept: %v", page.Header())
	}
	c.Get("/shelves").Lacks(`data-hook="toast"`)

	c.Post("/history/1/undo", url.Values{"back": {"/shelves"}}).To("/shelves")
	c.Get("/shelves").Has("Undone: Added Oils").Lacks("<b>")
	c.Post("/history/2/undo", nil).To("/history")
	c.Get("/history").Has("Brought back: Added Oils", `<li class="undone">`, "Today", "12:00", "alex · ")
	c.Get("/shelves").Has("<b>")

	// Nothing changed: nothing to say.
	c.Post("/shelves", url.Values{"name": {""}}).To("/shelves")
	c.Get("/shelves").Lacks(`data-hook="toast"`)
	// Refused: the form comes back as it was sent.
	c.Post("/shelves", url.Values{"name": {"Taken"}}).OK(422).Has(`role="alert">Taken is taken<`, "Taken|name")
	// app.js sends forms itself and is told where to go.
	c.Headers["Niuet-Go"] = "1"
	if r := c.Post("/shelves", url.Values{"name": {"Tins"}, "back": {"/history"}}).OK(204); r.Header().Get("Niuet-Go") != "/history" {
		t.Errorf("sent to %v", r.Header())
	}
}

// An undo sends no one off the site.
func TestUndoBackStaysOnSite(t *testing.T) {
	t.Parallel()
	c := newShelves(t)
	c.Post("/shelves", url.Values{"name": {"Tins"}}).To("/shelves")
	c.Post("/history/1/undo", url.Values{"back": {"//evil.example"}}).To("/history")
}

func TestToastOnlyOnPages(t *testing.T) {
	t.Parallel()
	c := newShelves(t)
	c.Post("/shelves", url.Values{"name": {strings.Repeat("é", 300)}}).To("/shelves")
	for _, mode := range []string{"cors", "same-origin"} {
		c.Headers["Sec-Fetch-Mode"] = mode
		c.Get("/shelves").Lacks(`data-hook="toast"`)
	}
	kept := c.Cookies["toast"]
	c.Headers["Niuet-Toast"] = "1" // app.js asks for it
	c.Get("/shelves").Has(`data-hook="toast"`)
	delete(c.Headers, "Niuet-Toast")
	c.Cookies["toast"] = kept
	c.Headers["Sec-Fetch-Mode"] = "navigate"
	c.Get("/shelves").Has("Added " + strings.Repeat("é", 199) + "…</span>")
	for _, bad := range []string{"!", "YT14", "YT0xJms9bm9wZQ", "YT0lenomaz1zaGVsZi5hZGQ"} { // not base64; a=x; a=1&k=nope; a=%zz&k=shelf.add
		c.Cookies["toast"] = bad
		c.Get("/shelves").OK(200).Lacks(`data-hook="toast"`)
	}
}

func TestFail(t *testing.T) {
	t.Parallel()
	c := newShelves(t)
	c.Get("/fail/gone").OK(404).Has("There&#39;s nothing here")
	c.Get("/fail/changed").OK(409).Has("Something has changed since", `href="/"`)
	c.Get("/fail/forgotten").OK(409).Has("That was too long ago to undo.")
	c.Get("/fail/undone").OK(409).Has(`<h1 class="lead">That was already undone.</h1>`)
	c.Get("/fail/refused").OK(422).Has("Oils is taken")
	c.Get("/fail/broken").OK(500).Has("Something broke", `href="/fail/broken"`, "/static/art/error.svg").Lacks("secret")
	c.Get("/wrong").OK(500).Has("Something broke")
	c.Post("/history/9/undo", nil).OK(404)
	c.Post("/history/x/undo", nil).OK(404)
	c.Post("/history/0/undo", nil).OK(404)

	c.Post("/shelves", url.Values{"name": {"Oils"}}).To("/shelves")
	c.Post("/history/1/undo", nil).To("/history")
	c.Post("/history/1/undo", url.Values{"back": {"/shelves"}}).OK(409).Has(`href="/shelves"`)
	c.Post("/history/1/undo", url.Values{"back": {"//evil.example"}}).OK(409).Has(`href="/"`)
}

func TestDatabaseDown(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	c.House.DB.Close()
	c.Get("/settings").OK(500).Has("Something broke")
	c.Post("/settings", nil).OK(500).Has(`href="/"`)
}

func TestClientGone(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	c := webtest.NewWith(t, func(c *web.Config) {
		c.Log = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, "/history", nil)
	r.Header.Set("Tailscale-User-Login", webtest.Alex)
	w := &gone{h: http.Header{}}
	c.App.ServeHTTP(w, r)
	if w.code != 499 || logs.Len() > 0 {
		t.Errorf("answered %d, logged %s", w.code, &logs)
	}
}

type gone struct {
	h    http.Header
	code int
}

func (g *gone) Header() http.Header         { return g.h }
func (g *gone) Write(b []byte) (int, error) { return 0, io.ErrClosedPipe }
func (g *gone) WriteHeader(code int)        { g.code = code }

func TestBadForm(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	c.Post("/settings", url.Values{"x": {strings.Repeat("x", 1<<20)}}).OK(413).Has("too much to send")
}

func TestHistory(t *testing.T) {
	t.Parallel()
	c := newShelves(t)
	c.Get("/history").OK(200).Has("Nothing has happened yet")
	add := func(name string, at time.Time) {
		t.Helper()
		c.House.Now = func() time.Time { return at }
		if _, err := c.House.Do(t.Context(), house.By{User: 1}, "shelf.add", name, func(a *house.Act) error {
			_, err := a.Exec(`INSERT INTO shelves (name) VALUES (?)`, name)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("Old", webtest.Now.AddDate(0, 0, -2))
	add("Late", webtest.Now.Add(-24*time.Hour+30*time.Minute))
	add("Noon", webtest.Now)
	// Newest first, by the reader's day: in Auckland it's already the 2nd.
	text := c.Get("/history").OK(200).Body.String()
	order(t, text, "Today", "Added Noon", "Yesterday", "Added Late", "27 Feb 2026", "Added Old")
	if strings.Contains(text, "Show earlier") {
		t.Error("offers more with nothing left")
	}
	c.Cookies["tz"] = "Pacific%2FAuckland"
	order(t, c.Get("/history").Body.String(), "Today", "Added Noon", "01:00", "Yesterday", "Added Late", "01:30", "28 Feb 2026", "Added Old")

	if _, err := c.House.DB.Exec(`INSERT INTO oauth_clients VALUES ('c', 'Claude', '[]', '2026-01-01T00:00:00Z');
		INSERT INTO oauth_grants (id, user_id, client_id, scope, resource, created_at, expires_at) VALUES (1, 1, 'c', 's', 'r', '2026-01-01T00:00:00Z', '9999-12-31T23:59:59Z');
		UPDATE actions SET grant_id = 1 WHERE id = 1;
		UPDATE actions SET kind = 'from.elsewhere' WHERE id = 2;
		UPDATE actions SET user_id = NULL WHERE id = 3`); err != nil {
		t.Fatal(err)
	}
	c.Get("/history").Has("alex, through Claude · ", `<p class="what">Late</p>`, `<p class="meta">Niuet · `)

	for range 47 {
		add("More", webtest.Now)
	}
	c.Get("/history").Has("Added Old").Lacks("Show earlier")
	add("More", webtest.Now)
	if n := strings.Count(c.Get("/history").Body.String(), "<h2>Today</h2>"); n != 1 {
		t.Errorf("today is headed %d times", n)
	}
	c.Get("/history").Has(`href="/history?before=2"`).Lacks("Added Old")
	c.Get("/history?before=2").OK(200).Has("Added Old").Lacks("Late", "Show earlier")
	c.Get("/history?before=-5").OK(200).Has("Added More")
}

// An action undone says so and offers no Undo; its undo does.
func TestHistoryUndone(t *testing.T) {
	t.Parallel()
	c := newShelves(t)
	c.Post("/shelves", url.Values{"name": {"Spices"}})
	c.Get("/history") // with the toast, whose Undo is another
	c.Get("/history").Has(`action="/history/1/undo"`).Lacks(`class="undone"`)
	c.Post("/history/1/undo", nil)
	c.Get("/history").Has(`class="undone"`, `action="/history/2/undo"`).Lacks(`action="/history/1/undo"`)
	for _, id := range []string{"0", "-1", "x", "99999999999999999999"} {
		c.Post("/history/"+id+"/undo", nil).OK(404)
	}
}

// An action too old to undo is in the history all the same, which says for
// how long one can be undone.
func TestHistoryForgotten(t *testing.T) {
	t.Parallel()
	for days, text := range map[int]string{0: "", 1: "can be undone for a day.", 180: "can be undone for 180 days."} {
		c := webtest.NewWith(t, func(c *web.Config) { c.UndoDays = days })
		c.Get("/history").Lacks("can be undone")
		tx := `INSERT INTO actions (user_id, kind, subject, at) VALUES (1, 'recipe.add', 'Stew', '2026-01-01T00:00:00Z')`
		if _, err := c.House.DB.Exec(tx); err != nil {
			t.Fatal(err)
		}
		page := c.Get("/history").Has("Stew", text).Lacks("/undo\"", "Undone")
		if text == "" {
			page.Lacks("can be undone")
		}
	}
}

// Undoing goes back to the page it was asked from, or when that took the
// page away, to the one above it.
func TestUndoOfThePageShown(t *testing.T) {
	t.Parallel()
	c := newShelves(t)
	c.Post("/shelves", url.Values{"name": {"Spices"}})
	c.Post("/shelves", url.Values{"name": {"Oils"}})
	c.Post("/history/2/undo", url.Values{"back": {"/shelves/1/jars?at=2"}}).To("/shelves/1/jars?at=2")
	c.Post("/history/1/undo", url.Values{"back": {"/shelves/1/jars?at=2"}}).To("/shelves")
	c.Post("/history/3/undo", url.Values{"back": {"/nowhere/at/all"}}).To("/history")
	c.Post("/history/4/undo", url.Values{"back": {"https://evil.example/"}}).To("/history")
}

// order fails the test unless text holds each of these, one after another.
func order(t *testing.T, text string, want ...string) {
	t.Helper()
	at := 0
	for _, w := range want {
		i := strings.Index(text[at:], w)
		if i < 0 {
			t.Fatalf("no %q after %q in\n%s", w, text[:at], text[at:])
		}
		at += i + len(w)
	}
}

func TestNewRefuses(t *testing.T) {
	t.Parallel()
	fails := func(want string, change func(*web.Section)) {
		t.Helper()
		s := shelves()
		change(&s)
		_, err := web.New(web.Config{Photos: &photos.Files{}, Sections: []web.Section{s}, Log: slog.New(slog.DiscardHandler)})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
	if _, err := web.New(web.Config{Log: slog.New(slog.DiscardHandler)}); err == nil || err.Error() != "web: there's nowhere to keep photos" {
		t.Errorf("without a folder for photos: %v", err)
	}
	fails("message nav.main is in two catalogs", func(s *web.Section) { s.Messages["en"]["nav.main"] = "x" })
	fails("no message act.shelf.drop", func(s *web.Section) { s.Kinds = append(s.Kinds, "shelf.drop") })
	fails("web: page store/nope", func(s *web.Section) { s.Pages["nope"] = nil })
	fails("two sections have a page settings", func(s *web.Section) { s.Name, s.Pages["settings"] = "", nil })
	fails("web: store:", func(s *web.Section) { s.Templates.(fstest.MapFS)["_bad.html"] = &fstest.MapFile{Data: []byte("{{")} })
}

// A section can have the phone offer the app for photos.
func TestShareTarget(t *testing.T) {
	t.Parallel()
	webtest.New(t).Get("/manifest.webmanifest").OK(200).Lacks("share_target")
	webtest.New(t, web.Section{Name: "a"}, web.Section{Name: "b", Share: "/b/shared"}).Get("/manifest.webmanifest").OK(200).
		Has(`"share_target":{"action":"/b/shared","enctype":"multipart/form-data","method":"POST","params":{"files":[{"accept":["image/jpeg","image/png","image/webp"],"name":"photos"}]}}`)
	if _, err := web.New(web.Config{Photos: &photos.Files{}, Sections: []web.Section{{Name: "a", Share: "/a"}, {Name: "b", Share: "/b"}}, Log: slog.New(slog.DiscardHandler)}); err == nil {
		t.Error("two sections take shared photos")
	}
	shop := func(context.Context, *house.House) (web.Shopping, error) { return web.Shopping{}, nil }
	if _, err := web.New(web.Config{Photos: &photos.Files{}, Sections: []web.Section{{Name: "a", Shopping: shop}, {Name: "b", Shopping: shop}}, Log: slog.New(slog.DiscardHandler)}); err == nil {
		t.Error("two sections have a place for the shopping")
	}
	stock := web.Stock{Got: func(context.Context, *house.Act, string, string) (string, error) { return "", nil }}
	if _, err := web.New(web.Config{Photos: &photos.Files{}, Sections: []web.Section{{Name: "a", Stock: stock}, {Name: "b", Stock: stock}}, Log: slog.New(slog.DiscardHandler)}); err == nil {
		t.Error("two sections keep the stock")
	}
}

func TestPWA(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	var m struct {
		Name, Lang, Description string
		Icons                   []struct{ Src, Purpose string }
	}
	if err := json.Unmarshal(c.Get("/manifest.webmanifest").OK(200).Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.Name != "Niuet" || m.Lang != "en" || m.Description == "" || len(m.Icons) != 4 {
		t.Errorf("%+v", m)
	}
	for _, i := range m.Icons {
		c.Get(i.Src).OK(200)
	}
	c.Get("/static/apple-touch-icon.png").OK(200)

	// Everything the service worker keeps is there, at the address pages
	// ask for it by.
	sw := c.Get("/sw.js").OK(200).Body.String()
	if !strings.Contains(sw, "/static/waiting.js?v=") {
		t.Error("the shell lacks a script pages use")
	}
	if !strings.Contains(sw, `{ cache: "reload" }`) {
		t.Error("the shell may keep an older version's files")
	}
	_, sw, _ = strings.Cut(sw, "const APP = ")
	var app struct {
		Cache string
		Shell []string
	}
	if err := json.NewDecoder(strings.NewReader(sw)).Decode(&app); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sw, "-"+c.App.Version+`"`) {
		t.Error("a new version that changes no static file keeps the old offline page")
	}
	page := c.Get("/offline").OK(200).Has("Can&#39;t reach home", `<a class="button" href="">Try again</a>`)
	if own := page.Header().Get("Niuet-Shell"); own == "" || own != app.Cache {
		t.Errorf("the offline page is of %q, which the worker compares", own)
	}
	for _, p := range app.Shell {
		c.Get(p).OK(200)
		if strings.Contains(p, "?v=") {
			page.Has(`"` + p + `"`)
		}
	}
	if !slices.Contains(app.Shell, "/static/art/asleep.svg") {
		t.Errorf("shell %q", app.Shell)
	}
}

// The pages a section says are kept reach the service worker.
func TestKeptPages(t *testing.T) {
	t.Parallel()
	webtest.New(t).Get("/sw.js").Has(`"kept":[]`)
	webtest.New(t, web.Section{Name: "shelf", Tabs: []web.Tab{{Path: "/shelf"}}, Kept: "^/shelf$"}).
		Get("/sw.js").Has(`"kept":[["/shelf","^/shelf$"]]`)
}

// The offline page is shown to whoever opens the browser later.
func TestOfflineSaysNothingOfWho(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	c.Headers["Tailscale-User-Name"] = "Alexandra"
	c.Post("/settings", url.Values{"theme": {"dark"}}).To("/settings")
	c.Get("/offline").Has(`data-theme="dark"`).Lacks("Alexandra", webtest.Alex)
}

func TestTailscaleName(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	c.Headers["Tailscale-User-Name"] = "=?utf-8?q?N=C3=BAria?="
	c.Get("/").OK(200)
	users, err := c.House.Users(t.Context())
	if err != nil || len(users) != 1 || users[0].Name != "Núria" {
		t.Errorf("%+v %v", users, err)
	}
	// One that can't be read stays as it came.
	c = webtest.New(t)
	c.Headers["Tailscale-User-Name"] = "=?nowhere?q?Alex?="
	c.Get("/").OK(200)
	if users, err := c.House.Users(t.Context()); err != nil || len(users) != 1 || users[0].Name != "=?nowhere?q?Alex?=" {
		t.Errorf("%+v %v", users, err)
	}
}

// Pages and files are compressed for the app's own pages; for another
// site only the files, which hold nothing of the household's.
func TestCompressed(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	c.Headers = map[string]string{"Accept-Encoding": "gzip", "Sec-Fetch-Site": "same-origin"}
	for _, path := range []string{"/settings", "/static/app.css", "/static/app.js"} {
		gz := c.Get(path).OK(200)
		if gz.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%s: %v", path, gz.Header())
			continue
		}
		zr, err := gzip.NewReader(gz.Body)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(zr)
		delete(c.Headers, "Accept-Encoding")
		if plain := c.Get(path).Body.String(); string(got) != plain {
			t.Errorf("%s: decompressed body differs", path)
		}
		c.Headers["Accept-Encoding"] = "gzip"
	}
	c.Headers["Sec-Fetch-Site"] = "cross-site"
	if h := c.Get("/settings").Header(); h.Get("Content-Encoding") != "" {
		t.Errorf("page for another site compressed: %v", h)
	}
	if h := c.Get("/static/none.css").OK(404).Header(); h.Get("Cache-Control") != "" {
		t.Errorf("a missing file is kept: %v", h)
	}
	if h := c.Get("/static/app.css").Header(); h.Get("Content-Encoding") != "gzip" || h.Get("Cache-Control") != "private, max-age=86400" {
		t.Errorf("static file: %v", h)
	}
}

// A toast shows once: the page that shows it has the browser drop it.
func TestToastShowsOnce(t *testing.T) {
	t.Parallel()
	c := newShelves(t)
	c.Post("/shelves", url.Values{"name": {"Spices"}})
	for _, ck := range c.Get("/shelves").Has(`data-hook="toast"`).Result().Cookies() {
		if ck.Name == "toast" && ck.MaxAge < 0 {
			return
		}
	}
	t.Error("the toast's cookie stays")
}

func TestExport(t *testing.T) {
	t.Parallel()
	c := webtest.NewWith(t, func(c *web.Config) {
		c.Sections = []web.Section{{Name: "quiet"}, {Name: "store", Export: func(_ context.Context, _ *house.House, file func(name, text string) error) error {
			return file("store.md", "Oils")
		}}}
	})
	c.Get("/settings").OK(200).Has(`href="/export" download`)
	page := c.Get("/export").OK(200)
	for name, want := range map[string]string{
		"Content-Type": "application/zip", "Content-Disposition": `attachment; filename="niuet-20260301.zip"`, "Cache-Control": "no-store",
	} {
		if got := page.Header().Get(name); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
	z, err := zip.NewReader(bytes.NewReader(page.Body.Bytes()), int64(page.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if text, err := fs.ReadFile(z, "store.md"); err != nil || string(text) != "Oils" {
		t.Errorf("%q, %v", text, err)
	}
	if data, err := fs.ReadFile(z, "niuet.json"); err != nil || !strings.Contains(string(data), `"version":"1.2.3"`) {
		t.Errorf("%s, %v", data, err)
	}
}

func TestShopping(t *testing.T) {
	t.Parallel()
	to := web.Link{URL: "/shop", Label: "Shop"}
	shop := web.Section{Name: "shop", Shopping: func(context.Context, *house.House) (web.Shopping, error) { return web.Shopping{To: to}, nil }}
	if s, err := webtest.New(t, shop).App.Shopping(t.Context()); err != nil || s.To != to {
		t.Errorf("a section's place for the shopping: %+v, %v", s, err)
	}
	if s, err := webtest.New(t).App.Shopping(t.Context()); err != nil || s.To != (web.Link{}) || s.On("Rice") != (web.Link{}) {
		t.Errorf("without one: %+v, %v", s, err)
	}
}
