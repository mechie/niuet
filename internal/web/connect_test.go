package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mechie/butaca/kit/oauth"

	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/web/webtest"
)

const (
	callback = "https://claude.ai/api/mcp/auth_callback"
	mcpURL   = "https://niuet-mcp.example.ts.net/mcp"
)

// newConnecting is an app that assistants can connect to, one of which,
// c1, has introduced itself, and a clock the test moves.
func newConnecting(t *testing.T, set ...func(*web.Config)) (*webtest.Client, *time.Time) {
	t.Helper()
	now := webtest.Now
	c := webtest.NewWith(t, func(c *web.Config) {
		c.Now = func() time.Time { return now }
		auth, err := oauth.New(oauth.Config{
			App: web.OAuthApp, DB: c.House.DB, Issuer: "https://niuet-mcp.example.ts.net", AppURL: "https://niuet.example.ts.net",
			RedirectURIs: []string{callback}, AllowedLogins: c.AllowedLogins, Now: c.Now,
		})
		if err != nil {
			t.Fatal(err)
		}
		c.OAuth = auth
		for _, f := range set {
			f(c)
		}
	})
	c.Exec(`INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES ('c1', 'Claude', '["` + callback + `"]', '2026-01-01T00:00:00Z')`)
	return c, &now
}

func link(challenge string) url.Values {
	return url.Values{
		"response_type": {"code"}, "client_id": {"c1"}, "redirect_uri": {callback},
		"code_challenge": {strings.Repeat(challenge, 43)}, "code_challenge_method": {"S256"}, "state": {"s"},
	}
}

// open follows an assistant's link to the page that asks, and returns the
// request the page posts back.
func open(t *testing.T, c *webtest.Client, challenge string) url.Values {
	t.Helper()
	return follow(t, c, link(challenge))
}

func follow(t *testing.T, c *webtest.Client, link url.Values) url.Values {
	t.Helper()
	to := c.Get("/oauth/authorize?" + link.Encode()).OK(http.StatusSeeOther).Header().Get("Location")
	u, err := url.Parse(to)
	if err != nil || u.Path != "/oauth/authorize" || u.Query().Get("started") == "" {
		t.Fatalf("the link leads to %s", to)
	}
	return u.Query()
}

func with(v url.Values, set ...string) url.Values {
	out := url.Values{}
	for k, x := range v {
		out[k] = x
	}
	for i := 0; i < len(set); i += 2 {
		out.Set(set[i], set[i+1])
	}
	return out
}

// Whoever lets an assistant write is told how far what it does can be undone.
func TestConsentUndo(t *testing.T) {
	t.Parallel()
	for days, want := range map[int]string{0: "Every change can be undone from the history.", 180: "What&#39;s done can be undone for 180 days."} {
		c, _ := newConnecting(t, func(c *web.Config) { c.UndoDays = days })
		page := c.Get("/oauth/authorize?" + open(t, c, "a").Encode()).OK(200).Has(want)
		if days > 0 {
			page.Lacks("Every change")
		}
	}
}

func TestConsent(t *testing.T) {
	t.Parallel()
	c, now := newConnecting(t)
	const at = "/oauth/authorize"
	q := open(t, c, "a")
	page := c.Get(at + "?" + q.Encode()).OK(200)
	page.Has("Connect Claude", "Claude wants to use Niuet as alex", "The answer goes to claude.ai", `name="access" value="write" checked`,
		`name="started" value="`, `name="code_challenge" value="aaaa`, `value="allow"`, `value="deny"`)
	if csp := page.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self' https://claude.ai;") {
		t.Errorf("the answer can't leave the app: %s", csp)
	}
	if csp := c.Get("/settings").Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self';") {
		t.Errorf("other pages' forms may leave the app: %s", csp)
	}

	// Allowing sends a code, and what it may do with it.
	scope := func(challenge string) (s, lifetime string) {
		if err := c.House.DB.QueryRow(`SELECT scope, lifetime FROM oauth_codes WHERE code_challenge = ?`, strings.Repeat(challenge, 43)).Scan(&s, &lifetime); err != nil {
			t.Fatal(err)
		}
		return s, lifetime
	}
	answer := func(who *webtest.Client, v url.Values, want string) {
		t.Helper()
		to := who.Post(at, v).OK(http.StatusSeeOther).Header().Get("Location")
		if !strings.HasPrefix(to, callback+"?") || !strings.Contains(to, want) || !strings.Contains(to, "state=s") {
			t.Errorf("answered at %s, want %s", to, want)
		}
	}
	answer(c, with(q, "decision", "allow", "access", "write"), "code=niuet_c_")
	if s, l := scope("a"); s != "household:read household:write" || l != "none" {
		t.Errorf("allowed %q for %q", s, l)
	}
	answer(c, with(open(t, c, "b"), "decision", "allow", "access", "read"), "code=niuet_c_")
	if s, _ := scope("b"); s != "household:read" {
		t.Errorf("only reading allows %q", s)
	}

	// It's answered once: back at the page, or sent again.
	c.Get(at+"?"+q.Encode()).OK(200).Has("You already allowed this connection", `href="/settings"`).Lacks(`value="allow"`)
	c.Post(at, with(q, "decision", "allow", "access", "write")).OK(200).Has("You already allowed this connection")
	c.As(webtest.Sam).Post(at, with(q, "decision", "allow")).OK(400).Has("isn&#39;t valid")
	no := open(t, c, "d")
	answer(c, with(no, "decision", "deny"), "error=access_denied")
	c.Post(at, with(no, "decision", "allow")).OK(200).Has("You didn&#39;t allow this connection")
	// Anything but a yes is a no.
	answer(c, with(open(t, c, "e")), "error=access_denied")

	// It has ten minutes, from when the page was first shown.
	late := open(t, c, "f")
	*now = now.Add(11 * time.Minute)
	c.Get(at + "?" + late.Encode()).OK(200).Has("took too long")
	c.Post(at, with(late, "decision", "allow")).OK(200).Has("took too long")
	c.Get(at + "?" + with(late, "started", "1.x").Encode()).OK(200).Has("took too long")

	// A link that was tampered with goes nowhere; one that only asks wrong
	// is told so.
	c.Get(at + "?" + with(link("g"), "redirect_uri", "https://evil.example/").Encode()).OK(400).Has("isn&#39;t valid")
	c.Get(at + "?" + with(link("g"), "client_id", "c2").Encode()).OK(400)
	if to := c.Get(at + "?" + with(link("g"), "response_type", "token").Encode()).OK(303).Header().Get("Location"); !strings.HasPrefix(to, callback+"?error=") {
		t.Errorf("asking wrong leads to %s", to)
	}

	// One on this computer that listens on an IPv6 address.
	c.Exec(`INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES ('c6', 'Claude', '["http://[::1]/cb"]', '2026-01-01T00:00:00Z')`)
	six := c.Get(at + "?" + follow(t, c, with(link("h"), "client_id", "c6", "redirect_uri", "http://[::1]:9191/cb")).Encode()).OK(200).Has(`value="allow"`)
	if csp := six.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self' http:;") {
		t.Errorf("the answer can't reach [::1]: %s", csp)
	}

	// With connecting off there's no such page.
	webtest.New(t).Get(at + "?" + link("a").Encode()).OK(404)
}

