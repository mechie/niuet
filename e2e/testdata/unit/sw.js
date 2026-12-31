"use strict";
// Tests of sw.js, whose APP has the pages below /lists kept and little
// patience. Its caches are the browser's own.
let answers = {};
window.fetch = async (req) => {
  const a = answers[new URL(req.url || req, location).pathname];
  if (!a) throw new TypeError("no signal");
  return a();
};
const page = (text, more) => () => new Response(text, Object.assign({ status: 200 }, more));

// ask is the worker's answer to a request, as text, and done when it has
// kept what it keeps.
const ask = (path, more) => {
  const e = new Event("fetch"), work = [];
  const mode = more && more.open ? "navigate" : "cors";
  e.request = { url: location.origin + path, method: more && more.method || "GET", mode, headers: new Headers(more && more.headers) };
  let answer;
  e.respondWith = (p) => { answer = Promise.resolve(p); };
  e.waitUntil = (p) => { work.push(p); };
  window.dispatchEvent(e);
  if (!answer) return null;
  return {
    text: answer.then((r) => r.text()),
    done: async () => { await answer.catch(() => {}); await Promise.all(work); },
  };
};
const open = async (path) => {
  const a = ask(path, { open: true });
  await a.done();
  return a.text;
};
const kept = async (path) => {
  const r = await (await caches.open("niuet-pages")).match(path);
  return r ? r.text() : null;
};
const fresh = (f) => async () => {
  for (const k of await caches.keys()) await caches.delete(k);
  await (await caches.open(APP.cache)).put("/offline", new Response("no signal"));
  answers = {};
  await f();
};
const swTest = (name, f) => test(name, fresh(f));

swTest("a page seen opens without signal, and its tab too", async () => {
  answers["/lists/1"] = page("one", { headers: { "Niuet-Page": "/lists/1" } });
  equal(await open("/lists/1"), "one", "with signal");
  answers = {};
  equal(await open("/lists/1"), "one", "without");
  equal(await open("/lists"), "one", "the tab");
  equal(await open("/lists/2"), "no signal", "one never seen");
  equal(await open("/cooking"), "no signal", "one not kept");
});

swTest("the page for no signal is as the settings say, and of this version", async () => {
  answers["/settings"] = page("saved");
  answers["/offline"] = page("dark", { headers: { "Niuet-Shell": APP.cache } });
  equal(await open("/settings"), "saved", "the settings");
  answers["/offline"] = page("newer", { headers: { "Niuet-Shell": "niuet-y" } });
  await open("/settings");
  answers["/offline"] = page("failed", { status: 502, headers: { "Niuet-Shell": APP.cache } });
  await open("/settings");
  answers = {};
  equal(await open("/lists/9"), "dark", "without signal");
});

swTest("a worker isn't installed with another version's page for no signal", async () => {
  const real = Cache.prototype.addAll, skip = self.skipWaiting;
  Cache.prototype.addAll = async () => {};
  self.skipWaiting = async () => {};
  const install = () => {
    const e = new Event("install");
    let done;
    e.waitUntil = (p) => { done = p; };
    window.dispatchEvent(e);
    return done.then(() => "installed", () => "failed");
  };
  try {
    equal(await install(), "failed", "without the page");
    answers["/offline"] = page("newer", { headers: { "Niuet-Shell": "niuet-y" } });
    equal(await install(), "failed", "with a newer one");
    answers["/offline"] = page("its own", { headers: { "Niuet-Shell": APP.cache } });
    equal(await install(), "installed", "with its own");
  } finally {
    Cache.prototype.addAll = real;
    self.skipWaiting = skip;
  }
  answers = {};
  equal(await open("/lists/9"), "its own", "without signal");
});

swTest("photos shared without signal get the app's page for that", async () => {
  equal(await ask("/shared", { method: "POST", open: true }).text, "no signal", "without");
  answers["/shared"] = page("what are they of?");
  equal(await ask("/shared", { method: "POST", open: true }).text, "what are they of?", "with");
  equal(ask("/lists/1", { method: "POST", open: true }), null, "another form");
});

swTest("what's read for later isn't what the tab opens", async () => {
  answers["/lists/1"] = page("one");
  answers["/lists/2"] = page("two");
  await open("/lists/1");
  await ask("/lists/2").done();
  equal([await kept("/lists/2"), await kept("/lists")], ["two", "one"], "kept");
  await ask("/lists/2", { headers: { "Niuet-Open": "1" } }).done();
  equal(await kept("/lists"), "two", "the tab, once it's looked at");
});

swTest("a slow answer or a failing server shows the copy", async () => {
  answers["/lists/1"] = page("one");
  await open("/lists/1");
  answers["/lists/1"] = page("failed", { status: 502 });
  equal(await open("/lists/1"), "one", "on 502");
  const slow = later();
  answers["/lists/1"] = () => slow;
  const a = ask("/lists/1", { open: true });
  equal(await a.text, "one", "while it's slow");
  slow.done(page("new")());
  await a.done();
  equal(await kept("/lists/1"), "new", "kept once it came");
});

swTest("a first answer that doesn't come is no signal", async () => {
  answers["/lists/1"] = () => later();
  equal(await ask("/lists/1", { open: true }).text, "no signal", "after a while");
});

swTest("an older answer doesn't take a newer one's place", async () => {
  const slow = later();
  answers["/lists/1"] = () => slow;
  const old = ask("/lists/1");
  answers["/lists/1"] = page("new");
  await ask("/lists/1", { headers: { "Niuet-Open": "1" } }).done();
  slow.done(page("old")());
  await old.done();
  equal([await kept("/lists/1"), await kept("/lists")], ["new", "new"], "kept");
});

