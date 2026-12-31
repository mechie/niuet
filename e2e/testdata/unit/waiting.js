"use strict";
// Tests of waiting.js.
const make = window.niuetWaiting;

// shelf is a localStorage of its own.
const shelf = () => {
  const m = new Map();
  return {
    get length() { return m.size; }, key: (i) => [...m.keys()][i],
    getItem: (k) => (m.has(k) ? m.get(k) : null), setItem: (k, v) => { m.set(k, v); }, removeItem: (k) => { m.delete(k); },
  };
};
const yes = () => new Response("", { status: 200, headers: { "Niuet-Go": "/" } });

// phone is one page's: what it asked the server for is in asked, as
// "/tick on=yes ago=0".
const phone = (more) => {
  const how = Object.assign({ storage: shelf(), clock: 1000000, asked: [], answer: yes }, more);
  how.now = () => how.clock;
  how.fetch = async (url, o) => {
    const b = o.body;
    how.asked.push([url, ...[...b.entries()].filter(([k]) => k !== "ago").map((p) => p.join("=")), "ago=" + b.get("ago")].join(" "));
    return how.answer(url);
  };
  how.w = make(how);
  return how;
};

test("sends in order, says how long ago, and forgets", async () => {
  const p = phone();
  p.w.put("/a", { on: "yes" });
  p.clock += 5000;
  p.w.put("/b", { on: "no" });
  p.clock += 60400;
  equal(p.w.last("/a"), { on: "yes" }, "what /a should be");
  equal(p.w.last("/c"), null, "what /c should be");
  equal(await p.w.send(), true, "sent");
  equal(p.asked, ["/a on=yes ago=65", "/b on=no ago=60"], "asked");
  equal([p.w.all().length, p.w.sent, p.storage.length], [0, 2, 0], "after");
  equal(await p.w.send(), true, "with nothing");
  equal(p.asked.length, 2, "asked in all");
});

test("a second word on the same thing goes instead of the first", async () => {
  const p = phone();
  p.w.put("/a", { on: "yes" });
  p.w.put("/b", { on: "yes" });
  p.w.put("/a", { on: "no" });
  equal(p.w.all().map((e) => e.url), ["/b", "/a"], "waiting");
  await p.w.send();
  equal(p.asked, ["/b on=yes ago=0", "/a on=no ago=0"], "asked");
});

test("a second word on an item that was moved goes instead of the first", async () => {
  const p = phone({ answer: () => Promise.reject(new TypeError("no signal")) });
  p.w.put("/l/1/items/2/tick", { on: "yes" }, "/l/1");
  p.w.put("/l/1/items/22/tick", { on: "yes" }, "/l/1");
  await p.w.send();
  p.clock += 2000;
  p.w.put("/l/2/items/2/tick", { on: "no" }, "/l/2");
  equal(p.w.all().map((e) => e.url), ["/l/1/items/22/tick", "/l/2/items/2/tick"], "waiting");
  equal(p.w.last("/l/1/items/2/tick"), { on: "no" }, "what the first should be");
  p.answer = yes;
  p.asked.length = 0;
  p.clock += 10000;
  await p.w.send();
  equal(p.asked, ["/l/1/items/22/tick on=yes ago=11", "/l/2/items/2/tick on=no ago=2"], "from when the first could last arrive");
  // What was sent for the other list stays until that's seen.
  p.w.put("/l/1/items/2/tick", { on: "yes" }, "/l/1");
  equal([p.w.behind("/l/2").length, p.w.last("/l/2/items/2/tick")], [1, { on: "yes" }], "the other list");
});

test("without signal it all stays, and goes later", async () => {
  const p = phone({ answer: () => Promise.reject(new TypeError("no signal")) });
  p.w.put("/a", { on: "yes" });
  p.w.put("/b", { on: "yes" });
  equal(await p.w.send(), false, "sent");
  equal([p.asked.length, p.w.all().length, p.w.sent], [1, 2, 0], "after");
  p.answer = yes;
  equal(await p.w.send(), true, "then");
});

