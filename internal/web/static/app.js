"use strict";
// Niuet works without JavaScript. This script installs the service
// worker, tells the server the device's time zone (the "tz" cookie, so
// "today" is where the person is), shows that a form is working and sends
// it once, and floats toasts with their Undo. The rest templates ask for
// with these attributes:
//
//   data-toast     a toast to float
//   data-copy="id" hidden button shown here: copies that field, then
//                  says data-copied for a moment; if the browser won't
//                  copy, selects it and shows its data-copy-failed="id"
//   data-send="id" hidden button shown here if the phone has a share menu:
//                  opens it with what that field says. For an element that
//                  isn't a field it sends a picture of it, a file called
//                  data-name, or saves one where the menu takes none (its
//                  second label). What goes wrong shows data-send-failed="id"
//   data-swap="ids"  link, or form that asks for a page: only the elements
//                  with those ids change to the new page's
//   data-live      such a form, sent as someone types
//                  (one that posts is only previewed so: its button sends it)
//   data-most="n"  no more than n of its boxes stay ticked: the one ticked
//                  first makes way
//   data-typed     its links keep what's typed or ticked in that form
//   data-ticks="name value…"  such a link that ticks all of these, or
//                  unticks them if they all are
//   data-awake     the screen stays on while this is in the page
//   data-timer="n" hidden button shown here: a tap starts a timer of n
//                  seconds for what data-what says, which goes on over
//                  every page until it's stopped. Its phone also gets a
//                  notification when it ends
//   data-timers    where they are, each made from its template (its texts
//                  are data-stop and data-done)
//   data-poll="/url"  keeps the elements data-swap names as they are on
//                  that page, while this is in the page
//   data-tick      form of one button that says what something should be
//                  (value yes or no; data-yes and data-no are its labels).
//                  It's so at once, and is sent when there's signal
//   data-unsent    hidden text for while there's none
//   data-unkept    hidden text for when this device can't keep what's to be
//                  sent
//   data-adds="id" form that adds a line to the list with that id: it shows
//                  there at once, made from the form's template, and is
//                  sent when there's signal. If it can't be added,
//                  data-lost says so
//   data-near      links to pages worth having without signal (pwa.go)
//   data-ahead="/url /url"  pages that will be wanted next, to be read now
//                  and kept a while: a swap to one of them doesn't wait,
//                  and they open without signal
//   data-key       names an element across a swap, to keep the focus on it,
//                  and a tapped link that the swap under way is to redraw
//   data-top       link whose swap is another page's worth: shown from its
//                  top, and tapped twice it's followed once
//   data-say       read out when a swap changes it: what it says, or its text
//   data-other="…" text that a tap changes for this, and back
//   data-picked="id"  field for photos: small ones of those picked are
//                  shown in that element
//   data-native    form the browser sends itself: its answer leaves the app
//   data-push="key"  hidden part that turns notifications on for this
//                  device with that key: its button, or the data-push-says
//                  text that says why it can't
//   data-autosave  form sent on each change; its data-save parts hide
//
// Translated text the script shows comes in data-* too (body);
// <html data-tz> is the zone a page was drawn in, and <body data-at> the
// tab of one the app can open again at.
(function () {
  var root = document.documentElement;
  var cookie = function (name) {
    var m = document.cookie.match("(?:^|; )" + name + "=([^;]*)");
    return m ? decodeURIComponent(m[1]) : "";
  };
  // Lax: they're sent when a link elsewhere opens the app too.
  var remember = function (name, value, seconds) {
    document.cookie = name + "=" + encodeURIComponent(value) + "; Path=/; Max-Age=" + seconds + "; SameSite=Lax" +
      (location.protocol === "https:" ? "; Secure" : "");
  };
  var tz;
  try {
    tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
  } catch (e) {}
  if (tz) {
    if (cookie("tz") !== tz) {
      remember("tz", tz, 31536000);
      // The zone just changed (first visit, or after a flight): a page
      // drawn with the old one may show the wrong "today", so draw it
      // again, once. Only GET pages carry data-tz.
      var drawnIn = root.dataset.tz;
      if (drawnIn !== undefined && drawnIn !== tz && cookie("tz")) {
        location.reload();
      }
    }
  }

  // The app opens again where it was left (home in app.go): on the page
  // for three hours, on its tab after that.
  var here = function () {
    var tab = document.body.dataset.at;
    if (!tab) return;
    remember("at", location.pathname + location.search, 10800);
    remember("tab", tab, 31536000);
  };
  here();
  window.addEventListener("pageshow", here); // back to it
  document.addEventListener("visibilitychange", here);
  // Whether the server has just said to go here: only the page it leads to
  // hears it, not one someone goes to later.
  var sentHere = cookie("going") === location.pathname + location.search;
  remember("going", "", 0);
  if (document.querySelector("[data-art=asleep]")) {
    // The server would have gone there. Without it, only a page that's kept
    // (sw.js) is worth going to: any other is this one again.
    if (location.pathname === "/" && window.caches) {
      Promise.all([caches.open("niuet-pages"), caches.open("niuet-ahead")]).then(function (kept) {
        return [cookie("at"), cookie("tab")].reduce(function (before, to) {
          return before.then(function (found) {
            if (found || !/^\/[^/\\]/.test(to)) return found;
            return Promise.all([kept[0].match(to, { ignoreSearch: true }), kept[1].match(to)]).then(function (pages) {
              return (pages[0] || (pages[1] && Number(pages[1].headers.get("Niuet-Until")) > Date.now())) && to;
            });
          });
        }, Promise.resolve());
      }).then(function (to) {
        if (to) location.replace(to);
      }).catch(function () {});
    } else if (sentHere) {
      // The server forgot it as it said to go here, which didn't work.
      remember("at", location.pathname + location.search, 10800);
    }
  } else if (root.dataset.tz !== undefined && !document.body.dataset.at && cookie("at") === location.pathname + location.search) {
    // Gone: the page left for "/" writes itself down again as it closes.
    // Not the answer to a form, which has no data-tz: that page is there.
    remember("at", "", 0);
  }

  // The scripts build what they add to a page from elements, never from
  // HTML text: the CSP requires Trusted Types (middleware.go), so the one
  // place HTML is parsed, a page the server sent, goes through this
  // policy. A page written in place (post) runs this script again in the
  // same window, which keeps the policy it made: a second one by that
  // name would be refused. Without Trusted Types (an older browser) it
  // hands back strings.
  var pages = window.niuetPages;
  if (!pages) {
    var rules = {
      createHTML: function (s) { return s; },
      createScriptURL: function (s) {
        if (s !== "/sw.js") throw new TypeError("not a script of this app: " + s);
        return s;
      },
    };
    pages = window.trustedTypes ? trustedTypes.createPolicy("niuet", rules) : rules;
    Object.defineProperty(window, "niuetPages", { value: pages });
  }

  var each = function (list, f) {
    Array.prototype.slice.call(list).forEach(f);
  };
  var busy = function (b, on) {
    if (!b) return;
    b.classList.toggle("busy", on);
    if (on) b.setAttribute("aria-disabled", "true");
    else b.removeAttribute("aria-disabled");
  };

  // What the last tap did floats above the bottom bar for a few seconds,
  // longer while a finger or the focus is on it (its Undo).
  var float = function (t) {
    var timer, over = false, focused = false;
    var later = function () {
      clearTimeout(timer);
      if (over || focused) return;
      timer = setTimeout(function () {
        t.classList.add("gone");
        setTimeout(function () { t.remove(); }, 300);
      }, t.classList.contains("offers") ? 9000 : 4500); // more to read and decide
    };
    t.classList.add("float");
    t.addEventListener("pointerenter", function () { over = true; later(); });
    t.addEventListener("pointerleave", function () { over = false; later(); });
    t.addEventListener("focusin", function () { focused = true; later(); });
    t.addEventListener("focusout", function () { focused = false; later(); });
    later();
  };
  each(document.querySelectorAll("[data-toast]"), float);

  each(document.querySelectorAll("button[data-copy]"), function (b) {
    var field = document.getElementById(b.dataset.copy);
    if (!field || !navigator.clipboard) return;
    var label = b.getAttribute("aria-label"), timer;
    var failed = document.querySelector('[data-copy-failed="' + field.id + '"]');
    b.hidden = false;
    b.addEventListener("click", function () {
      navigator.clipboard.writeText(field.value).then(function () {
        failed.hidden = true;
        b.classList.add("copied");
        b.setAttribute("aria-label", b.dataset.copied);
        clearTimeout(timer);
        timer = setTimeout(function () {
          b.classList.remove("copied");
          b.setAttribute("aria-label", label);
        }, 2000);
      }, function () {
        failed.hidden = false;
        field.focus();
        field.select();
      });
    });
  });

  // letters are those of a text as they're seen: an emoji of several
  // characters is one, but in a browser that can't tell.
  var letters = function (text) {
    if (!window.Intl || !Intl.Segmenter) return Array.from(text);
    return Array.from(new Intl.Segmenter(undefined, { granularity: "grapheme" }).segment(text), function (s) { return s.segment; });
  };
  // picture draws an element as it's laid out: its images, and each word
  // of its text where it is.
  var picture = function (e) {
    var box = e.getBoundingClientRect(), c = document.createElement("canvas"), on = c.getContext("2d");
    // Sharp on any phone, within the 16 million pixels an iPhone allows.
    var k = Math.min(3, Math.sqrt(16e6 / (box.width * box.height)));
    c.width = Math.floor(box.width * k);
    c.height = Math.floor(box.height * k);
    on.scale(k, k);
    on.fillStyle = getComputedStyle(e).backgroundColor;
    on.fillRect(0, 0, box.width, box.height);
    each(e.querySelectorAll("img"), function (i) {
      var r = i.getBoundingClientRect();
      on.drawImage(i, r.left - box.left, r.top - box.top, r.width, r.height);
    });
    var texts = document.createTreeWalker(e, NodeFilter.SHOW_TEXT), range = document.createRange();
    while (texts.nextNode()) {
      var node = texts.currentNode, style = getComputedStyle(node.parentElement);
      on.font = style.fontWeight + " " + style.fontSize + " " + style.fontFamily;
      if ("letterSpacing" in on) on.letterSpacing = style.letterSpacing === "normal" ? "0px" : style.letterSpacing;
      on.fillStyle = style.color;
      var up = on.measureText("x").fontBoundingBoxAscent;
      var draw = function (from, to, letter) {
        range.setStart(node, from);
        range.setEnd(node, to);
        var at = range.getClientRects();
        if (at.length > 1 && !letter) { // a word on two lines
          each(letters(node.data.slice(from, to)), function (l) { draw(from, from += l.length, true); });
        } else if (at.length) {
          on.fillText(node.data.slice(from, to), at[0].left - box.left, at[0].top - box.top + up);
        }
      };
      for (var word, words = /\S+/g; (word = words.exec(node.data));) draw(word.index, words.lastIndex);
    }
    return new Promise(function (done, failed) {
      c.toBlob(function (b) { if (b) done(b); else failed(); }, "image/png");
    });
  };
  each(document.querySelectorAll("button[data-send]"), function (b) {
    var what = document.getElementById(b.dataset.send), says = document.querySelector('[data-send-failed="' + what.id + '"]');
    // The menu only opens for a tap that has just been made, so what it
    // sends is ready before.
    var offer = function (data, otherwise) {
      b.hidden = false;
      b.addEventListener("click", function () {
        says.hidden = true;
        if (otherwise) return otherwise();
        navigator.share(data).catch(function (err) {
          says.hidden = err.name === "AbortError"; // they closed the menu
        });
      });
    };
    if (what.value !== undefined) {
      if (navigator.share) offer({ text: what.value });
      return;
    }
    Promise.all([document.fonts.ready].concat(Array.from(what.querySelectorAll("img")).map(function (i) { return i.decode(); }))).then(function () {
      return picture(what);
    }).then(function (blob) {
      var file = new File([blob], b.dataset.name, { type: blob.type });
      if (navigator.canShare && navigator.canShare({ files: [file] })) return offer({ files: [file] });
      each(b.querySelectorAll("span"), function (s) { s.hidden = !s.hidden; });
      offer(null, function () {
        var a = document.createElement("a");
        a.href = URL.createObjectURL(file);
        a.download = file.name;
        a.click();
        setTimeout(URL.revokeObjectURL, 60000, a.href);
      });
    }).catch(function () { says.hidden = false; });
  });

  // An amount turns into the other system's when it's tapped, and stays
  // so when the page around it is swapped.
  var turned = {};
  var others = function (within) {
    each(within.querySelectorAll("[data-other]"), function (s) {
      var b = document.createElement("button");
      var texts = [s.textContent, s.dataset.other], key = s.dataset.key;
      var on = key !== undefined && turned[key];
      b.type = "button";
      b.className = "other";
      if (key !== undefined) b.dataset.key = key; // for the focus
      b.textContent = texts[on ? 1 : 0];
      b.addEventListener("click", function () {
        on = !on;
        if (key !== undefined) turned[key] = on;
        b.textContent = texts[on ? 1 : 0];
      });
      s.replaceWith(b);
    });
  };
  others(document);

  // A swap puts its text in new elements, which a screen reader may not
  // read out, so what it should say goes through one that stays.
  var said;
  if (document.querySelector("[data-say]")) {
    said = document.createElement("div");
    said.className = "unseen";
    said.setAttribute("aria-live", "polite");
    document.body.append(said);
  }

  // draw puts a page's elements with these ids in this one. What's typed
  // in them stays, and one that's being sent is left for its answer. It
  // returns that page's data-at.
  var draw = function (text, ids) {
    var page = new DOMParser().parseFromString(pages.createHTML(text), "text/html");
    var focused = document.activeElement, focus = focused && focused.dataset.key;
    document.title = page.title;
    ids.split(" ").forEach(function (id) {
      var was = document.getElementById(id), now = page.getElementById(id);
      if (!was || !now || was.isEqualNode(now) || was.querySelector("form[data-sent]")) return;
      each(was.querySelectorAll("input[name], textarea[name]"), function (f) {
        var to = now.querySelector('[name="' + CSS.escape(f.name) + '"]');
        if (to && f.value !== f.defaultValue) to.value = f.value;
      });
      was.replaceWith(now);
      others(now);
      timers(now);
      offerBells(now);
      var say = now.querySelector("[data-say]"), old = was.querySelector("[data-say]");
      var says = function (s) { return s && (s.dataset.say || s.textContent); };
      if (said && say && says(say) !== says(old)) said.textContent = says(say);
      if (focus && was.contains(focused)) {
        // At the last of them there's only the way back, beside what's said.
        var again = now.querySelector(':is(a, button, input)[data-key="' + CSS.escape(focus) + '"]') ||
          (say && say.parentNode.querySelector("a[data-key]"));
        if (again) again.focus({ preventScroll: true });
      }
    });
    return page.body.dataset.at;
  };

  // ahead has the service worker read the pages that will be wanted next,
  // those it has too if again. It says whether url is one of them.
  var ahead = function (url, again) {
    var e = document.querySelector("[data-ahead]");
    if (!e || !navigator.serviceWorker) return false;
    var all = e.dataset.ahead.split(" ");
    if (!url) {
      navigator.serviceWorker.ready.then(function (r) { r.active.postMessage({ ahead: all, again: again }); });
    }
    return all.some(function (a) { return new URL(a, location).href === new URL(url || "", location).href; });
  };
  ahead("", true);

  // swap asks for a page and puts only its elements with these ids in
  // this one. Of two asked for at once, the last one counts.
  // Links tapped meanwhile that it's to change (by data-key) wait for their
  // new address.
  var asking, tapped, parts = "", taps = [];
  var swap = function (url, ids, preview, top) {
    if (asking) asking.abort();
    var mine = (asking = new AbortController()), answered = false;
    root.classList.add("loading");
    fetch(url, { credentials: "same-origin", headers: ahead(url) ? { "Niuet-Ahead": "1" } : {}, signal: mine.signal }).then(function (r) {
      answered = true;
      if (!r.ok) throw new Error(r.status);
      return r.text();
    }).then(function (text) {
      var at = draw(text, ids);
      if (!preview) {
        if (at) document.body.dataset.at = at;
        else delete document.body.dataset.at;
        history.replaceState(history.state, "", url);
        here();
        ahead("");
      }
      root.classList.remove("loading");
      if (top) scrollTo(0, 0);
      if (asking !== mine) return;
      asking = null;
      // One that's gone, as fewer than one serving is, is passed over.
      for (var next; taps.length && !next;) next = document.querySelector('a[data-key="' + CSS.escape(taps.shift()) + '"]');
      if (next) follow(next);
    }).catch(function (err) {
      if (err.name === "AbortError") return;
      // Without signal, a page there's a copy of, or that's being cooked
      // from, is worth more than one that says so.
      if (!answered && (root.dataset.isCopy !== undefined || document.querySelector("[data-ahead]"))) {
        root.classList.remove("loading");
        if (asking === mine) asking = null;
        taps = [];
        say(document.body.dataset.offline);
        return;
      }
      location.assign(url); // the browser says what's wrong
    });
  };
  var follow = function (a) {
    tapped = a.dataset.key;
    parts = a.dataset.swap;
    if (parts) swap(a.href, parts, false, a.dataset.top !== undefined);
    else location.assign(a.href);
  };
  document.addEventListener("click", function (ev) {
    var a = ev.target.closest && ev.target.closest("a[data-swap], a[data-key]");
    if (!a || ev.defaultPrevented || ev.button || ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) return;
    var key = a.dataset.key;
    var changing = asking && tapped && key && parts.split(" ").some(function (id) {
      var part = document.getElementById(id);
      return part && part.contains(a);
    });
    if (!changing && !a.dataset.swap) return;
    ev.preventDefault();
    if (!changing) {
      taps = [];
      follow(a);
    } else if (a.dataset.top === undefined || key !== (taps[taps.length - 1] || tapped)) {
      taps.push(key);
    }
  });
  each(document.querySelectorAll("form[data-live]"), function (form) {
    var timer, preview = form.method === "post";
    // A filter tapped before the answer takes what's typed along, and the
    // search doesn't get in the way of the page it leads to.
    document.addEventListener("click", function (ev) {
      var a = ev.target.closest && ev.target.closest("[data-typed] a");
      if (!a) return;
      if (!ev.metaKey && !ev.ctrlKey && !ev.shiftKey) {
        clearTimeout(timer);
        if (asking) asking.abort();
      }
      var url = new URL(a.href);
      each(form.querySelectorAll("input[type=search]"), function (field) {
        if (field.value.trim()) url.searchParams.set(field.name, field.value);
        else url.searchParams.delete(field.name);
      });
      // The link may be from before something was ticked or unticked. It
      // can have some without a box here: those stay.
      var set = function (name, value, on) {
        var rest = url.searchParams.getAll(name).filter(function (v) { return v !== value; });
        url.searchParams.delete(name);
        each(on ? rest.concat(value) : rest, function (v) { url.searchParams.append(name, v); });
      };
      each(preview ? [] : form.querySelectorAll("input[type=checkbox]"), function (box) {
        set(box.name, box.value, box.checked);
      });
      if (a.dataset.ticks) {
        var ticks = a.dataset.ticks.split(" "), name = ticks.shift();
        var on = !ticks.every(function (v) {
          var box = form.querySelector('input[name="' + name + '"][value="' + v + '"]');
          return box ? box.checked : new URL(location.href).searchParams.getAll(name).includes(v);
        });
        each(ticks, function (v) { set(name, v, on); });
      }
      a.href = url.href;
    });
    var ask = function () {
      clearTimeout(timer);
      var url = new URL(form.action);
      new FormData(form).forEach(function (v, k) {
        if (v) url.searchParams.append(k, v);
      });
      swap(url.href, form.dataset.swap, preview);
    };
    form.addEventListener("input", function () {
      clearTimeout(timer);
      timer = setTimeout(ask, 200);
    });
    form.addEventListener("submit", function (ev) {
      if (preview) {
        clearTimeout(timer);
        if (asking) asking.abort(); // or its failing would stop the save
        return;
      }
      ev.preventDefault();
      ask();
    });
  });

  each(document.querySelectorAll("[data-most]"), function (group) {
    var ticked = Array.prototype.slice.call(group.querySelectorAll("input:checked"));
    group.addEventListener("change", function (ev) {
      ticked = ticked.filter(function (b) { return b !== ev.target; });
      if (ev.target.checked) ticked.push(ev.target);
      while (ticked.length > Number(group.dataset.most)) ticked.shift().checked = false;
    });
  });

  // What's done without signal is sent when it can be (waiting.js), from
  // whatever page is open then.
  var storage;
  try {
    storage = window.localStorage;
  } catch (e) {} // not allowed
  var waiting = window.niuetSends || (window.niuetSends = niuetWaiting({
    storage: storage, locks: navigator.locks,
    fetch: function (url, how) { return fetch(url, how); }, now: function () { return Date.now(); },
  }));

  // Timers live outside what's swapped, so they go on from step to step,
  // and are kept, so they do on every other page too. The sound they make
  // may need a tap first: the one that starts it, or any later one.
  var ring;
  var sound = function () {
    var Sound = window.AudioContext || window.webkitAudioContext;
    if (!ring && Sound) ring = new Sound();
    if (ring && ring.state !== "running") ring.resume().catch(function () {});
  };
  var beep = function () {
    if (navigator.vibrate) navigator.vibrate([200, 100, 200]);
    sound();
    if (!ring || ring.state !== "running") return; // the next one may be heard
    [0, 0.25].forEach(function (at) {
      var o = ring.createOscillator(), g = ring.createGain();
      o.frequency.value = 880;
      g.gain.value = 0.3;
      o.connect(g).connect(ring.destination);
      o.start(ring.currentTime + at);
      o.stop(ring.currentTime + at + 0.15);
    });
  };
  // Each is kept by itself, so that two tabs can change them at once.
  // Without storage, or with no room there, they're only this page's.
  var unkept = [];
  var nameOf = function (t) { return "timer " + t.id; };
  var running = function () {
    var list = unkept.slice();
    try {
      Object.keys(localStorage).forEach(function (k) {
        var t = k.indexOf("timer ") === 0 && localStorage.getItem(k);
        if (!t) return;
        t = JSON.parse(t);
        // One from the version before this says only its step.
        list.push(Object.assign({ what: t.step, page: "/" }, t));
      });
    } catch (e) {}
    return list.sort(function (a, b) { return a.ends - b.ends; });
  };
  var keep = function (t) {
    try {
      localStorage.setItem(nameOf(t), JSON.stringify(t));
    } catch (e) {
      if (!unkept.some(same(t))) unkept.push(t);
    }
  };
  var drop = function (t) {
    unkept = unkept.filter(function (o) { return nameOf(o) !== nameOf(t); });
    try {
      localStorage.removeItem(nameOf(t));
    } catch (e) {}
  };
  var same = function (t) { return function (o) { return nameOf(o) === nameOf(t); }; };
  // What says a timer is up, beside its button, whose own words a screen
  // reader doesn't read out as they change.
  var up = document.createElement("div");
  up.className = "unseen";
  up.setAttribute("role", "alert");
  document.body.append(up);
  // The server sends this phone a notification when it ends, unless it's
  // stopped, or rings here in sight. told: it's been asked to, which is in
  // what's kept, for other tabs. Asked and called off go as one thing, so
  // the last of them counts, whenever there's signal for it.
  var notify = function (t, body) {
    waiting.put("/notifications/timer-" + t.id, body);
    if (send) send(); // else it's about to
  };
  // putAway closes the one that came.
  var putAway = function (t) {
    if (!navigator.serviceWorker) return;
    navigator.serviceWorker.ready.then(function (r) { return r.getNotifications({ tag: "timer-" + t.id }); })
      .then(function (all) { each(all, function (n) { n.close(); }); }).catch(function () {});
  };
  var callOff = function (t) {
    var kept = running().find(same(t)) || t;
    if (!kept.told) return;
    kept.told = false;
    keep(kept);
    notify(t, { off: "yes" });
    putAway(t);
  };
  var announce = function (t) {
    var at, left = t.ends - Date.now();
    try {
      at = JSON.parse(localStorage.getItem("push")).at;
    } catch (e) {}
    if (!at || t.told || left <= 0) return;
    t.told = true;
    keep(t);
    notify(t, { endpoint: at, title: t.what, path: t.page, in: Math.ceil(left / 1000) });
  };
  // For when this phone's address is another: what was asked may not have
  // found it.
  var announceAgain = function () {
    running().forEach(function (t) {
      t.told = false;
      announce(t);
    });
  };
  var run = function (t) {
    var rang = 0, box = document.querySelector("[data-timers]");
    var row = box.querySelector("template").content.firstElementChild.cloneNode(true);
    var what = row.querySelector("a"), left = row.querySelector(".left"), stop = row.querySelector("button");
    row.timer = t;
    what.textContent = t.what;
    what.href = t.page;
    stop.setAttribute("aria-label", box.dataset.stop + ": " + t.what);
    box.insertBefore(row, Array.from(box.querySelectorAll(".timer")).find(function (o) { return o.timer.ends > t.ends; }) || null);
    announce(t);
    var going = setInterval(tick, 250);
    function tick() {
      if (!row.isConnected || !running().some(same(t))) { // stopped, maybe elsewhere
        clearInterval(going);
        row.remove();
        return;
      }
      var s = Math.ceil((t.ends - Date.now()) / 1000);
      if (s > 0) {
        left.textContent = Math.floor(s / 60) + ":" + String(s % 60).padStart(2, "0");
        return;
      }
      if (!rang) {
        row.classList.add("done");
        left.textContent = box.dataset.done;
        up.textContent = box.dataset.done + ": " + t.what;
      }
      if (document.visibilityState === "visible") callOff(t); // maybe only now
      if (rang++ % 8 === 0) beep(); // every two seconds
    }
    stop.addEventListener("click", function () {
      callOff(t);
      putAway(t); // also if it was on its way when it was called off
      drop(t);
      tick();
    });
    tick();
  };
  // One that ended long ago doesn't start ringing on a page opened now, but
  // goes on where it does until it's stopped there, or a day has gone by.
  var since = function (hours) { return function (t) { return t.ends > Date.now() - hours * 3600000; }; };
  running().forEach(function (t) { if (!since(24)(t)) drop(t); });
  running().filter(since(0.5)).forEach(run);
  // Back at a page the browser kept, those started since show too.
  window.addEventListener("pageshow", function (ev) {
    if (!ev.persisted) return;
    var shown = Array.from(document.querySelectorAll(".timer"));
    running().filter(since(0.5)).forEach(function (t) {
      if (!shown.some(function (b) { return same(t)(b.timer); })) run(t);
    });
  });
  document.addEventListener("pointerup", function () { if (running().length) sound(); });
  document.addEventListener("visibilitychange", function () { if (ring && document.visibilityState === "visible") sound(); });
  var timers = function (within) {
    each(within.querySelectorAll("button[data-timer]"), function (b) { b.hidden = false; });
  };
  timers(document);
  document.addEventListener("click", function (ev) {
    var from = ev.target.closest && ev.target.closest("button[data-timer]");
    if (!from) return;
    sound();
    var t = { id: Date.now() + "-" + Math.random(), ends: Date.now() + Number(from.dataset.timer) * 1000, what: from.dataset.what, page: location.pathname + location.search };
    keep(t);
    run(t);
  });

  // What's ticked shows at once.
  var there = true; // whether there's signal, as far as is known
  var showWaiting = function () {
    each(document.querySelectorAll("form[data-tick]"), function (f) {
      var said = waiting.last(f.getAttribute("action")), b = f.querySelector("button");
      if (!said) return;
      b.value = said.on === "yes" ? "no" : "yes";
      b.setAttribute("aria-label", b.dataset[b.value]);
    });
    each(document.querySelectorAll("form[data-adds]"), function (f) {
      var list = document.getElementById(f.dataset.adds);
      if (!list) return;
      // Those sent stay until the page is drawn with them, which one that
      // was opened since may be already.
      var has = Array.from(list.querySelectorAll("li:not([data-late])")).filter(function (l) {
        return l.querySelector("button").value === "yes";
      }).map(function (l) { return waiting.fold(l.querySelector(".says").textContent); });
      var late = waiting.behind().filter(function (e) { return has.indexOf(e.about) < 0; }).concat(waiting.all())
        .filter(function (e) { return e.url === f.getAttribute("action"); });
      var is = Array.from(list.querySelectorAll("[data-late]"));
      if (late.map(function (e) { return e.key; }).join() !== is.map(function (l) { return l.dataset.late; }).join()) {
        is.forEach(function (l) { l.remove(); });
        late.forEach(function (e) {
          var line = f.querySelector("template").content.firstElementChild.cloneNode(true);
          line.dataset.late = e.key;
          line.querySelector("[data-text]").textContent = e.body.text;
          var not = line.querySelector("button");
          not.setAttribute("aria-label", not.getAttribute("aria-label") + ": " + e.body.text);
          not.addEventListener("click", function () {
            var keys = not.matches(":focus-visible");
            if (waiting.open(e.key)) waiting.drop(e);
            showWaiting();
            if (keys) f.querySelector("input[name=text]").focus();
          });
          list.append(line);
        });
      }
      // What's on its way can't be taken back.
      each(list.querySelectorAll("[data-late]"), function (l) {
        l.querySelector("button").hidden = !waiting.open(l.dataset.late);
      });
      list.hidden = !list.children.length;
    });
    each(document.querySelectorAll("[data-unsent]"), function (e) { e.hidden = there || !waiting.lasting(); });
    each(document.querySelectorAll("[data-unkept]"), function (e) { e.hidden = waiting.lasting(); });
  };
  waiting.trying = showWaiting;
  var signal = function (is) {
    there = is;
    showWaiting();
  };
  // send sends what waits, and then sees what's new.
  var send = function () {
    return waiting.send().then(function (all) {
      if (all === null) return;
      if (!all) return signal(false);
      catchUp();
      return document.querySelector("[data-poll]") ? look() : signal(true);
    }).then(sayRefused);
  };
  // catchUp asks for the pages that show what was sent and aren't this
  // one, for the copies of them that are kept (sw.js) to have it.
  var catchUp = function () {
    var here = document.querySelector("[data-poll]"), sent = waiting.behind(), asked = {};
    sent.forEach(function (e) {
      if (asked[e.page] || (here && here.dataset.poll === e.page)) return;
      asked[e.page] = true;
      fetch(e.page, { credentials: "same-origin", signal: waiting.soon(10000).signal }).then(function (r) {
        return r.text().then(function () { return r.ok || r.status === 404; }); // all of it, as the copy has to be
      }).then(function (seen) {
        if (seen && !waiting.all().length) sent.filter(function (o) { return o.page === e.page; }).forEach(waiting.drop);
      }).catch(function () {});
    });
  };
  // What the app wouldn't take is said once it's known that the page stays,
  // all together: one toast covers another.
  var sayRefused = function () {
    var by = {};
    waiting.refused().forEach(function (e) {
      waiting.drop(e);
      (by[e.lost] = by[e.lost] || []).push(e.body.text);
    });
    var all = Object.keys(by).map(function (lost) { return by[lost].join(", ") + ": " + lost; });
    if (all.length) say(all.join(" "));
  };
  // toasted floats what a page has to say of what was sent. Two pages asked
  // for at once may say the same.
  var told = {};
  var toasted = function (text) {
    var t = new DOMParser().parseFromString(pages.createHTML(text), "text/html").querySelector("[data-toast]");
    var undo = t && t.querySelector("form").getAttribute("action");
    if (!t || told[undo]) return;
    told[undo] = true;
    document.querySelector("main").append(t); // over one that's there
    float(t);
  };
  // look draws again what the page keeps up to date. It waits for a finger
  // to leave the screen: a tap on what's replaced under it is lost. An
  // answer older than one that's shown, or than what was sent since, is
  // dropped: another is coming.
  var asked = 0, shown = 0, pressed = false, posting = false, takers = [];
  var look = function () {
    var kept = document.querySelector("[data-poll]"), place = ++asked, was = waiting.sent;
    if (!kept) return;
    var sent = waiting.behind(kept.dataset.poll);
    var late = function () { return was !== waiting.sent || place < shown; };
    var headers = { "Niuet-Open": "1" };
    // It may have done more than what shows. The toast of a form that's
    // being sent is for the page it goes to; if it can't be sent, the next
    // look asks for what's left.
    var soon = waiting.soon(10000);
    if (sent.length && !posting) {
      headers["Niuet-Toast"] = "1";
      takers.push(soon);
    }
    var says = function (text) {
      if (headers["Niuet-Toast"]) toasted(text); // said once, so also if the rest is dropped
      return text;
    };
    return fetch(kept.dataset.poll, { credentials: "same-origin", headers: headers, signal: soon.signal }).then(function (r) {
      takers = takers.filter(function (look) { return look !== soon; }); // it has the toast by now
      if (r.status === 404 && !late()) { // it's gone, and the page says so
        location.reload();
        return new Promise(function () {});
      }
      return r.ok || r.status === 404 ? r.text().then(says) : Promise.reject(new Error(r.status));
    }).then(function (text) {
      if (pressed || late()) return;
      shown = place;
      draw(text, kept.dataset.swap);
      if (headers["Niuet-Toast"]) sent.forEach(waiting.drop); // it says so itself now
      signal(there || !waiting.all().length); // there's signal once nothing waits, not before
    }).catch(function () {
      if (place > shown) signal(false);
    });
  };
  showWaiting();
  sayRefused();
  window.addEventListener("storage", function (ev) {
    waiting.elsewhere(ev.key);
    showWaiting();
  });
  document.addEventListener("pointerdown", function () { pressed = true; });
  ["pointerup", "pointercancel"].forEach(function (up) {
    document.addEventListener(up, function () { setTimeout(function () { pressed = false; }, 50); });
  });
  var seen = function () {
    if (document.visibilityState === "visible" && (document.querySelector("[data-poll]") || waiting.all().length || waiting.behind().length)) send();
  };
  // One of them: a page written in another's place runs this again.
  clearInterval(window.niuetSeen);
  window.niuetSeen = setInterval(seen, 5000);
  window.addEventListener("online", seen);
  window.addEventListener("pageshow", seen);
  document.addEventListener("visibilitychange", seen);

  // The screen stays on; the browser lets go of it whenever the page is
  // hidden.
  if (document.querySelector("[data-awake]") && navigator.wakeLock) {
    var awake = function () {
      if (document.visibilityState === "visible") navigator.wakeLock.request("screen").catch(function () {});
    };
    awake();
    document.addEventListener("visibilitychange", awake);
  }

  // A menu closes on a tap outside it, and on Escape.
  var menus = function (ev) {
    each(document.querySelectorAll("details.menu[open]"), function (d) {
      if (ev.key === "Escape") d.querySelector("summary").focus();
      else if (ev.key || d.contains(ev.target)) return;
      d.open = false;
    });
  };
  document.addEventListener("click", menus);
  document.addEventListener("keydown", menus);

  // A form shows it's working at once, and a second tap doesn't send it
  // again.
  document.addEventListener("submit", function (ev) {
    var form = ev.target;
    if (ev.defaultPrevented) return;
    if (form.dataset.tick !== undefined) {
      ev.preventDefault();
      waiting.put(form.getAttribute("action"), { on: form.querySelector("button").value }, document.querySelector("[data-poll]").dataset.poll,
        form.parentNode.querySelector(".says").textContent);
      showWaiting();
      send();
      return;
    }
    if (form.dataset.adds !== undefined) {
      ev.preventDefault();
      var added = form.querySelector("input[name=text]");
      added.value = added.value.trim();
      if (!form.reportValidity()) return; // only spaces
      // The key is for the app to know it by if it's sent twice.
      var adds = Object.assign(Object.fromEntries(new FormData(form)), { key: Date.now() + Math.random().toString(36).slice(2) });
      waiting.add(form.getAttribute("action"), adds, form.dataset.lost, document.querySelector("[data-poll]").dataset.poll, adds.text);
      form.reset();
      showWaiting();
      var list = document.getElementById(form.dataset.adds);
      if (list) list.lastElementChild.scrollIntoView({ block: "nearest" });
      send();
      return;
    }
    if (form.dataset.sent) {
      ev.preventDefault();
      if (form.dataset.autosave !== undefined) form.dataset.again = "1";
      return;
    }
    form.dataset.sent = "1";
    busy(ev.submitter, true);
    root.classList.add("loading");
    if (form.method === "post" && form.dataset.native !== undefined) {
      // The copy of this page the browser keeps for Back will be out of
      // date: pageshow draws it again.
      try {
        sessionStorage.setItem("changed", String(Date.now()));
      } catch (e) {}
    } else if (form.method === "post" && window.fetch) {
      ev.preventDefault();
      post(form, ev.submitter);
    }
  });

  // A photo is sent as large as the app keeps them, and no larger: a phone
  // takes them several times that. One the browser can't read is sent as
  // it is, for the server to say so.
  var paint = function (file, size) {
    return createImageBitmap(file).then(function (img) {
      var c = document.createElement("canvas"), on = c.getContext("2d");
      size(c, img);
      on.imageSmoothingQuality = "high";
      var k = Math.max(c.width / img.width, c.height / img.height);
      on.fillStyle = "#fff"; // behind what's see-through, or a JPEG has it black
      on.fillRect(0, 0, c.width, c.height);
      on.drawImage(img, (c.width - img.width * k) / 2, (c.height - img.height * k) / 2, img.width * k, img.height * k);
      img.close();
      return c;
    });
  };
  var smaller = function (file) {
    if (!(file instanceof File) || file.size < 500000 || !window.createImageBitmap) return Promise.resolve(file);
    return paint(file, function (c, img) {
      var k = Math.min(1, 1600 / Math.max(img.width, img.height));
      c.width = Math.round(img.width * k);
      c.height = Math.round(img.height * k);
    }).then(function (c) {
      return new Promise(function (done) {
        c.toBlob(function (b) { done(b && b.size < file.size ? b : file); }, "image/jpeg", 0.9);
      });
    }).catch(function () { return file; });
  };
  each(document.querySelectorAll("input[data-picked]"), function (input) {
    var box = document.getElementById(input.dataset.picked), last;
    var show = function () {
      var now = last = {};
      box.replaceChildren();
      // One at a time: a phone has little memory for them all.
      Array.from(input.files).reduce(function (before, file) {
        return before.then(function () {
          return now === last && paint(file, function (c) { c.width = c.height = 208; });
        }).then(function (c) {
          if (now !== last) return; // others were picked meanwhile
          c.setAttribute("role", "img");
          c.setAttribute("aria-label", file.name);
          box.append(c);
        }).catch(function () {});
      }, Promise.resolve());
    };
    input.addEventListener("change", show);
    if (input.files.length) show(); // the browser remembered them
  });

  // body is what a form sends.
  var body = function (form, data) {
    if (form.enctype !== "multipart/form-data") return Promise.resolve(new URLSearchParams(data));
    var parts = Array.from(data.entries()), out = new FormData();
    // One at a time here too.
    return parts.reduce(function (before, part) {
      return before.then(function () { return smaller(part[1]); }).then(function (v) {
        if (v instanceof Blob) out.append(part[0], v, "photo");
        else out.append(part[0], v);
      });
    }, Promise.resolve()).then(function () { return out; });
  };

  // say floats a toast that something went wrong.
  function say(text) {
    var t = document.createElement("div");
    t.className = "toast";
    t.dataset.hook = "toast";
    t.setAttribute("role", "alert");
    var s = document.createElement("span");
    s.textContent = text;
    t.append(s);
    document.querySelector("main").append(t); // over a toast that's there
    float(t);
  }

  // post sends a form and goes where the server says, as posting it would,
  // except that the browser's history doesn't grow: a page that posts to
  // itself is drawn again where it was. Any other answer (a field to fix,
  // an error) is a page, shown in place.
  function post(form, button) {
    var data = new FormData(form);
    if (button && button.name) data.append(button.name, button.value);
    posting = true;
    shown = asked; // the looks under way don't count, also those stopped here:
    takers.forEach(function (look) { look.abort(); }); // their answer would take this form's toast
    takers = [];
    files(form, false); // others picked meanwhile would hide what became of these
    body(form, data).then(function (sent) {
      return fetch(form.getAttribute("action") || location.href, {
        method: "POST", credentials: "same-origin", headers: { "Niuet-Go": "1" }, body: sent,
      });
    }).then(function (r) {
      try {
        sessionStorage.setItem("changed", String(Date.now()));
      } catch (e) {}
      var path = new URL(form.getAttribute("action") || "", location.href).pathname;
      if (form.dataset.again) {
        // It changed while it was being sent. What's saved so far shows
        // where it's read, also if the rest can't be sent.
        var rest = function () {
          delete form.dataset.again;
          delete form.dataset.sent;
          form.requestSubmit();
        };
        return outdate([path]).then(rest, rest);
      }
      var to = r.headers.get("Niuet-Go");
      // An error, or an answer that isn't the app's (the proxy's, while the
      // app starts again), wouldn't leave anything of what was written.
      if (!to && (r.status >= 500 || !/^text\/html/.test(r.headers.get("Content-Type")))) throw r;
      if (to) {
        // What was changed shows where it goes too: a note of a recipe's
        // has an address of its own.
        to = new URL(to, location.href);
        var on = go.bind(null, to);
        return outdate([path, to.pathname]).then(on, on);
      }
      return r.text().then(function (page) {
        document.open();
        document.write(pages.createHTML(page));
        document.close();
      });
    }).catch(function (err) {
      posting = false;
      delete form.dataset.again;
      each(form.querySelectorAll("[data-save]"), function (b) {
        b.hidden = false; // to try again
      });
      ready(form, button);
      say(document.body.dataset[err instanceof Response ? "failed" : "offline"]);
    });
  }

  // files lets photos be picked in a form, or not.
  function files(form, on) {
    each(form.querySelectorAll("input[type=file]"), function (input) { input.disabled = !on; });
  }

  // outdate has the worker let go of the pages read ahead that changes at
  // these paths may show in (under in sw.js), and is done when it has:
  // the app's worker, as after a hard reload the page has none of its own.
  function outdate(paths) {
    var worker = navigator.serviceWorker;
    if (!worker) return Promise.resolve();
    return worker.getRegistration().then(function (reg) {
      if (!reg || !reg.active) return;
      return new Promise(function (done) {
        var gone = new MessageChannel();
        gone.port1.onmessage = done;
        setTimeout(done, 1000); // one that can't be started doesn't stop anyone
        reg.active.postMessage({ changed: paths }, [gone.port2]);
      });
    });
  }

  // ready lets a form be sent again.
  function ready(form, button) {
    delete form.dataset.sent;
    files(form, true);
    busy(button, false);
    root.classList.remove("loading");
  }

  // An address may have a name after its number, or not: "/2-stew", "/2".
  // Going to a part of the page there is keeps what it's showing.
  function go(to) {
    var bare = function (p) { return p.replace(/\/(\d+)-[^/]*/g, "/$1"); };
    if (to.pathname !== location.pathname && bare(to.pathname) === bare(location.pathname)) {
      to = new URL(location.pathname + (to.hash ? location.search : to.search) + to.hash, location.href);
      if (to.search !== location.search) {
        location.replace(to.href);
        return;
      }
    }
    if (to.pathname !== location.pathname || to.search !== location.search) {
      location.assign(to.href);
      return;
    }
    if (to.hash) history.replaceState(history.state, "", to.href);
    location.reload();
  }

  // Back to a page the browser kept as it was left: nothing is loading,
  // and if something was saved since, it's drawn again.
  var drawn = Date.now();
  window.addEventListener("pageshow", function (ev) {
    if (!ev.persisted) return;
    var changed = 0;
    try {
      changed = Number(sessionStorage.getItem("changed"));
    } catch (e) {}
    if (changed > drawn) {
      location.reload();
      return;
    }
    root.classList.remove("loading");
    each(document.querySelectorAll("form[data-sent]"), function (f) {
      delete f.dataset.sent;
      files(f, true);
    });
    each(document.querySelectorAll(".busy"), function (b) {
      busy(b, false);
    });
  });

  // Settings save as they change; their Save button is for pages without
  // JavaScript. Saving draws the page again: whoever goes through them with
  // the keyboard is put back where they were.
  each(document.querySelectorAll("form[data-autosave]"), function (form) {
    each(form.querySelectorAll("[data-save]"), function (b) {
      b.hidden = true;
    });
    form.addEventListener("change", function (ev) {
      if (!form.reportValidity()) return;
      try {
        if (ev.target.matches(":focus-visible")) sessionStorage.setItem("focus", ev.target.name);
      } catch (e) {}
      form.requestSubmit();
    });
    try {
      var was = sessionStorage.getItem("focus");
      sessionStorage.removeItem("focus");
      var last = was && form.querySelector('[name="' + CSS.escape(was) + '"]:checked');
      if (last) last.focus();
    } catch (e) {}
  });

  // Notifications are on if this browser has an address for them that the
  // server knows. It's told of it again each day, and wherever they can be
  // turned on: the browser may have changed it, or they may have been
  // turned off from another device.
  // An iPad's browser says it's a Mac's.
  var tablet = /Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1;
  var tell = function (sub, was) {
    var keys = sub.toJSON().keys;
    var form = { endpoint: sub.endpoint, p256dh: keys.p256dh, auth: keys.auth, origin: location.origin };
    if (was) form.was = was;
    if (tablet) form.kind = "ipad";
    return fetch("/settings/devices", { method: "POST", credentials: "same-origin", body: new URLSearchParams(form) }).then(function (r) {
      if (r.status === 404 && was) {
        localStorage.removeItem("push");
        return sub.unsubscribe().then(function () { return false; });
      }
      if (!r.ok) throw new Error(r.status);
      try {
        localStorage.setItem("push", JSON.stringify({ at: sub.endpoint, on: new Date().toDateString() }));
      } catch (e) {} // full: they're on, and offered again
      return true;
    });
  };
  // How it stands in this browser, once it's known, and what shows it.
  var stands = "";
  var bell = function (says) {
    stands = says;
    each(document.querySelectorAll("[data-push]"), function (e) {
      var shows = says && e.querySelector(says === "button" ? "button" : '[data-push-says="' + says + '"]');
      e.hidden = !shows;
      e.querySelector("button").hidden = says !== "button" && says !== "failed";
      each(e.querySelectorAll("[data-push-says]"), function (p) { p.hidden = p !== shows; });
    });
  };
  // learn finds out how it stands, where that can be known. Once: the first
  // page that offers them may have been swapped in.
  var learn = function () {};
  var offerBells = function (within) {
    if (!within.querySelector("[data-push]")) return;
    bell(stands);
    learn();
  };
  if ("serviceWorker" in navigator && "PushManager" in window && "Notification" in window) {
    var known = {};
    try {
      known = JSON.parse(localStorage.getItem("push")) || {};
    } catch (e) {}
    learn = function () {
      learn = function () {};
      navigator.serviceWorker.ready.then(function (r) { return r.pushManager.getSubscription(); }).then(function (sub) {
        if (Notification.permission === "denied") return bell("denied");
        if (!sub || !known.at) return bell("button");
        return tell(sub, known.at).then(function (on) {
          bell(on ? "" : "button");
          if (on && sub.endpoint !== known.at) announceAgain();
        });
      }).catch(function () {}); // without signal: it's told later
    };
    if (document.querySelector("[data-push]") || known.at && known.on !== new Date().toDateString()) learn();
    document.addEventListener("click", function (ev) {
      var button = ev.target.closest && ev.target.closest("[data-push] button");
      if (!button) return;
      busy(button, true);
      // Asked at once: Safari only lets a tap ask.
      Notification.requestPermission().then(function (may) {
        if (may !== "granted") return bell(may === "denied" ? "denied" : "button");
        return navigator.serviceWorker.ready.then(function (r) {
          return r.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: button.closest("[data-push]").dataset.push });
        }).then(function (sub) { return tell(sub); }).then(function () {
          bell("");
          announceAgain();
          if (document.querySelector("#notifications")) location.reload(); // which lists it
        });
      }).catch(function () { bell("failed"); }).then(function () { busy(button, false); });
    });
  } else if (tablet || /iPhone|iPad/.test(navigator.userAgent)) {
    bell("home");
  }

  if ("serviceWorker" in navigator) {
    // The other lists are a tap away in the shop too. On the first visit
    // there's nobody to keep them until the worker is ready.
    var near = function () {
      each(document.querySelectorAll("[data-near] a:not([aria-current])"), function (a) {
        fetch(a.href, { credentials: "same-origin" }).catch(function () {});
      });
    };
    if (navigator.serviceWorker.controller) near();
    else navigator.serviceWorker.addEventListener("controllerchange", near, { once: true });
    navigator.serviceWorker.register(pages.createScriptURL("/sw.js"), { updateViaCache: "none" }).catch(function () {});
  }
})();
