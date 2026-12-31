// The service worker. pwa.go says what it does and puts before this what
// APP is. It's tested by itself (e2e/unit_test.go).
const PAGES = "niuet-pages";
const KEPT = APP.kept.map(([tab, path]) => [tab, new RegExp(path)]);

// Without all of it the worker isn't installed, and the browser tries again.
self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(APP.cache).then((c) => c.addAll(APP.shell.map((u) => new Request(u, { cache: "reload" })))).then(offlineAgain).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (e) => {
  e.waitUntil(caches.keys()
    .then((keys) => Promise.all(keys.filter((k) => k !== APP.cache && k !== PAGES).map((k) => caches.delete(k))))
    .then(() => self.clients.claim()));
});

// Requests in the order they were made, the last that changed something,
// by page the one whose answer is kept, and by page the last that said it's
// gone.
let line = 0, wrote = 0;
const from = new Map(), gone = new Map();

self.addEventListener("fetch", (e) => {
  const req = e.request, place = ++line, path = new URL(req.url).pathname;
  if (req.method !== "GET") {
    wrote = place;
    // Photos shared to the app come from outside it, where there's no page
    // to say that they couldn't be sent.
    if (req.mode === "navigate" && path === APP.share) e.respondWith(fetch(req).catch(() => caches.match("/offline")));
    return;
  }
  const kept = KEPT.find(([, re]) => re.test(path));
  if (kept) {
    e.respondWith(keep(e, path, kept[0], place));
    return;
  }
  if (req.mode === "navigate") {
    e.respondWith(fetch(req).then((res) => {
      // Saving the settings ends here: the page for no signal looks and
      // reads as they say.
      if (path === "/settings") {
        e.waitUntil(offlineAgain().catch(() => {}));
      }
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

// keep answers with the page at path, whose copy it keeps, and opened
// without an answer worth having soon, with the copy there is. An answer
// that has begun is waited for: the pages are small and sent whole.
async function keep(e, path, tab, place) {
  const req = e.request, open = req.mode === "navigate";
  let saved;
  const now = fetch(req).then((res) => {
    // Keeping it is a favour for later: it can't cost the answer.
    saved = save(res.clone(), path, tab, place, open || req.headers.get("Niuet-Open")).catch(() => {});
    return res;
  });
  e.waitUntil(now.then(() => saved, () => {}));
  if (!open) return now;
  const was = await caches.open(PAGES).then((c) => c.match(path)).catch(() => {});
  const instead = was || await caches.match("/offline").catch(() => {});
  if (!instead) return now;
  const late = new Promise((done) => setTimeout(done, was ? APP.patience : 3 * APP.patience, instead));
  return Promise.race([now.then((res) => (was && res.status >= 500 ? was : res), () => instead), late]);
}

// offlineAgain keeps the page for no signal as it is now, unless it's of a
// newer version, which asks for files that this one doesn't keep.
async function offlineAgain() {
  const res = await fetch("/offline", { cache: "reload" });
  if (!res.ok || res.headers.get("Niuet-Shell") !== APP.cache) throw new Error("/offline: " + res.status + ", not of " + APP.cache);
  await (await caches.open(APP.cache)).put("/offline", res);
}

// save keeps the answer to the request at place, unless what's there is
// from a later one, or something has been changed since it was asked for.
// They're kept one after another: of two at once, the first could end last.
let saving = Promise.resolve();
async function save(res, path, tab, place, open) {
  const body = await res.blob();
  const mine = saving.then(() => store(res, body, path, tab, place, open));
  saving = mine.catch(() => {});
  return mine;
}

async function store(res, body, path, tab, place, open) {
  const pages = await caches.open(PAGES);
  const on = await pages.match(tab);
  const shown = on && on.headers.get("Niuet-Page"); // the page the tab opens
  const put = (key) => {
    // An answer from before its page was gone doesn't bring it back, under
    // either address.
    if (place < (gone.get(res.headers.get("Niuet-Page") || path) || 0)) return;
    if (place < wrote || place < (from.get(key) || 0)) return;
    // Nor does one from before the page's own copy take the tab.
    if (key === tab && place < (from.get(res.headers.get("Niuet-Page") || path) || 0)) return;
    from.set(key, place);
    return pages.put(key, new Response(body, { status: res.status, headers: res.headers }));
  };
  if (res.ok) {
    await put(path);
    const at = res.headers.get("Niuet-Page"); // the tab's shows this one
    if (at && at !== path) await put(at);
    if (open || shown === path) await put(tab);
  } else if (res.status === 404 && place >= (from.get(path) || 0)) {
    from.set(path, place);
    gone.set(path, place);
    await pages.delete(path);
    if (shown === path) {
      from.set(tab, Math.max(place, from.get(tab) || 0));
      await pages.delete(tab);
    }
  }
}
