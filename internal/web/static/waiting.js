"use strict";
// What's done without signal, such as ticking something off a list, waits
// here until it can be sent: in localStorage, so also after the app is
// closed, and it's sent from whatever page is open next. This knows
// nothing of the page (app.js does), so that it's tested by itself
// (e2e/unit_test.go). A page loads this script again when another is written in
// its place; what waits is the same.
//
// how is what it uses of the browser: storage, fetch, locks (may be
// missing), and now, the time in milliseconds.
window.niuetWaiting = window.niuetWaiting || function (how) {
  var PREFIX = "waiting:";
  var PATIENCE = 10000; // how long to wait for an answer
  var mine = {}; // what the browser wouldn't store: gone with this page
  var last = 0, going = null;
  var w = {
    sent: 0, // goes up as they're sent, for telling an answer from before
    trying: function () {}, // called when one starts being sent
  };

  // elsewhere is told of each change to what's stored that another page
  // makes, by its key (null: all of it): it may have sent one.
  w.elsewhere = function (key) {
    if (key !== null && key.indexOf(PREFIX) !== 0) return;
    w.sent++;
    delete mine[key]; // what it made of one is newer
  };

  // all are those waiting, oldest first.
  w.all = function () { return stored().filter(function (e) { return !e.done && !e.refused; }); };

  // refused are those the app wouldn't take. They stay until a page has
  // said so and drops them, since the one that sent them may be gone.
  w.refused = function () { return stored().filter(function (e) { return e.refused; }); };

  // behind are those sent since page (any, without one) was last seen: the
  // copy of it that's kept for when there's no signal doesn't have them.
  w.behind = function (page) {
    return stored().filter(function (e) { return e.done && (!page || e.page === page); });
  };

  // Each is stored by itself, under a key no other page can come up with,
  // so two pages adding at once don't lose one another's.
  function stored() {
    var found = Object.keys(mine).map(function (k) { return [k, mine[k]]; }); // which is newer than what's stored
    try {
      for (var i = 0; i < how.storage.length; i++) {
        var k = how.storage.key(i);
        if (k.indexOf(PREFIX) === 0 && !mine[k]) found.push([k, how.storage.getItem(k)]);
      }
    } catch (e) {}
    return found.sort(function (a, b) { return a[0] < b[0] ? -1 : 1; }).map(function (f) {
      try {
        return Object.assign(JSON.parse(f[1]), { key: f[0] });
      } catch (e) {
        return null;
      }
    }).filter(function (e) { return e && e.url && e.body; });
  }

  // same is whether two addresses are of the same thing: an item is, by its
  // number, whichever list a page showed it on.
  function same(a, b) {
    var item = /^.*(?=\/items\/\d+)/;
    return a.replace(item, "") === b.replace(item, "");
  }

  // last is what the last of them says url should be, one that's still to be
  // sent before any that was; null: nothing. One that was sent only counts
  // for its own page: another may have been drawn since.
  w.last = function (url) {
    var found = stored().reduce(function (found, e) {
      return (e.done ? e.url === url && (!found || found.done) : same(e.url, url)) ? e : found;
    }, null);
    return found && found.body;
  };

  // lasting is whether they'd all still be here after closing the app.
  w.lasting = function () { return !w.all().some(function (e) { return !isStored(e.key); }); };

  function isStored(key) {
    try {
      return how.storage.getItem(key) !== null;
    } catch (e) {
      return false;
    }
  }

  // put leaves something to be sent. It says what url should be, rather
  // than to change it: it goes instead of what waits for the same, and
  // sending it twice does no harm. If one of those was being sent, it may
  // have arrived, whether or not an answer comes back, and this has to count
  // as from after it, and after any other on the same page about the same
  // thing: after is the latest that can have been. page is the address of a
  // page that shows it: what was sent stays until that's seen again
  // (behind). room is for what note adds, which other pages have to see
  // also when there's no room for more.
  w.put = function (url, body, page, about) {
    var before = stored().filter(function (e) { return e.url === url || (!e.done && same(e.url, url)); });
    leave(url, body, undefined, page, about, true);
    before.forEach(w.drop);
  };

  // add leaves something to be sent besides what waits for the same url.
  // lost is what to say if the app won't take it.
  w.add = function (url, body, lost, page, about) { leave(url, body, lost, page, about, false); };

  function leave(url, body, lost, page, about, instead) {
    about = about && w.fold(about);
    last = Math.max(last + 1, how.now());
    var key = PREFIX + String(last).padStart(15, "0") + ":" + Math.random().toString(36).slice(2);
    var after = w.all().reduce(function (t, e) {
      return (instead && same(e.url, url)) || (about && e.about === about && e.page === page) ? Math.max(t, e.after || 0, e.tried ? e.tried + PATIENCE : 0) : t;
    }, 0);
    var text = JSON.stringify({ url: url, body: body, page: page, about: about, at: last, lost: lost, after: after, room: "-".repeat(50) });
    try {
      how.storage.setItem(key, text);
    } catch (e) { // full, or not allowed
      mine[key] = text;
    }
  }

  // fold is a name as the app tells two apart: but for accents, capitals
  // and punctuation. The Catalan "l·l" is one letter, and going through
  // capitals makes one of the letters that share theirs (ß and ss, σ and ς),
  // but for ı, which isn't an i. One without words ("🍋") is all it has.
  w.fold = function (s) {
    s = s.toLowerCase().replace(/[^ı]+/g, function (t) { return t.toUpperCase().toLowerCase(); });
    var words = s.normalize("NFD").replace(/[\p{M}·]/gu, "").match(/[\p{L}\p{N}]+/gu);
    return (words || s.trim().split(/\s+/)).join(" ");
  };

  // open is whether one still waits and isn't on its way, from this page or
  // another. A page that was closed as it sent one doesn't hold it for long.
  w.open = function (key) {
    return w.all().some(function (e) { return e.key === key && !(e.leaving && how.now() - e.tried < PATIENCE); });
  };

  // drop forgets one.
  w.drop = function (e) {
    delete mine[e.key];
    try {
      how.storage.removeItem(e.key);
    } catch (err) {}
  };

  // note stores more about one. With no room for that, this page alone
  // remembers it, and what's stored goes unless it's still to be sent: it
  // would be sent over and over. One that was dropped meanwhile isn't
  // brought back.
  function note(e, more) {
    if (!mine[e.key] && !isStored(e.key)) return;
    var text = JSON.stringify(Object.assign({}, e, more, { key: undefined, room: undefined }));
    try {
      how.storage.setItem(e.key, text);
      delete mine[e.key];
    } catch (err) {
      if (!more.tried) w.drop(e);
      mine[e.key] = text;
    }
  }

  // send sends them, one at a time and one page at a time, and says
  // whether nothing's left; null: another page is still at it.
  w.send = function () {
    if (going) return going;
    if (!w.all().length) return Promise.resolve(true);
    going = alone(function () {
      return drain().catch(function () { return false; });
    }).catch(function () { return null; }).then(function (all) {
      going = null;
      return all ? w.send() : all; // more may have come meanwhile
    });
    return going;
  };

  // alone keeps other pages from sending the same: an older one arriving
  // last would undo a newer one. Every browser that can show the app has
  // locks, though not over plain HTTP, which is only for trying it out.
  function alone(f) {
    if (!how.locks) return f();
    return how.locks.request("niuet-waiting", { signal: soon(20000).signal }, f);
  }

  function drain() {
    var e = w.all()[0];
    if (!e) return Promise.resolve(true);
    // How long ago, since this clock and the server's may not agree. No
    // more than it is: what's done here before it would count as since.
    var from = Math.max(e.at, e.after || 0);
    var body = new URLSearchParams(Object.assign({ ago: Math.max(0, Math.floor((how.now() - from) / 1000)) }, e.body));
    var tried = how.now(); // for add
    var stays = function () { note(e, { tried: tried, leaving: false }); };
    note(e, { tried: tried, leaving: true });
    if (!mine[e.key] && !isStored(e.key)) return drain(); // another page took it back since, or put something in its place
    w.trying();
    return how.fetch(e.url, {
      method: "POST", credentials: "same-origin", headers: { "Niuet-Go": "1" }, body: body, signal: soon(PATIENCE).signal,
    }).then(function (r) {
      // Refused, or on something that's gone, it won't do better later. An
      // answer that isn't the app's (a café's sign-in page) doesn't count.
      if (!(r.ok && r.headers.get("Niuet-Go")) && [400, 404, 409, 410, 413, 422].indexOf(r.status) < 0) {
        stays();
        return false;
      }
      if (r.ok && e.page) note(e, { done: true });
      else if (!r.ok && e.lost) note(e, { refused: true });
      else w.drop(e);
      w.sent++;
      return drain();
    }, function (err) {
      stays();
      throw err;
    });
  }

  // soon stops a request, by its signal: poor signal can leave one hanging.
  function soon(ms) {
    var c = new AbortController();
    setTimeout(function () { c.abort(); }, ms);
    return c;
  }
  w.soon = soon;

  return w;
};
