package web

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
)

// A toast says what a tap just did, with the way back. The handler sets
// it before redirecting and the next page shows it once: app.js floats
// it above the tab bar for a few seconds; without JavaScript it's a
// notice at the top of the page.
type toast struct {
	Text   string
	Action int64  // what Undo undoes
	Thing  string // what ran out, to put on To; "": nothing did
	To     Link
}

const toastCookie = "toast"

// Toast has the next page say what the action id did, with its Undo.
// House.Do gives 0 for an action that changed nothing: no toast.
func (a *App) Toast(w http.ResponseWriter, id int64, kind, subject string) {
	if id == 0 {
		return
	}
	v := url.Values{"a": {strconv.FormatInt(id, 10)}, "k": {kind}, "s": {clip(subject, 200)}}
	http.SetCookie(w, &http.Cookie{Name: toastCookie, Value: base64.RawURLEncoding.EncodeToString([]byte(v.Encode())),
		Path: "/", MaxAge: 60, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

// Did is Toast for whoever has only the action's ID. Of one undone since,
// as when its form is sent again, it says that instead.
func (a *App) Did(w http.ResponseWriter, r *http.Request, id int64) {
	if id == 0 { // it changed nothing
		return
	}
	act, err := a.House.Action(r.Context(), id)
	if err == nil && act.UndoneBy != 0 {
		id = act.UndoneBy
		act, err = a.House.Action(r.Context(), id)
	}
	if err == nil {
		a.Toast(w, id, act.Kind, act.Subject)
	}
}

// clip shortens s to n runes, so that a long title still fits the cookie.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// takeToast reads the toast left for this page and clears it. Only a
// page load takes it, or app.js when it asks for it, as it does after a
// tick: any other page it fetches (a redraw, one to have at hand) leaves it.
func (a *App) takeToast(w http.ResponseWriter, r *http.Request) *toast {
	c, err := r.Cookie(toastCookie)
	if err != nil {
		return nil
	}
	if m := r.Header.Get("Sec-Fetch-Mode"); (m == "cors" || m == "same-origin") && r.Header.Get("Niuet-Toast") == "" {
		return nil
	}
	http.SetCookie(w, &http.Cookie{Name: toastCookie, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return nil
	}
	v, err := url.ParseQuery(string(raw))
	if err != nil {
		return nil
	}
	id, _ := strconv.ParseInt(v.Get("a"), 10, 64)
	text := a.describe(a.Printer(r), v.Get("k"), v.Get("s"))
	if id < 1 || text == "" {
		return nil
	}
	t := &toast{Text: text, Action: id}
	if slices.Contains(a.runsOut, v.Get("k")) {
		if err := a.offer(r.Context(), t); err != nil {
			a.Log.Error("where the shopping goes", "err", err) // the toast does without
		}
	}
	return t
}

// offer has t offer to put what ran out on a list, by its whole name: the
// cookie may have it clipped.
func (a *App) offer(ctx context.Context, t *toast) error {
	act, err := a.House.Action(ctx, t.Action)
	if err != nil {
		return err
	}
	s, err := a.Shopping(ctx)
	if err == nil && s.To.URL != "" && s.On(act.Subject).URL == "" {
		t.Thing, t.To = act.Subject, s.To
	}
	return err
}

// describe says what an action of kind did to subject; "" for a kind no
// section has.
func (a *App) describe(p *i18n.Printer, kind, subject string) string {
	was, redo := house.Undone(kind)
	if was == "" {
		was = kind
	}
	if !a.kinds[was] {
		return ""
	}
	text := p.T("act."+was, subject)
	switch {
	case redo:
		return p.T("history.redid", text)
	case was != kind:
		return p.T("history.undid", text)
	}
	return text
}
