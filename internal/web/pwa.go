package web

import (
	"context"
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
// makes it the one its section's tab opens.
func (a *App) serviceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	v := "?v=" + assetVersion
	w.Write([]byte("\"use strict\";\nconst APP = "))
	json.NewEncoder(w).Encode(map[string]any{
		"cache": a.shell(),
		"shell": []string{
			"/static/app.css" + v, "/static/app.js" + v, "/static/fonts/figtree-latin.woff2",
			"/static/favicon.svg", "/static/art/asleep.svg",
		},
		"kept": a.kept, // tabs' paths, and what the pages to keep match
	})
	w.Write([]byte(serviceWorkerJS))
}

const serviceWorkerJS = `const PAGES = "niuet-pages";
const KEPT = APP.kept.map(([tab, path]) => [tab, new RegExp(path)]);

// keepOffline keeps the page for no signal, but none of another version,
// which asks for files that this one doesn't have.
async function keepOffline() {
  const res = await fetch("/offline", { cache: "reload" });
  if (!res.ok || res.headers.get("Niuet-Shell") !== APP.cache) throw new Error("/offline: " + res.status + ", not of " + APP.cache);
  await (await caches.open(APP.cache)).put("/offline", res);
}

// Without all of it the worker isn't installed, and the browser tries again.
self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(APP.cache).then((c) => c.addAll(APP.shell.map((u) => new Request(u, { cache: "reload" })))).then(keepOffline).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (e) => {
  e.waitUntil(caches.keys()
    .then((keys) => Promise.all(keys.filter((k) => k !== APP.cache && k !== PAGES).map((k) => caches.delete(k))))
    .then(() => self.clients.claim()));
});

self.addEventListener("fetch", (e) => {
  const req = e.request;
  if (req.method !== "GET") return;
  const path = new URL(req.url).pathname;
  const kept = KEPT.find(([, re]) => re.test(path));
  if (kept) {
    e.respondWith(keep(e, path, kept[0]));
    return;
  }
  if (req.mode === "navigate") {
    e.respondWith(fetch(req).then((res) => {
      // Saving the settings ends here: the page for no signal looks and
      // reads as they say.
      if (path === "/settings") e.waitUntil(keepOffline().catch(() => {}));
      return res;
    }, () => caches.match("/offline")));
    return;
  }
  if (path.startsWith("/static/")) {
    // A page kept from before an update asks for the files of its time.
    e.respondWith(caches.match(req).then((hit) => hit ||
      fetch(req).catch((err) => caches.match(req, { ignoreSearch: true }).then((old) => old || Promise.reject(err)))));
  }
});

async function keep(e, path, tab) {
  const req = e.request, open = req.mode === "navigate";
  const pages = await caches.open(PAGES);
  const now = fetch(req).then(async (res) => {
    if (res.ok) {
      await pages.put(path, res.clone());
      if (open || req.headers.get("Niuet-Open")) await pages.put(tab, res.clone());
    } else if (res.status === 404) {
      await pages.delete(path);
    }
    return res;
  });
  e.waitUntil(now.catch(() => {}));
  if (!open) return now;
  const was = await pages.match(path);
  if (!was) return now.catch(() => caches.match("/offline"));
  const late = new Promise((done) => setTimeout(done, 3000, was));
  return Promise.race([now.catch(() => was), late]);
}
`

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