test("what was sent stays until its page is seen again", async () => {
  const p = phone();
  p.w.put("/l/1/items/2", { on: "yes" }, "/l/1");
  p.w.put("/l/2/items/3", { on: "yes" }, "/l/2");
  equal(p.w.behind().length, 0, "before");
  equal(await p.w.send(), true, "sent");
  equal([p.w.all().length, p.w.lasting(), p.w.behind().map((e) => e.page), p.w.behind("/l/2").length], [0, true, ["/l/1", "/l/2"], 1], "after");
  equal(p.w.last("/l/1/items/2"), { on: "yes" }, "what it should be");
  equal(p.w.last("/l/3/items/2"), null, "on another list, which may be newer");
  p.w.behind("/l/2").forEach(p.w.drop);
  equal(await p.w.send(), true, "again");
  equal([p.asked.length, p.w.behind().length, p.w.last("/l/2/items/3")], [2, 1, null], "after seeing one");
  // Another word on it goes instead, and what's refused isn't behind.
  p.w.put("/l/1/items/2", { on: "no" }, "/l/1");
  equal([p.w.behind().length, p.w.last("/l/1/items/2")], [0, { on: "no" }], "changed");
  p.answer = () => new Response("", { status: 404 });
  equal([await p.w.send(), p.w.behind().length], [true, 0], "refused");
});

test("with no room left it's still sent once", async () => {
  const p = phone();
  p.w.put("/l/1/items/2", { on: "yes" }, "/l/1");
  p.storage.setItem = () => { throw new Error("full"); };
  equal(await p.w.send(), true, "sent");
  equal([p.asked.length, p.storage.length, p.w.lasting(), p.w.behind().length], [1, 0, true, 1], "after");
});

test("only an answer of the app's counts", async () => {
  const p = phone();
  for (const [status, headers, left] of [[200, {}, 1], [502, {}, 1], [403, {}, 1], [429, {}, 1], [404, {}, 0], [409, {}, 0], [422, {}, 0], [400, {}, 0]]) {
    p.answer = () => new Response("", { status, headers });
    p.w.put("/a", { on: "yes" });
    equal(await p.w.send(), left === 0, `sent, on ${status}`);
    equal(p.w.all().length, left, `waiting after ${status}`);
  }
});

test("closing the app loses nothing", async () => {
  const p = phone();
  p.w.put("/a", { on: "yes" });
  const again = phone({ storage: p.storage });
  equal(again.w.last("/a"), { on: "yes" }, "after opening it again");
  equal(again.w.lasting(), true, "lasting");
});

test("two pages at once lose nothing of one another's", async () => {
  const a = phone(), b = phone({ storage: a.storage });
  a.w.put("/a", { on: "yes" });
  b.w.put("/b", { on: "yes" });
  a.w.put("/c", { on: "yes" });
  equal(b.w.all().map((e) => e.url).sort(), ["/a", "/b", "/c"], "waiting");
});

test("two pages don't send the same twice", async () => {
  const first = later();
  const a = phone({ locks: navigator.locks, answer: () => first }), b = phone({ locks: navigator.locks, storage: a.storage });
  a.w.put("/a", { on: "yes" });
  const sent = [a.w.send(), b.w.send()];
  while (!a.asked.length) await settle(); // the browser gives the lock when it gets to it
  await settle();
  equal([a.asked.length, b.asked.length], [1, 0], "asked");
  b.w.put("/a", { on: "no" });
  first.done(yes());
  equal(await Promise.all(sent), [true, true], "sent");
  equal([...a.asked, ...b.asked], ["/a on=yes ago=0", "/a on=no ago=0"], "asked in all");
});

test("one that waits for another page doesn't know of any signal", async () => {
  const p = phone({ locks: { request: () => Promise.reject(new DOMException("too long", "AbortError")) } });
  p.w.put("/a", { on: "yes" });
  equal([await p.w.send(), p.asked.length, p.w.all().length], [null, 0, 1], "sent");
});

test("what's put while it's sending goes too", async () => {
  const first = later();
  const p = phone({ answer: () => first });
  p.w.put("/a", { on: "yes" });
  const sent = p.w.send();
  p.w.put("/a", { on: "no" });
  equal(p.w.send() === sent, true, "one sending");
  first.done(yes());
  p.answer = yes;
  equal(await sent, true, "sent");
  equal([p.asked.length, p.w.all().length], [2, 0], "after");
});

