// Package web is the app's shell: who is asking, the layout and shared
// components, the installable app, Settings and the history. Each section
// (cooking, notes) plugs its pages into it as a Section and never needs
// to know about another.
package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/mechie/butaca/kit/oauth"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/push"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// StaticFS are the files served under /static/.
func StaticFS() fs.FS {
	static, _ := fs.Sub(staticFS, "static")
	return static
}

func init() {
	// Go's own table lacks it, and a distroless image has no mime.types.
	mime.AddExtensionType(".woff2", "font/woff2")
}

// Config is what the shell needs from the app.
type Config struct {
	House         *house.House
	Photos        *photos.Files // where the pictures people add are kept
	Sections      []Section
	AllowedLogins []string
	Log           *slog.Logger
	Version       string
	Now           func() time.Time // nil: time.Now
	UndoDays      int              // for how many days what's done can be undone; 0: always
	// Health returns the names of failing checks beyond the database's
	// (backups, disk), for /healthz; nil: none.
	Health func(context.Context) []string
	// OAuth signs assistants in; nil: none can connect.
	OAuth *oauth.Server
	// Push sends notifications; nil: there are none.
	Push *push.Sender
}

// An App is the shell with its sections. Sections' handlers use it to
// answer: Render, Fail, Toast, SeeOther and the rest.
type App struct {
	Config
	messages *i18n.Bundle
	pages    map[string]map[string]*template.Template // by locale, then page name
	types    map[string]reflect.Type
	tabs     []Tab
	kinds    map[string]bool
	mux      *http.ServeMux // every page, once it's known who asks
	quiet    []string
	share    string
	runsOut  []string
	shopping func(context.Context, *house.House) (Shopping, error) // nil: no section has one
	stock    Stock
	kept     [][2]string // each a tab's path and its section's Kept
	grants   *oauth.Grants
	handler  http.Handler
}

// New builds the app. It fails when two sections clash, or one's
// templates don't parse.
func New(cfg Config) (*App, error) {
	if cfg.Photos == nil {
		return nil, errors.New("web: there's nowhere to keep photos")
	}
	a := &App{Config: cfg, kinds: map[string]bool{}, kept: [][2]string{}, types: pageTypes(cfg.Sections)}
	catalogs := []i18n.Catalog{Messages}
	for _, s := range cfg.Sections {
		catalogs = append(catalogs, s.Messages)
		a.tabs = append(a.tabs, s.Tabs...)
		if s.Kept != "" {
			a.kept = append(a.kept, [2]string{s.Tabs[0].Path, s.Kept})
		}
		if s.Share != "" {
			if a.share != "" {
				return nil, fmt.Errorf("web: both %s and %s take shared photos", a.share, s.Share)
			}
			a.share = s.Share
		}
		if s.Shopping != nil {
			if a.shopping != nil {
				return nil, fmt.Errorf("web: %s isn't the only one with a place for the shopping", s.Name)
			}
			a.shopping = s.Shopping
		}
		if s.Stock.Got != nil {
			if a.stock.Got != nil {
				return nil, fmt.Errorf("web: %s isn't the only one that keeps the stock", s.Name)
			}
			a.stock = s.Stock
		}
		a.quiet = append(a.quiet, s.Quiet...)
		a.runsOut = append(a.runsOut, s.RunsOut...)
		for _, k := range s.Kinds {
			a.kinds[k] = true
		}
	}
	var err error
	if a.messages, err = i18n.Merge(catalogs...); err != nil {
		return nil, err
	}
	en := a.English()
	for k := range a.kinds {
		if !en.Has("act." + k) {
			return nil, fmt.Errorf("web: no message act.%s for the history", k)
		}
	}
	if a.pages, err = parsePages(a.messages, cfg.Sections); err != nil {
		return nil, err
	}

	if a.Push != nil {
		a.Push.Allowed = func(login string) bool { return allows(a.AllowedLogins, login) }
	}
	a.grants = oauth.NewGrants(cfg.House.DB, cfg.Now, cfg.Log)
	mux := http.NewServeMux()
	a.mux = mux
	a.Routes(mux)
	for _, s := range cfg.Sections {
		if s.Routes != nil {
			s.Routes(a, mux)
		}
	}
	mux.Handle("GET /static/", cacheStatic(http.StripPrefix("/static/", staticFiles(StaticFS()))))
	mux.Handle("GET "+photos.Path, a.Photos)
	mux.HandleFunc("/", a.NotFound)

	// /healthz is served without identity (the container's healthcheck
	// calls it directly); everything else requires an allowed Tailscale
	// login and passes cross-origin protection.
	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", a.healthz)
	root.Handle("/", requireIdentity(cfg.Log, cfg.AllowedLogins,
		http.NewCrossOriginProtection().Handler(compress(a.withUser(mux)))))
	a.handler = logRequests(cfg.Log, securityHeaders(root))
	return a, nil
}

