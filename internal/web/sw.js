// The service worker. pwa.go says what it does and puts before this what
// APP is. It's tested by itself (e2e/unit_test.go).
const PAGES = "niuet-pages";
const AHEAD = "niuet-ahead", HOURS = 12;
const KEPT = APP.kept.map(([tab, path]) => [tab, new RegExp(path)]);

// Without all of it the worker isn't installed, and the browser tries again.
self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(APP.cache).then((c) => c.addAll(APP.shell.map((u) => new Request(u, { cache: "reload" })))).then(offlineAgain).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (e) => {
  e.waitUntil(caches.keys()
    .then((keys) => Promise.all(keys.filter((k) => k !== APP.cache && k !== PAGES && k !== AHEAD).map((k) => caches.delete(k))))
    .then(() => self.clients.claim()));
});

// A page says which it will want next, for the recipe being cooked to go on
// without signal: {ahead: [their addresses], again: whether to read those
// there are again}. Or which a form it sent changed: {changed: [paths]},
// where it was sent to, which is seen here too, and where that led; it's
// told on the port it sends when no copy from before is left. Or, from the
// worker before this one, that it still waits: {takeOver: true}.
self.addEventListener("message", (e) => {
  if (e.origin !== location.origin || !e.data) return;
  if (e.data.takeOver) e.waitUntil(self.skipWaiting());
  if (e.data.changed) {
    e.data.changed.forEach((path) => changed.set(path, ++line));
    e.waitUntil(letGo(e.data.changed).catch(() => {}).then(() => e.ports[0]?.postMessage("gone")));
  }
  if (e.data.ahead) e.waitUntil(readAhead(e.data.ahead, e.data.again).catch(() => {}));
});

// A notification, as internal/push writes it. Safari takes back leave to
// show them from an app that's sent one and doesn't.
self.addEventListener("push", (e) => {
  const n = e.data.json().notification;
  e.waitUntil(self.registration.showNotification(n.title, {
    body: n.body, lang: n.lang, tag: n.tag, renotify: true, data: n.navigate,
    icon: "/static/icon-192.png", badge: "/static/icon-mono-512.png",
  }));
});

// It opens in the app if that's open somewhere.
self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const url = new URL(e.notification.data || "/", location);
  if (url.origin !== location.origin) return;
  e.waitUntil(self.clients.matchAll({ type: "window" }).then(async (all) => {
    for (const c of all) {
      try {
        await c.focus();
        return await c.navigate(url.href);
      } catch { /* another may */ }
    }
    return self.clients.openWindow(url.href);
  }));
});

// The browser may move this device to another address, with the app closed.
// The server may be starting again just then: it's told a few times.
self.addEventListener("pushsubscriptionchange", (e) => {
  const was = e.oldSubscription;
  if (!was) return; // app.js says so when it's next open
  e.waitUntil((async () => {
    const now = e.newSubscription || await self.registration.pushManager.subscribe(was.options);
    const { p256dh, auth } = now.toJSON().keys;
    for (const wait of [0, 5, 20, 60]) {
      await new Promise((done) => setTimeout(done, wait * 1000));
      const res = await fetch("/settings/devices", {
        method: "POST", body: new URLSearchParams({ endpoint: now.endpoint, p256dh, auth, origin: location.origin, was: was.endpoint }),
      }).catch(() => null);
      if (res && res.status < 500) return;
    }
  })());
});

// readAhead keeps the pages with these addresses, in place of others with
// the same paths once it has all of a path's (without signal for them, the
// others are what there is), and lets go of what was read too long ago to
// be wanted.
// Each says in itself that it's a copy, for it to show (.is-copy). Another
// may be asked for before this ends, as with a tap for each serving more: of
// the addresses with one path, the last asked for count.
const latest = new Map();
async function readAhead(addresses, again) {
  const want = addresses.map((a) => new URL(a, location)).filter((url) => url.origin === location.origin);
  for (const url of want) latest.set(url.pathname, new Set());
  for (const url of want) latest.get(url.pathname).add(url.href);
  const wanted = (url) => latest.get(url.pathname).has(url.href);
  const pages = await caches.open(AHEAD);
  const whole = async (path) => {
    for (const href of latest.get(path)) {
      const res = await pages.match(href);
      if (!res || old(res) || outdated(new URL(href))) return false;
    }
    return true;
  };
  await Promise.all(want.map(async (url) => {
    const was = !again && await pages.match(url.href);
    if (was && !old(was) && !outdated(url)) return;
    const place = ++line;
    const res = await fetch(url.href).catch(() => null);
    if (!res || !res.ok || res.redirected) return;
    const headers = new Headers(res.headers);
    headers.set("Niuet-Until", Date.now() + HOURS * 3600000);
    const copy = new Response((await res.text()).replace("<html", "<html data-is-copy"), { headers });
    await inTurn(async () => {
      if (wanted(url) && ![...changed].some(([path, at]) => at > place && under(path, url.pathname))) {
        await pages.put(url.href, copy);
        readAt.set(url.pathname + url.search, place);
      }
    });
  }).map((read) => read.catch(() => {}))); // one that's cut short doesn't stop the others
  for (const req of await pages.keys()) {
    const url = new URL(req.url);
    const mine = want.some((w) => w.href === url.href);
    await inTurn(async () => {
      const extra = () => latest.has(url.pathname) && !wanted(url);
      const replaced = extra() && await whole(url.pathname) && extra(); // it may be wanted since
      if (replaced || (!mine && old(await pages.match(req)))) await pages.delete(req);
    });
  }
}

