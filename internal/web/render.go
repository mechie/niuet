package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"

	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
)

// A Page is what every template gets. Handlers fill in the first part;
// Render, the rest.
type Page struct {
	Title string // the page's heading, already in the reader's language; "": none
	Tab   string // the current tab's Path; "": none
	Back  *Link  // the page above this one
	Data  any    // the page's own data, of the type its section's Pages gives
	Error string // a translated message for the whole form
	Field string // the form field the error is about
	Form  url.Values
	Full  bool // dark, and without the tabs: for reading from across the kitchen

	User    house.User
	Lang    string
	Version string
	Assets  string // cache-busting key for static files
	Tabs    []Tab
	Toast   *toast // what the last tap did, shown once
	Today   fuzzy.Date
	URL     *url.URL
	At      string // Tab, on a page the app can open again at (home); else empty
	// TZ is the time zone Today was computed in, for app.js to check on
	// pages it may redraw (GETs); empty otherwise.
	TZ string
	// Push is the key a browser turns notifications on with; "": there are
	// none.
	Push string
}

// A Link is a place to go and what it's called, already translated.
type Link struct{ URL, Label string }

// Render writes a page in the reader's language: name is the section's
// name and the page's ("cooking/recipe"). It draws to a buffer first, so a
// template's error is a clean 500.
func (a *App) Render(w http.ResponseWriter, r *http.Request, status int, name string, p *Page) {
	if err := a.writePage(w, r, status, name, p); err != nil {
		a.serverError(w, r, err)
	}
}

// writePage writes a page, or nothing and why it couldn't.
func (a *App) writePage(w http.ResponseWriter, r *http.Request, status int, name string, p *Page) error {
	want, ok := a.types[name]
	if !ok {
		return fmt.Errorf("render: no page %q", name)
	}
	if reflect.TypeOf(p.Data) != want {
		return fmt.Errorf("render %s: data is %T, want %v", name, p.Data, want)
	}
	rc := a.reqCtx(r)
	now := a.Today(r)
	p.User, p.Lang, p.Version, p.Assets = rc.user, rc.printer.Lang, a.Version, assetVersion
	if p.Tabs = a.tabs; p.Full {
		p.Tabs, p.User.Theme = nil, "dark"
	}
	p.Today, p.URL = fuzzy.DayOf(now), r.URL
	if r.Method == http.MethodGet {
		p.Toast, p.TZ = a.takeToast(w, r), now.Location().String()
		if status == http.StatusOK {
			p.At = p.Tab
		}
	}
	if p.Form == nil && r.Method == http.MethodPost {
		p.Form = r.PostForm
	}
	if a.Push != nil {
		var err error
		if p.Push, err = a.Push.PublicKey(r.Context()); err != nil {
			return err
		}
	}
	var buf bytes.Buffer
	if err := a.pages[p.Lang][name].ExecuteTemplate(&buf, "layout", p); err != nil {
		return fmt.Errorf("render %s: %w", name, err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Going back to a page must show what was changed since.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
	return nil
}

// errorPage is a page with nothing else to show: its picture, one
// sentence and the way on.
type errorPage struct {
	Art    string // static/art/ART.svg
	Text   string // a message ID
	URL    string // "" is the page's own address
	Action string // a message ID
}

func (a *App) writeError(w http.ResponseWriter, r *http.Request, status int, e errorPage) error {
	return a.writePage(w, r, status, "error", &Page{Data: e})
}

// statusClientClosed is what the request log shows for a client that
// left before its answer (nginx's 499).
const statusClientClosed = 499

// serverError logs the cause and shows the 500 page, which offers the
// same page again when asking twice is safe. Rendering a page is what
// may have failed, so when this one fails too, or the response is
// already under way, the answer is plain text. A client that went away
// isn't an error: nobody is waiting for the page.
func (a *App) serverError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
		a.Log.Debug("request abandoned", "method", r.Method, "path", r.URL.Path, "err", err)
		w.WriteHeader(statusClientClosed)
		return
	}
	a.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	e := errorPage{Art: "error", Text: "error.server", URL: "/", Action: "nav.home"}
	if again := r.URL.RequestURI(); r.Method == http.MethodGet && localPath(again) {
		e.URL, e.Action = again, "action.retry"
	}
	if started(w) || a.writeError(w, r, http.StatusInternalServerError, e) != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
	}
}

// started reports whether the response is already under way.
func started(w http.ResponseWriter) bool {
	for {
		switch v := w.(type) {
		case *statusRecorder:
			return v.status != 0
		case *compressWriter:
			if v.status != 0 {
				return true
			}
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = u.Unwrap()
	}
}

// messageData is a page that says one thing and leads back.
type messageData struct {
	Text string
	Back string
}

// Fail answers a handler's error: 404 for anything missing, 409 for a
// change overtaken by another, 422 saying why for anything refused, 500
// otherwise. The page leads back to the form's back, else home.
func (a *App) Fail(w http.ResponseWriter, r *http.Request, err error) {
	var v *house.ValidationError
	status, text := http.StatusConflict, ""
	switch p := a.Printer(r); {
	case errors.Is(err, house.ErrNotFound):
		a.NotFound(w, r)
		return
	case errors.Is(err, house.ErrChanged):
		text = p.T("error.changed")
	case errors.Is(err, house.ErrUndone):
		text = p.T("error.undone")
	case errors.Is(err, house.ErrForgotten):
		text = p.T("error.forgotten")
	case errors.As(err, &v):
		status, text = http.StatusUnprocessableEntity, p.T(v.Msg, v.Args...)
	default:
		a.serverError(w, r, err)
		return
	}
	d := messageData{Text: text, Back: "/"}
	if b := r.PostFormValue("back"); localPath(b) {
		d.Back = b
	}
	a.Render(w, r, status, "message", &Page{Data: d})
}

// NotFound answers 404.
func (a *App) NotFound(w http.ResponseWriter, r *http.Request) {
	if err := a.writeError(w, r, http.StatusNotFound, errorPage{Art: "not-found", Text: "error.not_found", URL: "/", Action: "nav.home"}); err != nil {
		a.serverError(w, r, err)
	}
}

// FormError shows a form's page again with why it was refused, or fails.
func (a *App) FormError(w http.ResponseWriter, r *http.Request, err error, name string, p *Page) {
	var v *house.ValidationError
	if !errors.As(err, &v) {
		a.Fail(w, r, err)
		return
	}
	p.Error, p.Field = a.Printer(r).T(v.Msg, v.Args...), v.Field
	a.Render(w, r, http.StatusUnprocessableEntity, name, p)
}
