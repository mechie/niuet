package web

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/mechie/butaca/kit/oauth"

	"github.com/mechie/niuet/internal/fuzzy"
)

// OAuthApp names Niuet to assistants, and in the tokens and scopes they
// hold: changing the scopes' noun would end every connection.
var OAuthApp = oauth.App{Name: "Niuet", Prefix: "niuet", Noun: "household"}

// consentData asks whether to let an assistant in, and to do what.
type consentData struct {
	Request *oauth.AuthRequest
	Undo    int // for how many days what it does can be undone; 0: always
}

// authorize is the OAuth consent page (GET shows it, POST answers it).
// It lives here, on the tailnet, so whoever consents is a login the app
// allows, like on any page. The POST passes the cross-origin protection
// like every form: it comes from this page.
func (a *App) authorize(w http.ResponseWriter, r *http.Request) {
	if a.OAuth == nil {
		a.NotFound(w, r)
		return
	}
	v := r.URL.Query()
	if r.Method == http.MethodPost {
		v = r.PostForm
	}
	user := a.User(r).ID
	req, err := a.OAuth.CheckAuthorize(r.Context(), v)
	if req != nil {
		// Browsers hold the redirect that answers the form to
		// form-action too.
		if o := req.RedirectOrigin(); o != "" {
			// A policy can't name an IPv6 address: browsers ignore one.
			if strings.HasPrefix(o, "http://[") {
				o = "http:"
			}
			w.Header().Set("Content-Security-Policy", policy(" "+o))
		}
	}
	var refused *oauth.AuthError
	if errors.As(err, &refused) {
		if refused.Redirect {
			// #nosec G710 -- a redirect URI CheckAuthorize found registered and allowed
			http.Redirect(w, r, a.OAuth.ErrorRedirect(req, refused), http.StatusSeeOther)
			return
		}
		a.connectMessage(w, r, http.StatusBadRequest, "connect.bad_request")
		return
	}
	if err != nil {
		a.Fail(w, r, err)
		return
	}
	done, err := a.answered(w, r, req)
	if err != nil {
		a.Fail(w, r, err)
		return
	}
	if done {
		return
	}
	// Only a POST answers: the GET route also takes HEAD, which must not
	// decide anything.
	if r.Method != http.MethodPost && req.Started == "" {
		// The assistant's link: from now on the page knows its age.
		SeeOther(w, r, a.OAuth.StartedURL(r.URL.Path, req))
		return
	}
	if a.OAuth.Expired(req) {
		a.connectMessage(w, r, http.StatusOK, "connect.expired")
		return
	}
	if r.Method != http.MethodPost {
		a.Render(w, r, http.StatusOK, "consent", &Page{Title: a.Printer(r).T("connect.title", req.Client.Name), Data: consentData{Request: req, Undo: a.UndoDays}})
		return
	}
	to := a.OAuth.ErrorRedirect(req, oauth.Denied)
	if r.PostForm.Get("decision") == "allow" {
		// It lasts until it's disconnected in Settings.
		to, err = a.OAuth.IssueCode(r.Context(), user, req, oauth.Forever, r.PostForm.Get("access") == "write")
	} else {
		err = a.OAuth.Decline(r.Context(), user, req)
	}
	if errors.Is(err, oauth.ErrAnswered) {
		// Answered since the check above, in another tab, or by someone
		// else with the same link, whose answer it then is.
		done, err := a.answered(w, r, req)
		if err != nil {
			a.Fail(w, r, err)
		} else if !done {
			a.connectMessage(w, r, http.StatusBadRequest, "connect.bad_request")
		}
		return
	}
	if err != nil {
		a.Fail(w, r, err)
		return
	}
	// #nosec G710 -- the assistant's redirect URI, as above
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// answered shows a consent page gone back to, or sent again, that it was
// answered, and reports whether it was, by this person. The assistant
// already has its code, or its no, and a second answer can't change that.
func (a *App) answered(w http.ResponseWriter, r *http.Request, req *oauth.AuthRequest) (bool, error) {
	answer, err := a.OAuth.Answered(r.Context(), a.User(r).ID, req)
	if err != nil || answer == oauth.Unanswered {
		return false, err
	}
	msg := "connect.already_allowed"
	if answer == oauth.Declined {
		msg = "connect.already_denied"
	}
	a.connectMessage(w, r, http.StatusOK, msg)
	return true, nil
}

func (a *App) connectMessage(w http.ResponseWriter, r *http.Request, status int, msg string) {
	a.Render(w, r, status, "message", &Page{Data: messageData{Text: a.Printer(r).T(msg), Back: "/settings"}})
}

// connections is what Settings shows of someone's assistants: the
// address to connect to and the ones connected. With connecting off
// there's no address, and what was connected before is still theirs to
// disconnect.
type connections struct {
	URL  string // "": connecting is off
	List []connection
}

type connection struct {
	ID    int64
	Name  string
	Since fuzzy.Date
	Used  fuzzy.Date // zero: never
	Write bool
}

func (a *App) connections(r *http.Request) (*connections, error) {
	grants, err := a.grants.List(r.Context(), a.User(r).ID)
	if err != nil {
		return nil, err
	}
	c, loc := &connections{}, a.Today(r).Location()
	if a.OAuth != nil {
		c.URL = a.OAuth.Resource()
	}
	for _, g := range grants {
		if g.Ended() {
			continue
		}
		it := connection{ID: g.ID, Name: g.Name, Since: fuzzy.DayOf(g.CreatedAt.In(loc)), Write: g.Write}
		if !g.UsedAt.IsZero() {
			it.Used = fuzzy.DayOf(g.UsedAt.In(loc))
		}
		c.List = append(c.List, it)
	}
	if c.URL == "" && len(c.List) == 0 {
		return nil, nil
	}
	return c, nil
}

// disconnect ends one of the person's connections. What it did stays, in
// the history too.
func (a *App) disconnect(w http.ResponseWriter, r *http.Request) {
	id, ok := PathID(r, "id")
	if !ok {
		a.NotFound(w, r)
		return
	}
	err := a.grants.Revoke(r.Context(), a.User(r).ID, id)
	if errors.Is(err, oauth.ErrNotFound) {
		a.NotFound(w, r)
		return
	}
	if err != nil {
		a.Fail(w, r, err)
		return
	}
	SeeOther(w, r, "/settings#claude")
}

// PruneConnections forgets expired tokens and codes, and assistants that
// introduced themselves and never connected.
func (a *App) PruneConnections(ctx context.Context) error {
	_, err := oauth.Prune(ctx, a.House.DB, a.now())
	return err
}
