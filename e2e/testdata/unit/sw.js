"use strict";
// Tests of sw.js, whose APP has the pages below /lists kept and little
// patience. Its caches are the browser's own.
let answers = {};
self.registration = {};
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
// happens has the worker handle an event, and waits for what it does.
const happens = async (name, more) => {
  const e = Object.assign(new Event(name), more), work = [];
  e.waitUntil = (p) => { work.push(p); };
  window.dispatchEvent(e);
  await Promise.all(work);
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

// tell sends the worker a page's message, and is done when it's acted on.
const tell = async (data, origin = location.origin, ports = []) => {
  const e = new Event("message"), work = [];
  Object.assign(e, { data, origin, ports });
  e.waitUntil = (p) => { work.push(p); };
  window.dispatchEvent(e);
  await Promise.all(work);
};
const near = async () => (await (await caches.open("niuet-ahead")).keys()).map((r) => r.url.slice(location.origin.length)).sort();

swTest("what's read ahead opens without signal, and a swap to it doesn't wait", async () => {
  answers["/r/2"] = page("the recipe");
  answers["/r/2/steps"] = page("a step");
  await tell({ ahead: ["/r/2", "/r/2/steps?step=1", "/r/2/steps?step=2"], again: true });
  answers = {};
  equal(await open("/r/2"), "the recipe", "opened");
  equal(await open("/r/2/steps?step=2"), "a step", "a step opened");
  equal(await open("/r/2/steps?step=3"), "no signal", "one that wasn't read");
  answers["/r/2/steps"] = page("a newer step");
  equal(await ask("/r/2/steps?step=1", { headers: { "Niuet-Ahead": "1" } }).text, "a step", "a swap");
  equal(await ask("/r/2/steps?step=3", { headers: { "Niuet-Ahead": "1" } }).text, "a newer step", "a swap to another");
  equal(await open("/r/2/steps?step=1"), "a newer step", "opened with signal");
  answers["/r/2/steps"] = page("failed", { status: 502 });
  equal(await open("/r/2/steps?step=1"), "a step", "when the server fails");
  answers["/r/2/steps"] = () => later();
  equal(await open("/r/2/steps?step=1"), "a step", "when it's slow");
});

swTest("what's read ahead is read again only when asked to", async () => {
  let n = 0;
  answers["/r/2"] = () => new Response("read " + ++n);
  await tell({ ahead: ["/r/2"], again: true });
  await tell({ ahead: ["/r/2"] });
  equal(n, 1, "times read");
  await tell({ ahead: ["/r/2"], again: true });
  answers = {};
  equal(await open("/r/2"), "read 2", "the copy");
  await tell({ ahead: ["/r/2"], again: true });
  equal(await open("/r/2"), "read 2", "without signal, the one there was");
  await tell({ other: true });
});

swTest("what's read ahead goes when it's not wanted", async () => {
  answers["/r/2"] = answers["/r/2/steps"] = answers["/r/3"] = page("ok");
  answers["/r/4"] = page("gone", { status: 404 });
  await tell({ ahead: ["/r/2", "/r/2/steps?for=4"] });
  await tell({ ahead: ["/r/2", "/r/2/steps?for=6"] });
  equal(await near(), ["/r/2", "/r/2/steps?for=6"], "for others");
  await tell({ ahead: ["/r/3", "/r/4"] });
  equal(await near(), ["/r/2", "/r/2/steps?for=6", "/r/3"], "two cooked at once");
  const now = Date.now;
  Date.now = () => now() + 13 * 3600000;
  try {
    await tell({ ahead: ["/r/3"] });
  } finally {
    Date.now = now;
  }
  equal(await near(), ["/r/3"], "half a day later");
});

swTest("one that's cut short doesn't stop the others", async () => {
  const slow = later();
  answers["/r/2"] = () => new Response(new ReadableStream({ start: (c) => c.error(new TypeError("cut")) }));
  answers["/r/2/steps"] = () => slow;
  answers["/r/3"] = page("ok");
  const all = tell({ ahead: ["/r/2", "/r/2/steps", "/r/3"] });
  await settle();
  slow.done(page("a step")());
  await all;
  equal(await near(), ["/r/2/steps", "/r/3"], "kept");
});

swTest("saving the settings, or an undo, lets go of what was read ahead", async () => {
  answers["/r/2"] = answers["/settings"] = page("ok");
  await tell({ ahead: ["/r/2"] });
  const slow = later();
  answers["/r/3"] = () => slow;
  const reading = tell({ ahead: ["/r/3"] });
  await settle();
  ask("/history/7/undo", { method: "POST" });
  slow.done(page("before")());
  await reading;
  equal(await near(), ["/r/2"], "read before the undo");
  answers["/offline"] = page("no signal");
  await open("/settings");
  equal(await near(), ["/r/2"], "after a look at the settings");
  await tell({ changed: ["/settings", "/settings"] });
  equal(await near(), [], "after they're saved");
});

swTest("a page is told of a change once no copy from before it is left", async () => {
  const real = Cache.prototype.put, putting = later(), slow = later();
  Cache.prototype.put = async function (...args) {
    putting.done();
    await slow;
    return real.apply(this, args);
  };
  try {
    answers["/r/2-stew"] = answers["/r/3"] = page("before");
    const reading = tell({ ahead: ["/r/2-stew", "/r/3"] });
    await putting;
    const { port1, port2 } = new MessageChannel();
    let told = false;
    const heard = new Promise((r) => { port1.onmessage = () => { told = true; r(); }; });
    const changing = tell({ changed: ["/r/2/edit"] }, location.origin, [port2]);
    await settle();
    equal(told, false, "told while one is being kept");
    slow.done();
    await Promise.all([reading, changing, heard]);
  } finally {
    Cache.prototype.put = real;
  }
  equal(await near(), ["/r/3"], "kept");
});

swTest("a copy from before a change isn't shown while it can't be deleted", async () => {
  answers["/r/2-stew"] = answers["/r/3"] = page("before");
  await tell({ ahead: ["/r/2-stew", "/r/3"] });
  const real = Cache.prototype.delete, slow = later();
  Cache.prototype.delete = async () => { await slow; throw new Error("no space"); };
  try {
    const changing = tell({ changed: ["/r/2/edit"] });
    await settle();
    const shown = async () => [await open("/r/2-stew"), await open("/r/3")];
    answers = { "/offline": page("no signal") };
    equal(await shown(), ["no signal", "before"], "while it's being deleted");
    slow.done();
    await changing;
    equal(await shown(), ["no signal", "before"], "once that failed");
    answers["/r/2-stew"] = page("after");
    await tell({ ahead: ["/r/2-stew"] });
    delete answers["/r/2-stew"];
    equal(await shown(), ["after", "before"], "read since");
  } finally {
    slow.done();
    Cache.prototype.delete = real;
  }
});

swTest("a copy that waits for an answer goes with a change made meanwhile", async () => {
  answers["/r/2-stew"] = answers["/r/3"] = page("before");
  await tell({ ahead: ["/r/2-stew", "/r/3"] });
  const slow = later();
  answers["/r/2-stew"] = answers["/r/3"] = () => slow;
  const stew = ask("/r/2-stew", { open: true }), other = ask("/r/3", { open: true });
  await settle();
  await tell({ changed: ["/r/2/edit"] });
  slow.done(Promise.reject(new TypeError("no signal")));
  equal([await stew.text, await other.text], ["no signal", "before"], "shown");
});

swTest("a new worker that still waits is asked to take over", async () => {
  const said = [], real = self.skipWaiting;
  self.registration = { waiting: { postMessage: (m) => said.push(m) } };
  let skipped = 0;
  self.skipWaiting = async () => { skipped++; };
  try {
    answers["/lists/1"] = page("one");
    await ask("/lists/1").done();
    equal(said.length, 1, "asked");
    await tell(said[0], "https://elsewhere.example");
    equal(skipped, 0, "by another site");
    await tell(said[0]);
    equal(skipped, 1, "by the worker before it");
  } finally {
    self.registration = {};
    self.skipWaiting = real;
  }
});

swTest("of two read ahead at once, the last asked for stays", async () => {
  const slow = later();
  answers["/r/2"] = page("the recipe");
  answers["/r/2/steps"] = () => slow.then((r) => r.clone());
  const first = tell({ ahead: ["/r/2?for=7", "/r/2/steps?for=7&step=1"], again: true });
  await settle();
  const second = tell({ ahead: ["/r/2?for=8", "/r/2/steps?for=8&step=1"] });
  await settle();
  slow.done(page("a step")());
  await Promise.all([first, second]);
  equal(await near(), ["/r/2/steps?for=8&step=1", "/r/2?for=8"], "the first ends last");
  await Promise.all([7, 8, 9].map((n) => tell({ ahead: ["/r/2?for=" + n, "/r/2/steps?for=" + n + "&step=1"] })));
  equal(await near(), ["/r/2/steps?for=9&step=1", "/r/2?for=9"], "of three");
});

swTest("what was read ahead stays until what's to take its place is all read", async () => {
  answers["/r/2"] = answers["/r/2/steps"] = page("for 4");
  await tell({ ahead: ["/r/2?for=4", "/r/2/steps?for=4&step=1", "/r/2/steps?for=4&step=2"] });
  let left = 1; // reads there's signal for
  answers = { "/r/2/steps": () => { if (left-- > 0) return new Response("for 6"); throw new TypeError("no signal"); } };
  const six = { ahead: ["/r/2?for=6", "/r/2/steps?for=6&step=1", "/r/2/steps?for=6&step=2"] };
  await tell(six);
  equal(await near(), ["/r/2/steps?for=4&step=1", "/r/2/steps?for=4&step=2", "/r/2/steps?for=6&step=1", "/r/2?for=4"], "without signal for all");
  answers["/r/2"] = answers["/r/2/steps"] = page("for 6");
  await tell(six);
  equal(await near(), ["/r/2/steps?for=6&step=1", "/r/2/steps?for=6&step=2", "/r/2?for=6"], "with it");
});

swTest("what's asked for again as it's about to go stays", async () => {
  answers["/r/2"] = page("the recipe");
  const four = { ahead: ["/r/2?for=4"] }, { match } = Cache.prototype;
  await tell(four);
  let again;
  Cache.prototype.match = async function (what) {
    if (!again && String(what).endsWith("for=6")) {
      again = tell(four);
      await new Promise((r) => setTimeout(r, 50));
    }
    return match.apply(this, arguments);
  };
  try {
    await tell({ ahead: ["/r/2?for=6"], again: true });
    await again;
  } finally {
    Cache.prototype.match = match;
  }
  equal(await near(), ["/r/2?for=4"], "kept");
});

swTest("reading the same ahead again looks at each copy once", async () => {
  answers["/r/2/steps"] = page("a step");
  const steps = { ahead: [1, 2, 3, 4, 5].map((n) => "/r/2/steps?step=" + n) }, { match } = Cache.prototype;
  await tell(steps);
  let looks = 0;
  Cache.prototype.match = function () {
    looks++;
    return match.apply(this, arguments);
  };
  try {
    await tell(steps);
  } finally {
    Cache.prototype.match = match;
  }
  equal(looks, 5, "looks");
});

swTest("what's read ahead isn't from before a change to it", async () => {
  const slow = later();
  answers["/r/2-stew"] = answers["/r/2-stew/steps"] = answers["/r/21-pie"] = () => slow.then((r) => r.clone());
  const all = tell({ ahead: ["/r/2-stew", "/r/2-stew/steps", "/r/21-pie"] });
  await settle();
  ask("/r/2/edit", { method: "POST" });
  for (let i = 0; i < 60; i++) ask("/lists/1/items/" + i, { method: "POST" });
  slow.done(page("before")());
  await all;
  equal(await near(), ["/r/2-stew/steps", "/r/21-pie"], "kept");
  answers["/r/2-stew"] = page("after");
  await tell({ ahead: ["/r/2-stew"] });
  answers = {};
  equal(await open("/r/2-stew"), "after", "read since");
});

swTest("nor from before a change that only its answer says is to it", async () => {
  const slow = later();
  answers["/r/2-stew"] = answers["/r/21-pie"] = () => slow.then((r) => r.clone());
  const all = tell({ ahead: ["/r/2-stew", "/r/21-pie"] });
  await settle();
  ask("/notes/7", { method: "POST" });
  await tell({ changed: ["/notes/7", "/r/2"] }, "https://elsewhere.example");
  await tell({ changed: ["/notes/7", "/r/2"] });
  slow.done(page("before")());
  await all;
  equal(await near(), ["/r/21-pie"], "kept");
});

swTest("only the app says what to read ahead, and of its own", async () => {
  let n = 0;
  answers["/r/2"] = () => new Response("read " + ++n);
  await tell({ ahead: ["/r/2"] }, "https://elsewhere.example");
  await tell({ ahead: ["https://elsewhere.example/r/2"] });
  equal(n, 0, "times read");
  equal(await near(), [], "kept");
});

swTest("letting go of an old one doesn't take the new one that's kept meanwhile", async () => {
  answers["/r/2"] = page("old");
  answers["/r/3"] = page("another");
  await tell({ ahead: ["/r/2"] });
  const now = Date.now, match = Cache.prototype.match, looked = later();
  Date.now = () => now() + 13 * 3600000;
  try {
    let second;
    Cache.prototype.match = async function (req) {
      const was = await match.call(this, req);
      if (req.url && !second) { // the sweep's, which has a request
        answers["/r/2"] = page("new");
        second = tell({ ahead: ["/r/2"], again: true });
        await Promise.race([second, new Promise((r) => setTimeout(r, 200))]);
        looked.done();
      }
      return was;
    };
    await tell({ ahead: ["/r/3"] });
    await looked;
    await second;
    answers = {};
    equal(await open("/r/2"), "new", "the copy");
  } finally {
    Date.now = now;
    Cache.prototype.match = match;
  }
});

swTest("what's read ahead isn't shown once it's old", async () => {
  answers["/r/2"] = page("<!doctype html><html lang=en>");
  await tell({ ahead: ["/r/2"] });
  answers = {};
  equal(await open("/r/2"), "<!doctype html><html data-is-copy lang=en>", "the copy, which says so");
  const now = Date.now;
  Date.now = () => now() + 13 * 3600000;
  try {
    await tell({ ahead: ["/r/2"] });
    equal(await near(), ["/r/2"], "one still wanted stays, to be read again");
    equal(await open("/r/2"), "no signal", "half a day later");
    answers["/r/2"] = page("new");
    equal(await ask("/r/2", { headers: { "Niuet-Ahead": "1" } }).text, "new", "a swap");
    await tell({ ahead: ["/r/2"] });
    answers = {};
    equal(await open("/r/2"), "new", "read again, unasked");
  } finally {
    Date.now = now;
  }
});

swTest("a notification is shown", async () => {
  const shown = [];
  self.registration.showNotification = async (title, o) => { shown.push([title, o.body, o.tag, o.lang, o.data]); };
  await happens("push", { data: { json: () => ({ web_push: 8030, notification: { title: "Fish", body: "House", tag: "item-1", lang: "en", navigate: "https://a.example/lists/1" } }) } });
  equal(shown, [["Fish", "House", "item-1", "en", "https://a.example/lists/1"]], "shown");
});

swTest("tapped, it opens in the app if that's open, and in a new one if not", async () => {
  let all = [];
  const did = [];
  self.clients = { matchAll: async () => all, openWindow: async (url) => { did.push("opened " + url); } };
  const app = (name, fails) => ({
    focus: async () => { if (fails) throw new Error("no"); },
    navigate: async (url) => { did.push(name + " " + url); },
  });
  const tap = (data) => happens("notificationclick", { notification: { data, close: () => { did.push("closed"); } } });
  const url = location.origin + "/lists/1#i2";
  await tap(url);
  all = [app("first", true), app("second")];
  await tap(url);
  await tap("https://evil.example/");
  equal(did, ["closed", "opened " + url, "closed", "second " + url, "closed"], "did");
});

swTest("a new address from the browser is passed on", async () => {
  const sent = [], waits = [];
  const real = window.fetch, later = window.setTimeout;
  let answers = [];
  window.setTimeout = (f, ms) => { waits.push(ms); return later(f, 0); };
  window.fetch = async (url, how) => {
    sent.push([url, how.method, how.body.get("was"), how.body.get("endpoint"), how.body.get("auth")]);
    const status = answers.shift() || 204;
    if (status === "no signal") throw new TypeError(status);
    return { status };
  };
  const sub = (endpoint) => ({ endpoint, options: { key: endpoint }, toJSON: () => ({ keys: { p256dh: "p", auth: "a" } }) });
  self.registration.pushManager = { subscribe: async (o) => sub("again after " + o.key) };
  try {
    await happens("pushsubscriptionchange", { oldSubscription: sub("old"), newSubscription: sub("new") });
    await happens("pushsubscriptionchange", { oldSubscription: sub("old") });
    await happens("pushsubscriptionchange", {});
    equal(sent, [["/settings/devices", "POST", "old", "new", "a"], ["/settings/devices", "POST", "old", "again after old", "a"]], "sent");
    const tries = async (...all) => {
      answers = all;
      sent.length = waits.length = 0;
      await happens("pushsubscriptionchange", { oldSubscription: sub("old"), newSubscription: sub("new") });
      return waits;
    };
    equal(await tries("no signal", 503), [0, 5000, 20000], "until the server answers");
    equal(await tries(404), [0], "turned off");
    equal(await tries(500, 500, 500, 500, 500), [0, 5000, 20000, 60000], "no more than four times");
    equal(sent.length, 4, "sent");
  } finally {
    window.fetch = real;
    window.setTimeout = later;
  }
});