func TestConnections(t *testing.T) {
	t.Parallel()
	c, _ := newConnecting(t)
	c.Get("/settings").OK(200).Has(`id="claude"`, `value="`+mcpURL+`"`, "Connector address").Lacks("Disconnect")
	c.As(webtest.Sam).Get("/settings").OK(200)
	c.Exec(`INSERT INTO oauth_grants (id, user_id, client_id, scope, resource, created_at, expires_at, used_at, revoked_at)
		SELECT g.column1, u.id, 'c1', g.column3, '` + mcpURL + `', '2026-01-01T00:00:00Z', g.column4, g.column5, g.column6
		FROM (VALUES (5, 'alex@example.com', 'household:read household:write', '9999-12-31T23:59:59Z', '2026-01-02T00:00:00Z', NULL),
			(6, 'alex@example.com', 'household:read', '9999-12-31T23:59:59Z', NULL, NULL),
			(7, 'alex@example.com', 'household:read', '9999-12-31T23:59:59Z', NULL, '2026-01-02T00:00:00Z'),
			(8, 'sam@example.com', 'household:read', '9999-12-31T23:59:59Z', NULL, NULL)) g JOIN users u ON u.auth_subject = g.column2`)
	page := c.Get("/settings").OK(200)
	page.Has("/settings/connections/5/disconnect", "/settings/connections/6/disconnect", "Connected 1 Jan 2026 · can change things · last used 2 Jan 2026", "Connected 1 Jan 2026 · only reads<")
	page.Lacks("/settings/connections/7/", "/settings/connections/8/")
	// Changing something else here keeps showing them.
	c.Post("/settings", url.Values{"theme": {"loud"}}).OK(422).Has("/settings/connections/5/disconnect")

	c.Post("/settings/connections/5/disconnect", nil).To("/settings#claude")
	c.Get("/settings").OK(200).Lacks("/settings/connections/5/")
	for _, id := range []string{"5", "7", "8", "99", "x"} {
		c.Post("/settings/connections/"+id+"/disconnect", nil).OK(404)
	}

	// With connecting off, what's connected can still be disconnected, and
	// then there's nothing to say.
	off, err := web.New(web.Config{Photos: &photos.Files{}, House: c.House, AllowedLogins: c.App.AllowedLogins, Log: c.App.Log, Now: c.App.Now})
	if err != nil {
		t.Fatal(err)
	}
	o := *c
	o.App = off
	o.Get("/settings").OK(200).Has("/settings/connections/6/disconnect").Lacks("Connector address", "custom connector")
	o.Post("/settings/connections/6/disconnect", nil).To("/settings#claude")
	o.Get("/settings").OK(200).Lacks(`id="claude"`)
}

func TestPruneConnections(t *testing.T) {
	t.Parallel()
	c, _ := newConnecting(t)
	c.Get("/settings").OK(200)
	c.Exec(`INSERT INTO oauth_grants (id, user_id, client_id, scope, resource, created_at, expires_at)
		SELECT 5, id, 'c1', 'household:read', '` + mcpURL + `', '2026-01-01T00:00:00Z', '9999-12-31T23:59:59Z' FROM users`)
	c.Exec(`INSERT INTO oauth_tokens (hash, grant_id, kind, expires_at) VALUES ('old', 5, 'access', '2026-01-01T01:00:00Z'), ('new', 5, 'access', '2030-01-01T01:00:00Z')`)
	if err := c.App.PruneConnections(t.Context()); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := c.House.DB.QueryRow(`SELECT group_concat(hash) FROM oauth_tokens`).Scan(&left); err != nil || left != "new" {
		t.Errorf("left %q, %v", left, err)
	}
}
