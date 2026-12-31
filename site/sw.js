// The demo site's service worker: it runs the app (demo/niuet.wasm, from
// cmd/niuet-wasm) and answers the site's requests with it, keeping the
// house and its photos (fs.js) in IndexedDB after each change. Files (the
// app's static files, the landing page) never reach the app: it answers
// one request at a time, so each one it doesn't have to answer keeps pages
// from waiting.
"use strict";
importScripts("/demo/fs.js", "/demo/wasm_exec.js");

const STATIC = /^\/(static|demo|landing)\/|^\/(index|404|ca)\.html$/;
// fresh revalidates the app's files, so a new release's are used together.
const fresh = { cache: "no-cache" };

// file fetches one of the site's own.
async function file(url) {
  const res = await fetch(url, fresh);
  if (!res.ok) throw new Error(url + ": " + res.status);
  return res;
}

// store runs f's requests (an array) in one transaction and gives their
// results.
function store(mode, f) {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open("niuet-demo", 1);
    open.onupgradeneeded = () => open.result.createObjectStore("houses");
    open.onerror = () => reject(open.error);
    open.onsuccess = () => {
      const db = open.result;
      try {
        const tx = db.transaction("houses", mode);
        const reqs = f(tx.objectStore("houses"));
        tx.oncomplete = () => {
          db.close();
          resolve(reqs.map((r) => r.result));
        };
        tx.onabort = () => {
          db.close();
          reject(tx.error ?? new Error("IndexedDB: transaction aborted"));
        };
      } catch (err) {
        db.close();
        reject(err);
      }
    };
  });
}

let app = null;
let saving = Promise.resolve();

// counted tells the open pages how much of a download's size (meta.json's
// bytes) has come, at most every 100 ms and once at the end.
function counted(res, size) {
  const tell = async (part) => {
    for (const c of await self.clients.matchAll({ type: "window", includeUncontrolled: true })) c.postMessage({ downloaded: part });
  };
  let got = 0, last = 0;
  const body = res.body.pipeThrough(new TransformStream({
    transform(chunk, out) {
      got += chunk.byteLength;
      if (Date.now() - last > 100) {
        last = Date.now();
        tell(Math.min(got / size, 1));
      }
      out.enqueue(chunk);
    },
    flush() { tell(1); },
  }));
  return new Response(body, { headers: { "Content-Type": "application/wasm" } });
}

// load downloads and compiles the app, once per worker: installing it
// does, so that it's ready when the worker takes over. The site holds one
// release; a worker of an older one (APP, which the site's build appends,
// names its app) asks for the new one instead of running its app.
let loading = null;
function load() {
  loading ??= (async () => {
    const meta = await (await file("/demo/meta.json")).json();
    if (meta.app !== APP) {
      self.registration.update();
      throw new Error("a new release of the demo is on its way: reload the page in a moment");
    }
    const module = await WebAssembly.compileStreaming(counted(await file("/demo/niuet.wasm"), meta.bytes));
    return { meta, module };
  })();
  loading.catch(() => { loading = null; });
  return loading;
}

// shipped is the house as the site has it, and its photos.
async function shipped(meta) {
  const bytes = async (url) => new Uint8Array(await (await file(url)).arrayBuffer());
  const photos = meta.photos.map(async (name) => ["/photos/" + name, await bytes("/demo/photos/" + name)]);
  return [await bytes("/demo/demo.db"), await Promise.all(photos)];
}

