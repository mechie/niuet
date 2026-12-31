package web

import (
	"context"
	_ "embed" // sw.js
	"encoding/json"
	"net/http"

	"github.com/mechie/niuet/internal/house"
)

// manifest makes the app installable. The name is Niuet in every locale.
func (a *App) manifest(w http.ResponseWriter, r *http.Request) {
	p := a.Printer(r)
	icon := func(src, size, purpose string) map[string]string {
		return map[string]string{"src": src, "sizes": size, "type": "image/png", "purpose": purpose}
	}
	m := map[string]any{
		"name":             "Niuet",
		"short_name":       "Niuet",
		"description":      p.T("app.description"),
		"lang":             p.Lang,
		"start_url":        "/",
		"scope":            "/",
		"display":          "standalone",
		"background_color": "#f6f1e9",
		"theme_color":      "#17646a",
		"icons": []map[string]string{
			icon("/static/icon-192.png", "192x192", "any"),
			icon("/static/icon-512.png", "512x512", "any"),
			icon("/static/icon-maskable-512.png", "512x512", "maskable"),
			icon("/static/icon-mono-512.png", "512x512", "monochrome"),
		},
	}
	if a.share != "" { // Android offers the app when a photo is shared; iPhones don't
		m["share_target"] = map[string]any{
			"action": a.share, "method": http.MethodPost, "enctype": "multipart/form-data",
			"params": map[string]any{"files": []map[string]any{{"name": "photos", "accept": []string{"image/jpeg", "image/png", "image/webp"}}}},
		}
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(m)
}

// serviceWorker keeps the app shell for starting offline and shows the
// offline page when a navigation fails. The cache name carries the static
// files' hash and the app's version, which the offline page's texts change
// with: a new one replaces the shell. It's fetched past the
// browser's own cache, which keeps static files for a day, or some of an
// older version would stay in the new one's shell. Pages must be fresh, so
// the only ones it keeps are those sections say are for reading without
// signal (Section.Kept), each as it was last seen: it shows that when the
// network fails, or hasn't answered in a few seconds. A page that keeps
// itself up to date asks for itself with the header Niuet-Open, which
// makes it the one its section's tab opens; the answer's Niuet-Page says
// which page that is, so that it goes when the page is gone. A page may also
// name others to read ahead (data-ahead in app.js), which are kept for hours:
// a swap to one shows its copy, and opening one without signal does.
// It also shows the notifications that come (internal/push), and opens what
// they're about.
func (a *App) serviceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	v := "?v=" + assetVersion
	w.Write([]byte("\"use strict\";\nconst APP = "))
	json.NewEncoder(w).Encode(map[string]any{
		"cache": a.shell(),
		"shell": []string{
			"/static/app.css" + v, "/static/app.js" + v, "/static/waiting.js" + v, "/static/fonts/figtree-latin.woff2",
			"/static/favicon.svg", "/static/art/asleep.svg", "/static/art/nest.svg", "/static/art/all-done.svg",
		},
		"kept":     a.kept, // tabs' paths, and what the pages to keep match
		"share":    a.share,
		"patience": 3000, // in milliseconds, for a page with a copy; without one, three times that
	})
	w.Write([]byte(serviceWorkerJS))
}

//go:embed sw.js
var serviceWorkerJS string

// shell is the name of the cache with the app shell of this version.
func (a *App) shell() string { return "niuet-" + assetVersion + "-" + a.Version }

// offline is the page the service worker caches and shows to whoever
// uses the browser later, so it says nothing of who is asking beyond how
// it looks. It stands in for the page that was asked for, at its address,
// so an empty one tries that again.
func (a *App) offline(w http.ResponseWriter, r *http.Request) {
	rc := *a.reqCtx(r)
	rc.user = house.User{Theme: rc.user.Theme}
	r = r.WithContext(context.WithValue(r.Context(), reqKey{}, &rc))
	w.Header().Set("Niuet-Shell", a.shell())
	e := errorPage{Art: "asleep", Text: "offline.title", URL: "", Action: "action.retry"}
	if err := a.writeError(w, r, http.StatusOK, e); err != nil {
		a.serverError(w, r, err)
	}
}
