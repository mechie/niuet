package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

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
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	json.NewEncoder(w).Encode(m)
}

// serviceWorker keeps the app shell for starting offline and shows the
// offline page when a navigation fails. Pages themselves are never cached:
// they must be fresh. The cache name carries the static files' hash and
// the app's version, which the offline page's texts change with: a new one
// replaces the shell. It's fetched past the browser's own
// cache, which keeps static files for a day: some of an older version
// would stay in the new one's shell.
func (a *App) serviceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	v, cache := strconv.Quote(assetVersion), strconv.Quote(a.shell())
	w.Write([]byte(`"use strict";
const CACHE = ` + cache + `;
const SHELL = ["/static/app.css?v=" + ` + v + `, "/static/app.js?v=" + ` + v + `, "/static/fonts/figtree-latin.woff2",
  "/static/favicon.svg", "/static/art/asleep.svg"];

// keepOffline keeps the page for no signal, but none of another version,
// which asks for files that this one doesn't have.
async function keepOffline() {
  const res = await fetch("/offline", { cache: "reload" });
  if (!res.ok || res.headers.get("Niuet-Shell") !== CACHE) throw new Error("/offline: " + res.status + ", not of " + CACHE);
  await (await caches.open(CACHE)).put("/offline", res);
}

// Without all of it the worker isn't installed, and the browser tries again.
self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL.map((u) => new Request(u, { cache: "reload" })))).then(keepOffline).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (e) => {
  e.waitUntil(caches.keys()
    .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
    .then(() => self.clients.claim()));
});

self.addEventListener("fetch", (e) => {
  const req = e.request;
  if (req.method !== "GET") return;
  if (req.mode === "navigate") {
    e.respondWith(fetch(req).then((res) => {
      // Saving the settings ends here: the page for no signal looks and
      // reads as they say.
      if (new URL(req.url).pathname === "/settings") e.waitUntil(keepOffline().catch(() => {}));
      return res;
    }, () => caches.match("/offline")));
    return;
  }
  if (new URL(req.url).pathname.startsWith("/static/")) {
    e.respondWith(caches.match(req).then((hit) => hit || fetch(req)));
  }
});
`))
}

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