// start opens the house saved for this schema, or the shipped one, which
// it keeps at once: the site's next release has other photos. What was
// saved under an older schema is dropped. Photos are kept as
// "<house's key>:<path>". It runs once the worker has taken over, so it
// reads what the worker before it last saved.
function start() {
  app ??= (async () => {
    const { meta, module } = await load();
    await saving; // what an app that stopped had left to save
    const key = "schema-" + meta.schema;
    const range = IDBKeyRange.bound(key + ":", key + ":\uffff");
    let [house, paths, files] = await store("readonly", (s) => [s.get(key), s.getAllKeys(range), s.getAll(range)]);
    let photos = paths.map((p, i) => [p.slice(key.length + 1), files[i]]);
    if (!house) {
      [house, photos] = await shipped(meta);
      await store("readwrite", (s) => [s.clear(), s.put(house, key), ...photos.map(([path, data]) => s.put(data, key + ":" + path))]);
    }
    demoFS.load(photos);
    // save keeps a house with the photos changed before it, in one
    // transaction, so a kept house never names a photo that isn't. The app
    // calls it as it copies the house out, so saves come in order, and
    // they're written one after another. One that fails fails for its
    // caller, and the next takes its photos along.
    let changed = new Map(), failed = new Map();
    demoFS.changed = (path, data) => changed.set(path, data);
    const save = (db) => {
      const mine = changed;
      changed = new Map();
      const write = () => {
        const all = new Map([...failed, ...mine]);
        failed = new Map();
        return store("readwrite", (s) => [s.put(db, key), ...[...all].map(([path, data]) =>
          data ? s.put(data, key + ":" + path) : s.delete(key + ":" + path))]).catch((err) => {
          failed = all;
          throw err;
        });
      };
      const done = saving.then(write);
      saving = done.catch((err) => console.error("niuet: saving", err));
      return done;
    };
    const go = new Go();
    const ready = new Promise((resolve, reject) => {
      globalThis.niuet = { snapshot: house, save, ready: (err) => (err ? reject(new Error(err)) : resolve()) };
    });
    // The app runs until it fails; then the next request starts it again,
    // from what was saved.
    const exited = go.run(await WebAssembly.instantiate(module, go.importObject));
    const restart = () => { app = null; };
    exited.then(restart, restart);
    await Promise.race([ready, exited.then(() => { throw new Error("the demo app stopped before it was ready"); })]);
    return { serve: globalThis.niuet.serve };
  })();
  app.catch(() => { app = null; });
  return app;
}

async function answer(req) {
  const { serve } = await start();
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone ?? "";
  const url = req.url.split("#")[0]; // a redirect's keeps its fragment here
  const headers = [...req.headers];
  // A worker's requests don't say their cookies, nor the browser's
  // languages: the landing page's is the one the visitor was reading.
  const cookies = await self.cookieStore?.getAll().catch(() => null) ?? [];
  if (!req.headers.has("Accept-Language")) {
    headers.push(["Accept-Language", cookies.find((c) => c.name === "demo-lang")?.value ?? navigator.languages.join(",")]);
  }
  if (new URL(url).pathname === "/") {
    // Where the app was left, for it to open there (home in app.go).
    headers.push(["Cookie", cookies.map((c) => c.name + "=" + c.value).join("; ")]);
  }
  const body = req.method === "GET" || req.method === "HEAD" ? null : new Uint8Array(await req.arrayBuffer());
  const res = await serve({
    method: req.method, url, headers, body, mode: req.mode, tz,
  });
  await res.saved;
  const empty = res.status === 204 || res.status === 205 || res.status === 304;
  return new Response(empty ? null : res.body, { status: res.status, headers: res.headers });
}

self.addEventListener("install", (e) => e.waitUntil(load().then(() => self.skipWaiting())));
// Pages are claimed even when the app didn't start, so that asking again
// reaches this worker, which tries again.
self.addEventListener("activate", (e) => e.waitUntil(start().finally(() => self.clients.claim())));
// The landing page asks for the first after a hard reload, which leaves a
// page without its worker, and the worker before this for the second.
self.addEventListener("message", (e) => {
  if (e.origin !== location.origin) return;
  if (e.data === "claim") e.waitUntil(self.clients.claim());
  if (e.data === "take over") e.waitUntil(self.skipWaiting());
  // The app waits for its worker to let go of the pages it read ahead that
  // a form changed (outdate in app.js). This one reads none.
  if (e.data?.changed) e.ports[0]?.postMessage("gone");
});
self.addEventListener("fetch", (e) => {
  // Chrome forgets that a worker asked to take over if the one it waits for
  // stops and is started again just then, and pages that refresh keep that
  // one from ever being idle.
  self.registration.waiting?.postMessage("take over");
  const url = new URL(e.request.url);
  if (url.origin !== location.origin || STATIC.test(url.pathname)) return;
  // The site's address is the landing page, unless it's the app's own
  // link home: only the app and the landing page's button send this site
  // as the referrer (the language links send none).
  if (url.pathname === "/" && e.request.mode === "navigate" && !e.request.referrer.startsWith(location.origin + "/")) return;
  e.respondWith(answer(e.request).catch((err) =>
    new Response(String(err), { status: 503, headers: { "Content-Type": "text/plain; charset=utf-8" } })));
});
