package web

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
)

// reqContext is what withUser puts in the request context.
type reqContext struct {
	user    house.User
	printer *i18n.Printer
}

type reqKey struct{}

func (a *App) reqCtx(r *http.Request) *reqContext {
	if rc, ok := r.Context().Value(reqKey{}).(*reqContext); ok {
		return rc
	}
	return &reqContext{printer: a.messages.For(i18n.Default)}
}

// withUser loads (or creates) the person asking and picks the locale:
// their setting, else the browser's, else the default. It also parses
// POST forms, so handlers can read r.PostForm.
func (a *App) withUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := IdentityFrom(r.Context())
		u, err := a.House.EnsureUser(r.Context(), id.Login, id.Name)
		if err != nil {
			a.serverError(w, r, err)
			return
		}
		lang := u.Locale
		if lang == "" {
			lang = i18n.Match(r.Header.Get("Accept-Language"))
		}
		r = r.WithContext(context.WithValue(r.Context(), reqKey{}, &reqContext{user: u, printer: a.messages.For(lang)}))
		if r.Method == http.MethodPost {
			err := a.parseForm(w, r)
			if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
				a.Render(w, r, http.StatusRequestEntityTooLarge, "message", &Page{Data: messageData{Text: a.Printer(r).T("error.too_large"), Back: "/"}})
				return
			}
			if err != nil {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			if r.MultipartForm != nil {
				defer r.MultipartForm.RemoveAll()
			}
		}
		next.ServeHTTP(w, r)
	})
}

// The most a form can hold: text, or photos, with a phone's own size for a
// few of them (app.js makes them smaller before it sends them), or for all
// that a form takes when it's the phone that shares them.
const (
	mostText   = 1 << 20
	mostSent   = 32 << 20
	mostShared = 150 << 20
)

// parseForm reads a POST form into r.PostForm. One with files goes to a
// temporary file, and has longer to arrive than the server gives the rest.
func (a *App) parseForm(w http.ResponseWriter, r *http.Request) error {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt == "multipart/form-data" {
		most := int64(mostSent)
		if r.URL.Path == a.share {
			most = mostShared
		}
		r.Body = http.MaxBytesReader(w, r.Body, most)
		c, now := http.NewResponseController(w), time.Now()
		_ = c.SetReadDeadline(now.Add(5 * time.Minute)) // at worst it's cut short
		_ = c.SetWriteDeadline(now.Add(6 * time.Minute))
		return r.ParseMultipartForm(1 << 20) // #nosec G120 -- the body is capped just above
	}
	r.Body = http.MaxBytesReader(w, r.Body, mostText)
	return r.ParseForm()
}

// User is the person asking.
func (a *App) User(r *http.Request) house.User { return a.reqCtx(r).user }

// By is the person asking, as someone acting in the app.
func (a *App) By(r *http.Request) house.By { return house.By{User: a.User(r).ID} }

// Printer writes in the language of the person asking.
func (a *App) Printer(r *http.Request) *i18n.Printer { return a.reqCtx(r).printer }

// FormPrinter writes in the language that the form sent says it's in, in
// its field lang: theirs may have changed since it was opened.
func (a *App) FormPrinter(r *http.Request) *i18n.Printer {
	if lang := r.PostForm.Get("lang"); i18n.Supported(lang) {
		return a.messages.For(lang)
	}
	return a.Printer(r)
}

// tzCookie holds the device's IANA time zone, written by app.js.
const tzCookie = "tz"

// clientZone returns the time zone the browser reported, or nil.
func clientZone(r *http.Request) *time.Location {
	c, err := r.Cookie(tzCookie)
	if err != nil || c.Value == "" || len(c.Value) > 64 {
		return nil
	}
	name, err := url.QueryUnescape(c.Value)
	if err != nil {
		return nil
	}
	// LoadLocation refuses paths, so a cookie can't name a file.
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return loc
}

// Today is the current time where the person is: in the time zone their
// device reported (app.js keeps it current, so it follows them when they
// travel), else in the server's.
func (a *App) Today(r *http.Request) time.Time {
	if loc := clientZone(r); loc != nil {
		return a.now().In(loc)
	}
	return a.now()
}

// PathID reads a row's ID from the path.
func PathID(r *http.Request, name string) (int64, bool) {
	n, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return n, err == nil && n > 0
}

// goHeader marks a form app.js sent itself, and in the answer says which
// page comes next: app.js goes there without leaving the form behind in
// the browser's history.
const goHeader = "Niuet-Go"

// Redirect sends the browser on after a POST. back, if a local path from
// the form, wins over def.
func Redirect(w http.ResponseWriter, r *http.Request, def string) {
	to := def
	if b := r.PostFormValue("back"); localPath(b) {
		to = b
	}
	SeeOther(w, r, to)
}

// SeeOther redirects to a page on this site, or else to the home page.
// Every redirect goes through here, so a target built from a request
// can't leave the site; gosec's G710 flags any that doesn't.
func SeeOther(w http.ResponseWriter, r *http.Request, to string) {
	if !localPath(to) {
		to = "/"
	}
	if r.Method == http.MethodPost && r.Header.Get(goHeader) != "" {
		w.Header().Set(goHeader, ascii(to))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther) // #nosec G710 -- localPath checked to
}

// ascii escapes what isn't ASCII in an address, as http.Redirect does:
// scripts read a header's bytes as Latin-1.
func ascii(to string) string {
	var b strings.Builder
	for _, c := range []byte(to) {
		if c < utf8.RuneSelf {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02x", c)
		}
	}
	return b.String()
}

// localPath says whether a redirect to p stays on this site. Browsers read
// a backslash as a slash and drop tabs and newlines, so "/\evil.example"
// and "/\t/evil.example" leave it like "//evil.example". http.Redirect
// cleans dot segments across the fragment too, so either can come from
// anywhere in p: "/a/../\evil.example", "/#\t/../\t/evil.example". The
// second prefix is one of those, named because CodeQL looks for it.
func localPath(p string) bool {
	_, err := url.Parse(p)
	return err == nil && strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.HasPrefix(p, `/\`) &&
		!strings.ContainsFunc(p, func(r rune) bool { return r == '\\' || unicode.IsControl(r) })
}