test("what's put while the same is sent isn't from before it", async () => {
  const first = later();
  const p = phone({ answer: () => first });
  p.w.put("/a", { on: "yes" });
  p.w.put("/b", { on: "yes" });
  const sent = p.w.send();
  p.w.put("/a", { on: "no" });
  p.clock += 9900;
  first.done(yes());
  equal(await sent, true, "sent");
  equal(p.asked, ["/a on=yes ago=0", "/b on=yes ago=9", "/a on=no ago=0"], "asked");
  p.w.add("/c", { text: "x" }, "lost");
  p.w.add("/c", { text: "y" }, "lost");
  p.clock += 9900;
  await p.w.send();
  equal(p.asked.slice(3), ["/c text=x ago=9", "/c text=y ago=9"], "things besides one another");
});

test("nor when no answer comes, though it may have arrived", async () => {
  const lost = later();
  const p = phone({ answer: () => lost });
  p.w.put("/a", { on: "yes" });
  const sent = p.w.send();
  p.clock += 2000;
  p.w.put("/a", { on: "maybe" });
  p.w.put("/a", { on: "no" });
  p.clock += 7900;
  lost.done(Promise.reject(new Error("no signal")));
  equal([await sent, p.w.all().length], [false, 1], "not sent");
  p.answer = yes;
  // As if the app was closed and opened an hour later.
  const next = phone({ storage: p.storage, clock: p.clock + 3600000 });
  equal(await next.w.send(), true, "sent");
  equal(next.asked, ["/a on=no ago=3599"], "asked");
});

test("nor does it miss what's put as it ends", async () => {
  const end = later();
  const p = phone({ locks: { request: async (_, how, f) => { const all = await f(); await end; return all; } } });
  p.w.put("/a", { on: "yes" });
  const sent = p.w.send();
  await settle();
  p.w.put("/b", { on: "yes" });
  end.done();
  equal([await sent, p.asked.length], [true, 2], "sent");
});

test("a browser that won't store still sends, and says so", async () => {
  for (const storage of [undefined, Object.assign(shelf(), { setItem: () => { throw new Error("full"); } })]) {
    const p = phone({ storage });
    p.w.put("/a", { on: "yes" });
    p.w.put("/a", { on: "no" });
    equal([p.w.lasting(), p.w.all().length], [false, 1], "waiting");
    equal(await p.w.send(), true, "sent");
    equal([p.w.lasting(), p.asked], [true, ["/a on=no ago=0"]], "after");
  }
});

test("what else is stored is left alone", async () => {
  const p = phone();
  p.storage.setItem("timers", "[]");
  p.storage.setItem("waiting:x", "not JSON");
  equal(await p.w.send(), true, "sent");
  equal([p.asked.length, p.storage.getItem("timers")], [0, "[]"], "after");
});

test("sending one with no room left doesn't forget it", async () => {
  const p = phone({ answer: () => Promise.reject(new TypeError("no signal")) });
  p.w.put("/a", { on: "yes" });
  const set = p.storage.setItem;
  p.storage.setItem = () => { throw new Error("full"); };
  equal([await p.w.send(), p.w.all().length, p.w.lasting()], [false, 1, true], "without signal");
  const next = phone({ storage: p.storage });
  equal(next.w.all().length, 1, "after opening the app again");
  const key = p.storage.key(0);
  equal([await next.w.send(), p.w.all().length], [true, 1], "sent by another page");
  p.w.elsewhere(key);
  equal(p.w.all().length, 0, "once that's known");
  p.storage.setItem = set;
  p.w.put("/a", { on: "yes" });
  p.storage.setItem = () => { throw new Error("full"); };
  await p.w.send();
  p.answer = yes;
  equal([await p.w.send(), p.w.all().length, p.storage.length], [true, 0, 0], "with signal");
  // Room again, it's stored as any other.
  p.w.put("/b", { on: "yes" });
  equal(p.w.lasting(), false, "not stored");
  p.storage.setItem = set;
  p.answer = () => Promise.reject(new TypeError("no signal"));
  equal([await p.w.send(), p.w.all().length, p.w.lasting()], [false, 1, true], "with room");
});