// Shopping is where what the house has run out of can go.
func (a *App) Shopping(ctx context.Context) (Shopping, error) {
	if a.shopping == nil {
		return Shopping{On: func(string) Link { return Link{} }}, nil
	}
	return a.shopping(ctx, a.House)
}

// Stock is told what's bought. Without a section that keeps one, it's the
// zero Stock.
func (a *App) Stock() Stock { return a.stock }

// English writes in the default locale.
func (a *App) English() *i18n.Printer { return a.messages.For(i18n.Default) }

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.handler.ServeHTTP(w, r) }

// Routes registers the shell's own pages, as each section's Routes does
// its.
func (a *App) Routes(mux Router) {
	mux.HandleFunc("GET /{$}", a.home)
	mux.HandleFunc("GET /manifest.webmanifest", a.manifest)
	mux.HandleFunc("GET /sw.js", a.serviceWorker)
	mux.HandleFunc("GET /offline", a.offline)
	mux.HandleFunc("GET /settings", a.settings)
	mux.HandleFunc("POST /settings", a.settingsSave)
	mux.HandleFunc("POST /notifications", a.notifyLater)
	mux.HandleFunc("POST /notifications/off", a.notifyOff)
	mux.HandleFunc("POST /settings/devices", a.deviceSave)
	mux.HandleFunc("POST /settings/devices/{id}/off", a.deviceOff)
	mux.HandleFunc("GET /export", a.export)
	mux.HandleFunc("POST /settings/connections/{id}/disconnect", a.disconnect)
	mux.HandleFunc("GET /oauth/authorize", a.authorize)
	mux.HandleFunc("POST /oauth/authorize", a.authorize)
	mux.HandleFunc("GET /history", a.history)
	mux.HandleFunc("POST /history/{id}/undo", a.undo)
}

// Where someone was, as app.js writes it down: the page, for a few hours,
// and its tab.
const (
	atCookie  = "at"
	tabCookie = "tab"
	// goingCookie is the page home has just said to go to, for app.js to
	// tell, when there's no signal to show it, from one someone went to.
	goingCookie = "going"
)

// home goes to where someone left the app: a phone closes it behind their
// back, and it opens here. Without that, it's the first tab.
func (a *App) home(w http.ResponseWriter, r *http.Request) {
	if len(a.tabs) == 0 {
		a.Render(w, r, http.StatusOK, "home", &Page{})
		return
	}
	if at := left(r, atCookie); at != "" && at != "/" && localPath(at) {
		// Once: the page writes itself down again, unless it's gone.
		http.SetCookie(w, &http.Cookie{Name: atCookie, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
		http.SetCookie(w, &http.Cookie{Name: goingCookie, Value: strings.ReplaceAll(url.QueryEscape(at), "+", "%20"), Path: "/", MaxAge: 60, Secure: true, SameSite: http.SameSiteStrictMode}) // #nosec G124 -- app.js reads it
		SeeOther(w, r, at)
		return
	}
	to := a.tabs[0].Path
	if tab := left(r, tabCookie); slices.ContainsFunc(a.tabs, func(t Tab) bool { return t.Path == tab }) {
		to = tab
	}
	SeeOther(w, r, to)
}

func left(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	s, _ := url.QueryUnescape(c.Value)
	return s
}

// healthz answers "ok", or 503 and the names of the failing checks.
// Anyone on the tailnet can call it, so why a check fails goes only to
// the log.
func (a *App) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var failing []string
	var one int
	if err := a.House.DB.QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil {
		a.Log.Error("healthz: database", "err", err)
		failing = append(failing, "database")
	}
	if a.Health != nil {
		failing = append(failing, a.Health(ctx)...)
	}
	if len(failing) > 0 {
		http.Error(w, "unhealthy: "+strings.Join(failing, ", "), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("ok\n"))
}

// cacheStatic lets browsers keep static files for a day; they change only
// with a new version.
func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, max-age=86400")
		next.ServeHTTP(w, r)
	})
}

func (a *App) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}