swTest("nor its tab, whichever address it came from", async () => {
  const one = { headers: { "Niuet-Page": "/lists/1" } };
  answers["/lists/2"] = page("two", { headers: { "Niuet-Page": "/lists/2" } });
  await open("/lists/2");
  const slow = later();
  answers["/lists"] = () => slow;
  const old = ask("/lists");
  answers["/lists/1"] = page("new", one);
  await ask("/lists/1").done();
  slow.done(page("old", one)());
  await old.done();
  equal([await kept("/lists/1"), await kept("/lists")], ["new", "two"], "kept");
});

swTest("the tab's answer counts for the page it shows", async () => {
  const one = { headers: { "Niuet-Page": "/lists/1" } };
  const slow = later();
  answers["/lists/1"] = () => slow;
  const old = ask("/lists/1");
  answers["/lists"] = page("new", one);
  await open("/lists");
  slow.done(page("old", one)());
  await old.done();
  equal([await kept("/lists/1"), await kept("/lists")], ["new", "new"], "kept");
});

swTest("nor does one from before something changed", async () => {
  answers["/lists/1"] = page("before");
  await open("/lists/1");
  const slow = later();
  answers["/lists/1"] = () => slow;
  const old = ask("/lists/1");
  equal(ask("/lists/1/items/3/tick", { method: "POST" }), null, "a POST is the browser's");
  slow.done(page("stale")());
  equal(await old.text, "stale", "the page gets it");
  await old.done();
  equal(await kept("/lists/1"), "before", "kept");
});

swTest("a page that's gone goes, from its tab too", async () => {
  answers["/lists/1"] = page("one", { headers: { "Niuet-Page": "/lists/1" } });
  answers["/lists/2"] = page("two", { headers: { "Niuet-Page": "/lists/2" } });
  answers["/lists"] = page("one", { headers: { "Niuet-Page": "/lists/1" } });
  await open("/lists/2");
  await open("/lists");
  answers["/lists/2"] = page("gone", { status: 404 });
  await ask("/lists/2").done();
  equal([await kept("/lists/2"), await kept("/lists")], [null, "one"], "another's");
  answers["/lists/1"] = page("gone", { status: 404 });
  equal(await open("/lists/1"), "gone", "the answer");
  equal(await kept("/lists"), null, "the tab's");
});

swTest("nor does an older answer bring it back", async () => {
  const slow = later();
  answers["/lists/1"] = page("one", { headers: { "Niuet-Page": "/lists/1" } });
  await open("/lists/1");
  answers["/lists/1"] = () => slow;
  const old = ask("/lists/1", { headers: { "Niuet-Open": "1" } });
  answers["/lists/1"] = page("gone", { status: 404 });
  await ask("/lists/1").done();
  slow.done(page("one")());
  await old.done();
  equal([await kept("/lists/1"), await kept("/lists")], [null, null], "kept");
});

swTest("nor to the tab, which showed another", async () => {
  const one = { headers: { "Niuet-Page": "/lists/1" } };
  const slow = later(), slower = later();
  answers["/lists/2"] = page("two", { headers: { "Niuet-Page": "/lists/2" } });
  await open("/lists/2");
  answers["/lists/1"] = () => slow;
  answers["/lists"] = () => slower;
  const old = [ask("/lists/1", { headers: { "Niuet-Open": "1" } }), ask("/lists", { headers: { "Niuet-Open": "1" } })];
  answers["/lists/1"] = page("gone", { status: 404 });
  await ask("/lists/1").done();
  slow.done(page("one", one)());
  slower.done(page("one", one)());
  for (const a of old) await a.done();
  equal([await kept("/lists/1"), await kept("/lists")], [null, "two"], "kept");
});

swTest("read again for later, the tab's page is new there too", async () => {
  answers["/lists/1"] = page("one", { headers: { "Niuet-Page": "/lists/1" } });
  await open("/lists/1");
  answers["/lists/1"] = page("one, ticked", { headers: { "Niuet-Page": "/lists/1" } });
  await ask("/lists/1").done();
  equal(await kept("/lists"), "one, ticked", "the tab");
});

swTest("an answer counts though it can't be kept", async () => {
  answers["/lists/1"] = page("one");
  const real = caches.open;
  caches.open = () => Promise.reject(new Error("full"));
  try {
    equal(await open("/lists/1"), "one", "with no room");
  } finally {
    delete caches.open;
  }
  equal(caches.open === real, true, "put back");
  const match = caches.match;
  caches.match = () => Promise.reject(new Error("broken"));
  try {
    answers["/lists/2"] = page("two");
    equal(await open("/lists/2"), "two", "without the page for no signal");
  } finally {
    delete caches.match;
  }
  equal(caches.match === match, true, "put back too");
});

swTest("of two kept at once, the later stays", async () => {
  const real = Cache.prototype.put, first = later();
  let puts = 0;
  Cache.prototype.put = async function (...args) {
    if (!puts++) await first;
    return real.apply(this, args);
  };
  try {
    answers["/lists/1"] = page("old");
    const old = ask("/lists/1", { open: true });
    await old.text;
    await new Promise((r) => setTimeout(r, 20)); // it's being kept
    answers["/lists/1"] = page("new");
    const now = ask("/lists/1", { open: true });
    await now.text;
    await new Promise((r) => setTimeout(r, 20));
    first.done();
    await old.done();
    await now.done();
  } finally {
    Cache.prototype.put = real;
  }
  equal([await kept("/lists/1"), await kept("/lists")], ["new", "new"], "kept");
});