test("with no room left, another page still knows what was tried", async () => {
  const p = phone({ answer: () => Promise.reject(new TypeError("no signal")) });
  p.w.put("/a", { on: "yes" }, "/list");
  const size = () => Object.keys(Array(p.storage.length).fill()).reduce((n, i) => n + p.storage.getItem(p.storage.key(i)).length, 0);
  const { setItem } = p.storage, full = size();
  p.storage.setItem = (k, v) => {
    if (size() - (p.storage.getItem(k) || "").length + v.length > full) throw new Error("full");
    setItem(k, v);
  };
  equal(await p.w.send(), false, "sent");
  const other = phone({ storage: p.storage, clock: p.clock + 2000 });
  other.w.put("/a", { on: "no" }, "/list");
  other.clock += 10000;
  await other.w.send();
  equal(other.asked, ["/a on=no ago=2"], "from when the first could last arrive");
  equal([other.w.last("/a"), other.w.all().length], [{ on: "no" }, 0], "after");
});

test("what's to be sent counts before what was", async () => {
  const p = phone();
  p.w.put("/a", { on: "no" });
  p.storage.setItem("waiting:999999999999999:x", JSON.stringify({ url: "/a", body: { on: "yes" }, done: true }));
  equal(p.w.last("/a"), { on: "no" }, "what /a should be");
});

test("what's sent as something newer goes in its place isn't brought back", async () => {
  const first = later();
  const p = phone({ answer: () => first });
  p.w.put("/l/1/items/2", { on: "yes" }, "/l/1");
  const sent = p.w.send();
  p.clock -= 5000; // the phone's clock is put right
  const next = phone({ storage: p.storage, clock: p.clock });
  next.w.put("/l/1/items/2", { on: "no" }, "/l/1");
  p.answer = () => Promise.reject(new TypeError("no signal"));
  first.done(yes());
  equal(await sent, false, "all sent");
  equal([p.w.last("/l/1/items/2"), p.w.behind().length], [{ on: "no" }, 0], "what it should be");
});

test("one that another page replaces as it's about to go doesn't", async () => {
  const p = phone(), other = phone({ storage: p.storage });
  p.w.put("/a", { on: "yes" });
  const { now } = p;
  p.now = () => { // which is looked at once it's chosen
    p.now = now;
    other.w.put("/a", { on: "no" });
    return now();
  };
  await p.w.send();
  equal(p.asked, ["/a on=no ago=0"], "asked");
});

test("a change made by another page counts as sent", async () => {
  const p = phone();
  p.w.elsewhere("timer 1");
  equal(p.w.sent, 0, "something else");
  p.w.elsewhere("waiting:1:x");
  p.w.elsewhere(null);
  equal(p.w.sent, 2, "one of these, and all");
});

test("what's added goes besides what waits for the same place", async () => {
  const p = phone();
  p.w.add("/items", { text: "Milk" });
  p.w.add("/items", { text: "Figs" });
  p.w.add("/items", { text: "Bread" });
  p.w.drop(p.w.all()[1]);
  equal(await p.w.send(), true, "sent");
  equal(p.asked, ["/items text=Milk ago=0", "/items text=Bread ago=0"], "asked");
  equal(p.w.refused(), [], "refused");
});

test("what the app won't take is said, and the rest goes on", async () => {
  const p = phone();
  p.answer = (url) => (url === "/gone" ? new Response("", { status: 404 }) : yes());
  p.w.add("/gone", { text: "Milk" }, "That list is gone");
  p.w.add("/items", { text: "Figs" });
  equal(await p.w.send(), true, "sent");
  equal([p.asked.length, p.w.all().length], [2, 0], "after");
  // Whatever page is open next says so, once.
  const next = phone({ storage: p.storage });
  equal(next.w.refused().map((e) => [e.body.text, e.lost]), [["Milk", "That list is gone"]], "refused");
  equal([await next.w.send(), next.asked.length], [true, 0], "it isn't sent again");
  next.w.drop(next.w.refused()[0]);
  equal([p.w.refused(), p.storage.length], [[], 0], "once said");
});

test("with no room left a refusal is kept by the page, and sent no more", async () => {
  const p = phone({ answer: () => new Response("", { status: 404 }) });
  p.w.add("/items", { text: "Milk" }, "That list is gone");
  p.storage.setItem = () => { throw new Error("full"); };
  equal(await p.w.send(), true, "sent");
  equal([p.asked.length, p.w.refused().map((e) => e.body.text), p.storage.length], [1, ["Milk"], 0], "after");
});

