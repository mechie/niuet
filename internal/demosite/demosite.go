// Package demosite runs the app on the demo house inside a browser:
// cmd/niuet-wasm hands it each request a service worker catches. The
// house lives in memory, opened from a snapshot that Build writes, and
// Save gives it back for the worker to keep.
package demosite

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/serdes"
	"github.com/ncruces/go-sqlite3/vfs/memdb"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/demo"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/sections"
	"github.com/mechie/niuet/internal/web"
)

// Login is the visitor's.
const Login = "alex@example.com"

// Build writes the demo house to a new database at path, with its photos
// in dir, ready to ship: one file, no WAL. It returns the schema version,
// which tells a saved house from an older build.
func Build(ctx context.Context, path, dir string, now time.Time) (int, error) {
	d, err := db.Open(ctx, path)
	if err != nil {
		return 0, err
	}
	defer d.Close()
	if _, err := db.Migrate(ctx, d, db.Migrations); err != nil {
		return 0, err
	}
	if err := demo.Seed(ctx, &house.House{DB: d}, &photos.Files{Dir: dir}, Login, now); err != nil {
		return 0, err
	}
	for _, q := range []string{`PRAGMA wal_checkpoint(TRUNCATE)`, `PRAGMA journal_mode=DELETE`, `VACUUM`} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			return 0, err
		}
	}
	return db.SchemaVersion(ctx, d)
}

// Server is the app on one house in memory.
type Server struct {
	DB     *sql.DB
	name   string // memdb's
	app    http.Handler
	jar    *cookiejar.Jar
	saving sync.Mutex // Save's: a copy is handed over before the next is made
}

// Config is what Open runs the app with.
type Config struct {
	Version string
	Log     *slog.Logger
	Photos  string // the folder they're in
}

var opened atomic.Int64

// Open opens a house from a snapshot (Build's file, or Serialize's bytes)
// and serves the app on it. No assistant can connect: nothing outside the
// browser reaches it.
func Open(ctx context.Context, snapshot []byte, cfg Config) (*Server, error) {
	name := "demo" + strconv.FormatInt(opened.Add(1), 10) + ".db"
	memdb.Create(name, bytes.Clone(snapshot)) // memdb writes into the bytes it's given
	d, err := driver.Open("file:/" + name + "?vfs=memdb&_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		memdb.Delete(name)
		return nil, err
	}
	d.SetMaxOpenConns(1)
	fail := func(err error) (*Server, error) {
		d.Close()
		memdb.Delete(name)
		return nil, err
	}
	if _, err := db.Migrate(ctx, d, db.Migrations); err != nil {
		return fail(err)
	}
	app, err := web.New(web.Config{
		House: &house.House{DB: d}, Photos: &photos.Files{Dir: cfg.Photos}, Sections: sections.All(),
		AllowedLogins: []string{Login}, Log: cfg.Log, Version: cfg.Version, UndoDays: demo.UndoDays,
	})
	if err != nil {
		return fail(err)
	}
	app.Due(ctx) // once: nothing here outlives the page for long
	return newServer(d, name, app), nil
}

func newServer(d *sql.DB, name string, app http.Handler) *Server {
	jar, _ := cookiejar.New(nil)
	return &Server{DB: d, name: name, app: app, jar: jar}
}

// site is where the jar thinks the app is: https, so Secure cookies stick.
var site = &url.URL{Scheme: "https", Host: "demo.invalid", Path: "/"}

// Do serves r as the visitor. A service worker's requests say neither the page's
// cookies nor how it asked, so Do keeps the app's cookies itself and
// takes mode (Request.mode: navigate, cors, …) and tz (what the page puts
// in the "tz" cookie) from the caller. Of the cookies r has, only those
// that app.js sets for where the app was left go on.
func (s *Server) Do(r *http.Request, mode, tz string) *http.Response {
	u := site.ResolveReference(&url.URL{Path: r.URL.Path, RawQuery: r.URL.RawQuery})
	left := append(r.CookiesNamed("at"), r.CookiesNamed("tab")...)
	r.Header.Del("Cookie")
	for _, c := range left {
		r.AddCookie(c)
	}
	for _, c := range s.jar.Cookies(u) {
		r.AddCookie(c)
	}
	if tz != "" {
		r.AddCookie(&http.Cookie{Name: "tz", Value: url.QueryEscape(tz)}) // #nosec G124 -- a request's cookie: only its name and value are sent
	}
	if mode != "" {
		r.Header.Set("Sec-Fetch-Mode", mode)
	}
	r.Header.Set("Tailscale-User-Login", Login)
	r.Header.Set("Tailscale-User-Name", "Alex")
	// A service worker's Response is taken as already decoded, so a
	// gzipped body would reach the page as gzip.
	r.Header.Del("Accept-Encoding")
	rec := httptest.NewRecorder()
	s.app.ServeHTTP(rec, r)
	res := rec.Result()
	s.jar.SetCookies(u, res.Cookies())
	res.Header.Del("Set-Cookie")
	return res
}

// Save copies the house out and hands it to keep before the next copy is
// made, so copies reach the worker in the order they were made.
func (s *Server) Save(ctx context.Context, keep func(house []byte)) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	b, err := s.Serialize(ctx)
	if err != nil {
		return err
	}
	keep(b)
	return nil
}

// Serialize copies the house out. It has one connection, so copies and
// writes take turns.
func (s *Server) Serialize(ctx context.Context) ([]byte, error) {
	c, err := s.DB.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	var out []byte
	err = c.Raw(func(dc any) error {
		raw, ok := dc.(interface{ Raw() *sqlite3.Conn })
		if !ok {
			return fmt.Errorf("demosite: %T isn't a SQLite connection", dc)
		}
		out, err = serdes.Serialize(raw.Raw(), "main")
		return err
	})
	return out, err
}

// Close closes the house and frees its memory.
func (s *Server) Close() error {
	err := s.DB.Close()
	memdb.Delete(s.name)
	return err
}
