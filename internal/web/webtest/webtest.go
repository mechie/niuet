// Package webtest runs the app for tests: the shell's, and each section's
// with its pages in it.
package webtest

import (
	"bytes"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/web"
)

// Now is what the test app's clock says.
var Now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// The two people of the test household.
const (
	Alex = "alex@example.com"
	Sam  = "sam@example.com"
)

// A Client is a browser on a test app, as one person.
type Client struct {
	t       testing.TB
	App     *web.App
	House   *house.House
	Login   string
	Headers map[string]string // sent with every request
	Cookies map[string]string
}

// New starts an app with these sections on an empty household, and
// returns Alex's browser. Its clock stands still at Now.
func New(t testing.TB, sections ...web.Section) *Client {
	t.Helper()
	return NewWith(t, func(c *web.Config) { c.Sections = sections })
}

// NewWith is New with the app's configuration changed by change.
func NewWith(t testing.TB, change func(*web.Config)) *Client {
	t.Helper()
	now := func() time.Time { return Now }
	h := &house.House{DB: dbtest.Migrated(t), Now: now}
	cfg := web.Config{
		House: h, Photos: &photos.Files{Dir: t.TempDir()}, AllowedLogins: []string{Alex, Sam},
		Log: slog.New(slog.DiscardHandler), Version: "1.2.3", Now: now,
	}
	change(&cfg)
	app, err := web.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return &Client{t: t, App: app, House: h, Login: Alex, Headers: map[string]string{}, Cookies: map[string]string{}}
}

// As is the same app in another person's browser.
func (c *Client) As(login string) *Client {
	d := *c
	d.Login, d.Headers, d.Cookies = login, map[string]string{}, map[string]string{}
	return &d
}

// Get asks for a page.
func (c *Client) Get(path string) *Response { return c.do(http.MethodGet, path, nil) }

// Post sends a form.
func (c *Client) Post(path string, form url.Values) *Response {
	return c.do(http.MethodPost, path, form)
}

// Send sends a form with files, all in one field.
func (c *Client) Send(path string, form url.Values, field string, files ...[]byte) *Response {
	c.t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	for k, vs := range form {
		for _, v := range vs {
			m.WriteField(k, v)
		}
	}
	for _, f := range files {
		w, _ := m.CreateFormFile(field, "photo")
		w.Write(f)
	}
	m.Close()
	return c.request(http.MethodPost, path, m.FormDataContentType(), &b)
}

func (c *Client) do(method, path string, form url.Values) *Response {
	c.t.Helper()
	ctype := ""
	if method == http.MethodPost {
		ctype = "application/x-www-form-urlencoded"
	}
	return c.request(method, path, ctype, strings.NewReader(form.Encode()))
}

func (c *Client) request(method, path, ctype string, body io.Reader) *Response {
	c.t.Helper()
	r := httptest.NewRequest(method, "https://niuet.example.ts.net"+path, body)
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	if c.Login != "" {
		r.Header.Set("Tailscale-User-Login", c.Login)
	}
	for k, v := range c.Headers {
		r.Header.Set(k, v)
	}
	for k, v := range c.Cookies {
		r.AddCookie(&http.Cookie{Name: k, Value: v}) // #nosec G124 -- a request cookie, whose attributes are never sent
	}
	w := httptest.NewRecorder()
	c.App.ServeHTTP(w, r)
	for _, ck := range w.Result().Cookies() {
		if ck.MaxAge < 0 {
			delete(c.Cookies, ck.Name)
		} else {
			c.Cookies[ck.Name] = ck.Value
		}
	}
	return &Response{ResponseRecorder: w, t: c.t, what: method + " " + path}
}

// A Response is what the app answered.
type Response struct {
	*httptest.ResponseRecorder
	t    testing.TB
	what string
}

// OK fails the test unless the answer has status code.
func (r *Response) OK(code int) *Response {
	r.t.Helper()
	if r.Code != code {
		r.t.Fatalf("%s: %d, want %d\n%s", r.what, r.Code, code, r.Body)
	}
	return r
}

// To fails the test unless the answer redirects to path.
func (r *Response) To(path string) *Response {
	r.t.Helper()
	if got := r.Header().Get("Location"); r.Code != http.StatusSeeOther || got != path {
		r.t.Fatalf("%s: %d to %q, want to %q\n%s", r.what, r.Code, got, path, r.Body)
	}
	return r
}

// Has fails the test unless the page holds each of these.
func (r *Response) Has(want ...string) *Response {
	r.t.Helper()
	for _, s := range want {
		if !strings.Contains(r.Body.String(), s) {
			r.t.Errorf("%s: no %q in\n%s", r.what, s, r.Body)
		}
	}
	return r
}

// Lacks fails the test if the page holds any of these.
func (r *Response) Lacks(not ...string) *Response {
	r.t.Helper()
	for _, s := range not {
		if strings.Contains(r.Body.String(), s) {
			r.t.Errorf("%s: has %q in\n%s", r.what, s, r.Body)
		}
	}
	return r
}

// Exec runs SQL on the house's database, for what the app can't make on
// its own.
func (c *Client) Exec(query string, args ...any) {
	c.t.Helper()
	if _, err := c.House.DB.Exec(query, args...); err != nil {
		c.t.Fatal(err)
	}
}
