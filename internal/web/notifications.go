package web

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/push"
	"github.com/mechie/niuet/internal/words"
)

// tellFor is how long a notice that can't be sent is worth sending late.
const tellFor = 12 * time.Hour

// Due has every section do what it's time for, and tell people.
func (a *App) Due(ctx context.Context) {
	for _, s := range a.Sections {
		if s.Due == nil {
			continue
		}
		if err := s.Due(ctx, a.House, a.tell); err != nil && ctx.Err() == nil {
			a.Log.Error("what's due", "section", s.Name, "err", err)
		}
	}
}

// tell is the sections' Tell. Whoever isn't let in any more isn't told.
func (a *App) tell(ctx context.Context, tx *sql.Tx, user int64, say func(*i18n.Printer) Notice) error {
	if a.Push == nil {
		return nil
	}
	devices, err := push.Devices(ctx, tx, user)
	if err != nil {
		return err
	}
	now := a.now()
	for _, d := range devices {
		var login, locale string
		if err := tx.QueryRowContext(ctx, `SELECT auth_subject, coalesce(locale, '') FROM users WHERE id = ?`, d.User).Scan(&login, &locale); err != nil {
			return err
		}
		if !allows(a.AllowedLogins, login) {
			continue
		}
		if locale == "" {
			locale = d.Lang
		}
		n := say(a.messages.For(locale))
		if err := push.Queue(ctx, tx, d.ID, push.Message{Tag: n.Tag, Title: n.Title, Body: n.Body, Path: n.Path, At: now, Until: now.Add(tellFor)}); err != nil {
			return err
		}
	}
	return nil
}

// A device is one of the person's that gets notifications.
type device struct {
	ID    int64
	Kind  string
	Since fuzzy.Date
}

func (a *App) devices(r *http.Request) ([]device, error) {
	all, err := push.Devices(r.Context(), a.House.DB, a.User(r).ID)
	out := make([]device, len(all))
	for i, d := range all {
		out[i] = device{d.ID, d.Kind, fuzzy.DayOf(d.Added.In(a.Today(r).Location()))}
	}
	return out, err
}

// deviceSave has the browser that asks get notifications, or if it says
// what its address was, that one go on getting them: 404 says it was
// turned off. Only app.js asks.
func (a *App) deviceSave(w http.ResponseWriter, r *http.Request) {
	if a.Push == nil {
		a.NotFound(w, r)
		return
	}
	f, p := r.PostForm, a.Printer(r)
	d := push.Device{
		User: a.User(r).ID, Endpoint: f.Get("endpoint"), P256dh: f.Get("p256dh"), Auth: f.Get("auth"), Origin: f.Get("origin"),
		Lang: p.Lang, Kind: push.Kind(r.UserAgent()),
	}
	if f.Get("kind") == "ipad" { // whose browser says it's a Mac's
		d.Kind = "ipad"
	}
	var err error
	if was := f.Get("was"); was != "" {
		err = a.Push.Renew(r.Context(), was, d)
	} else {
		err = a.welcome(r.Context(), p, d)
	}
	a.answer(w, err)
}

// answer is app.js's, to what it sent about notifications.
func (a *App) answer(w http.ResponseWriter, err error) {
	var v *house.ValidationError
	switch {
	case errors.Is(err, house.ErrNotFound):
		http.Error(w, "turned off", http.StatusNotFound)
	case errors.As(err, &v):
		http.Error(w, v.Field, http.StatusUnprocessableEntity)
	case err != nil:
		a.Log.Error("notifications", "err", err)
		http.Error(w, "", http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

const (
	// longestTimer is more than any time in a step.
	longestTimer = 24 * time.Hour
	// A timer that ends in sight rings there, and calls its notification
	// off within grace.
	grace = 3 * time.Second
	// timerFor is how late one is still worth knowing.
	timerFor = 30 * time.Minute
)

// notify has a notification go to the device that asks, for when a timer
// of its own ends and nobody is looking, or with "off" not go after all.
// It may have waited for signal to be sent (waiting.js).
func (a *App) notify(w http.ResponseWriter, r *http.Request) {
	if a.Push == nil {
		a.NotFound(w, r)
		return
	}
	f, tag := r.PostForm, r.PathValue("tag")
	in, err := strconv.Atoi(f.Get("in"))
	ago, _ := strconv.Atoi(f.Get("ago"))
	title, path := words.Line(f.Get("title")), f.Get("path")
	switch {
	case f.Get("off") != "":
		err = a.Push.CallOff(r.Context(), a.User(r).ID, tag)
	case err != nil || in <= 0 || in > int(longestTimer/time.Second) || ago < 0:
		err = house.Invalid("in", "error.choice")
	case title == "":
		err = house.Invalid("title", "error.choice")
	case !strings.HasPrefix(tag, "timer-") || len(tag) > 100:
		err = house.Invalid("tag", "error.choice")
	case !localPath(path):
		err = house.Invalid("path", "error.choice")
	default:
		at := a.now().Add(time.Duration(in-min(ago, int(longestTimer/time.Second)))*time.Second + grace)
		err = a.Push.Later(r.Context(), a.User(r).ID, f.Get("endpoint"), push.Message{
			Tag: tag, Title: title, Body: a.Printer(r).T("timer.done"), Path: path, At: at, Until: at.Add(timerFor),
		})
	}
	if err != nil {
		a.answer(w, err)
		return
	}
	SeeOther(w, r, path)
}

// welcome adds a device, and sends it the first one, which shows that they
// arrive.
func (a *App) welcome(ctx context.Context, p *i18n.Printer, d push.Device) error {
	now := a.now()
	_, _, err := a.Push.Add(ctx, d, push.Message{
		Tag: "welcome", Title: p.T("push.welcome"), Body: p.T("push.welcome_why"), Path: "/settings#notifications", At: now, Until: now.Add(time.Hour),
	})
	return err
}

// deviceOff has one of the person's devices get nothing more.
func (a *App) deviceOff(w http.ResponseWriter, r *http.Request) {
	id, _ := PathID(r, "id")
	if a.Push == nil {
		a.NotFound(w, r)
		return
	}
	if err := a.Push.Remove(r.Context(), a.User(r).ID, id); err != nil {
		a.Fail(w, r, err)
		return
	}
	SeeOther(w, r, "/settings#notifications")
}

// allows reports whether a login is one of those let in.
func allows(allowed []string, login string) bool {
	login = strings.ToLower(strings.TrimSpace(login))
	for _, l := range allowed {
		if login != "" && strings.ToLower(strings.TrimSpace(l)) == login {
			return true
		}
	}
	return false
}