// letGo deletes the copies that changes at these paths may show in. Until
// it has, which it may have to wait for or not be able to, they're outdated:
// owed has those changes and when they were, and readAt when each copy was
// asked for.
const owed = new Map(), readAt = new Map();
const outdated = (url) => [...owed].some(([paths, at]) =>
  at > (readAt.get(url.pathname + url.search) || 0) && paths.some((path) => under(path, url.pathname)));
function letGo(paths) {
  owed.set(paths, ++line);
  return inTurn(async () => {
    const pages = await caches.open(AHEAD);
    for (const req of await pages.keys()) {
      if (paths.some((path) => under(path, new URL(req.url).pathname))) await pages.delete(req);
    }
    owed.delete(paths);
  });
}

// inTurn does what looks at a copy and then writes or deletes it, one after
// another: what another put there meanwhile would go.
let turn = Promise.resolve();
function inTurn(f) {
  const mine = turn.then(f);
  turn = mine.catch(() => {});
  return mine;
}

const old = (res) => Boolean(res) && Number(res.headers.get("Niuet-Until")) < Date.now();

// under is whether a change at path may show in the page at another: the
// one it was made to and those it's under, or any if it's an undo or the
// settings, whose language they're in. An address may have a name after
// its number, or not ("/2-stew/edit", "/2/edit").
const under = (path, page) => path === "/settings" || path.startsWith("/history/") || bare(path).startsWith(bare(page));
const bare = (path) => path.replace(/\/(\d+)-[^/]*/g, "/$1") + "/";
const ahead = (req) => caches.open(AHEAD).then((c) => c.match(req.url)).then((res) => (old(res) || outdated(new URL(req.url)) ? undefined : res)).catch(() => {});

// Requests in the order they were made, the last that changed something,
// by address the last that changed something there, and by page the one
// whose answer is kept and the last that said it's gone.
let line = 0, wrote = 0;
const changed = new Map();
const from = new Map(), gone = new Map();

self.addEventListener("fetch", (e) => {
  // Chrome forgets that a new worker asked to take over if this one stops
  // and is started again just then, and a page that refreshes keeps this
  // one from ever being idle.
  self.registration.waiting?.postMessage({ takeOver: true });
  const req = e.request, place = ++line, path = new URL(req.url).pathname;
  if (req.method !== "GET") {
    wrote = place;
    changed.set(path, place);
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
  if (req.headers.get("Niuet-Ahead")) {
    e.respondWith(ahead(req).then((hit) => hit || fetch(req)));
    return;
  }
  if (req.mode === "navigate") {
    const now = fetch(req).then((res) => {
      // Saving the settings ends here: the page for no signal looks and
      // reads as they say.
      if (path === "/settings") e.waitUntil(offlineAgain().catch(() => {}));
      return res;
    });
    const last = () => now.catch(() => caches.match("/offline"));
    // A change made while the copy waited for an answer lets go of it.
    e.respondWith(ahead(req).then((was) => was ?
      sooner(now, was, 3 * APP.patience).then((res) => res === was ? ahead(req).then((still) => still || last()) : res) : last()));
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
  if (was) return sooner(now, was, APP.patience);
  const none = await caches.match("/offline").catch(() => {});
  return none ? sooner(now, none, 3 * APP.patience, true) : now;
}

// sooner is the answer to come, or what there is instead if there's none in
// that many milliseconds. A server that fails counts as none, unless what
// there is says nothing of the page.
function sooner(now, instead, patience, anything) {
  const late = new Promise((done) => setTimeout(done, patience, instead));
  return Promise.race([now.then((res) => (!anything && res.status >= 500 ? instead : res), () => instead), late]);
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