test("one that's dropped while it's being sent isn't brought back", async () => {
  const slow = later();
  const p = phone({ answer: () => slow });
  p.w.trying = () => { p.open = p.w.open(p.w.all()[0].key); };
  p.w.add("/items", { text: "Milk" }, "That list is gone", "/l/1");
  const [e] = p.w.all();
  equal(p.w.open(e.key), true, "before");
  const sent = p.w.send();
  equal(p.open, false, "being sent");
  p.w.drop(e);
  slow.done(new Response("", { status: 404 }));
  equal([await sent, p.w.refused(), p.storage.length, p.w.open(e.key)], [true, [], 0, false], "after");
});

test("one on its way can't be taken back from another page", async () => {
  for (const [end, sent] of [[() => Promise.reject(new TypeError("no signal")), false], [() => new Response("", { status: 502 }), false], [yes, true]]) {
    const slow = later();
    const a = phone({ answer: () => slow }), b = phone({ storage: a.storage });
    a.w.add("/items", { text: "Milk" }, "lost", "/l/1");
    const { key } = b.w.all()[0], sending = a.w.send();
    equal([a.w.open(key), b.w.open(key)], [false, false], "on its way");
    b.clock += 10000;
    equal(b.w.open(key), true, "if the page that sent it was closed");
    b.clock -= 10000;
    slow.done(end());
    equal([await sending, a.w.open(key), b.w.open(key)], [sent, !sent, !sent], "after");
  }
});

test("one that's taken back from another page just before it goes isn't sent", async () => {
  const a = phone(), b = phone({ storage: a.storage }), get = a.storage.getItem;
  a.w.add("/items", { text: "Milk" }, "lost", "/l/1");
  a.w.add("/items", { text: "Figs" }, "lost", "/l/1");
  const [milk] = b.w.all();
  a.locks = { request: async (_, how, f) => {
    let reads = 0;
    a.storage.getItem = (k) => {
      const was = get(k);
      if (k === milk.key && !reads++) b.w.drop(milk); // as soon as it's read
      return was;
    };
    return f();
  } };
  equal(await a.w.send(), true, "sent");
  equal(a.asked, ["/items text=Figs ago=0"], "asked");
});

test("names are the same but for accents, capitals and punctuation", async () => {
  const { w } = phone();
  equal(["Crème  fraîche!", " Oat-milk", "🍋 "].map(w.fold), ["creme fraiche", "oat milk", "🍋"], "folded");
  equal(["Col·lagen", "COL·LAGEN"].map(w.fold), ["collagen", "collagen"], "l·l"); // typos:ignore-line
  equal(["Weißbrot", "WEIẞBROT", "WEISSBROT"].map(w.fold), ["weissbrot", "weissbrot", "weissbrot"], "ß"); // typos:ignore-line
  equal(["·", " 🍋  🍋"].map(w.fold), ["·", "🍋 🍋"], "without words");
  equal(["ısı", "ISI", "İsi"].map(w.fold), ["ısı", "isi", "isi"], "ı isn't i");
});

test("one that's too long doesn't hold the rest up", async () => {
  const p = phone();
  p.answer = (url) => (url === "/long" ? new Response("", { status: 413 }) : yes());
  p.w.add("/long", { text: "x" }, "Too long");
  p.w.put("/b", { on: "yes" });
  equal(await p.w.send(), true, "sent");
  equal([p.asked.length, p.w.refused().length], [2, 1], "after");
});

test("what's added while a tick of the same thing hangs is from after it", async () => {
  const slow = later();
  const p = phone({ answer: () => slow });
  p.w.put("/l/1/items/2", { on: "yes" }, "/l/1", "Eggs");
  const sent = p.w.send();
  p.clock += 5000;
  p.w.add("/l/1/items", { text: "eggs" }, "lost", "/l/1", "eggs");
  p.w.add("/l/2/items", { text: "Eggs" }, "lost", "/l/2", "Eggs");
  p.w.add("/l/1/items", { text: "Figs" }, "lost", "/l/1", "Figs");
  p.clock += 9100;
  slow.done(yes());
  p.answer = yes;
  equal(await sent, true, "sent");
  equal(p.asked.slice(1), ["/l/1/items text=eggs ago=4", "/l/2/items text=Eggs ago=9", "/l/1/items text=Figs ago=9"], "asked");
});
