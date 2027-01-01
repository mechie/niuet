package e2e

import (
	"context"
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// A list with JavaScript and without: add, tick, clear, bring back.
func TestShoppingList(t *testing.T) {
	for name, opts := range map[string][]option{"js": {seeded}, "no js": {seeded, withoutJS}} {
		t.Run(name, func(t *testing.T) {
			s := start(t, opts...)
			s.open("/cooking")
			s.tapToLoad(`nav.tabs a[href="/lists"]`)
			s.wantText("h1", "Market")
			open := s.count(`#items ul:not(.ticked) li`)
			step(s, "add an item", chromedp.SendKeys(chromedp.CSS(`#add input`), "Oat milk"+kb.Enter))
			s.eventually("the new item", s.shows(fmt.Sprintf(`#items ul:not(.ticked) li:nth-child(%d)`, open+1)))
			s.eventually("it's on the list, and not just on its way", s.shows(`#items ul:not(.ticked) [aria-label="Tick Oat milk"]`))
			s.tap(`#items ul:not(.ticked) [aria-label="Tick Oat milk"]`)
			s.eventually("it's ticked", s.shows(`#items .ticked [aria-label="Untick Oat milk"]`))
			s.open("/lists/1")
			s.tap(`[data-hook=list-menu] summary`)
			s.tapToLoad(`form[action$="/clear"] button`)
			if n := s.count(`#items .ticked li`); n != 0 {
				t.Errorf("%d still ticked", n)
			}
			s.tapToLoad(`[data-hook=toast] button`)
			s.wantText(`#items .ticked li a`, "Oat milk")
		})
	}
}

// The menu says which order a list is in, and changes it.
func TestListsOrder(t *testing.T) {
	for name, opts := range map[string][]option{"js": {seeded}, "nojs": {seeded, withoutJS}} {
		t.Run(name, func(t *testing.T) {
			s := start(t, opts...)
			s.open("/lists/1")
			first := `#open li:first-child a`
			s.wantText(first, "White miso") // nobody has found it yet
			s.tap(`[data-hook=list-menu] summary`)
			s.tapToLoad(`[data-hook=list-menu] [value=added]`)
			s.wantText(first, "Tomatoes")
			if n := s.count(`[value=added][aria-pressed=true]`); n != 1 {
				t.Error("the menu doesn't say so")
			}
			s.tapToLoad(`[data-hook=toast] button`)
			s.wantText(first, "White miso")
		})
	}
}

// Ticking what the kitchen is out of says so, and its Undo takes back both.
func TestListsBought(t *testing.T) {
	for name, opts := range map[string][]option{"js": {seeded}, "no js": {seeded, withoutJS}} {
		t.Run(name, func(t *testing.T) {
			s := start(t, opts...)
			s.open("/lists/1")
			s.tap(`#items [aria-label="Tick White miso"]`)
			s.eventually("it's ticked", s.shows(`#items [aria-label="Untick White miso"]`))
			s.wantText(`[data-hook=toast] span`, "White miso is back in the kitchen")
			s.tapToLoad(`[data-hook=toast] button`)
			s.eventually("it's to buy again", s.shows(`#open [aria-label="Tick White miso"]`))
			s.open("/cooking/kitchen")
			if s.count(`form:has(input[name=was][value="White miso"]) button[name=out][value=no]`) != 1 {
				t.Error("the kitchen still has it")
			}
		})
	}
}

// Two pages asked for at once may both have the toast: it's shown once.
func TestListsBoughtOnce(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	step(s, "answer the next with the same page", chromedp.Evaluate[bool](`(() => {
		const real = window.fetch, said = document.documentElement.dataset;
		let first;
		said.times = 0;
		new MutationObserver((all) => all.forEach((m) => m.addedNodes.forEach((n) => {
			if (n.dataset && n.dataset.hook === "toast") said.times++;
		}))).observe(document.querySelector("main"), { childList: true });
		window.fetch = async (url, how) => {
			if (!(how && how.headers && how.headers["Niuet-Toast"])) return real(url, how);
			const r = await real(url, how);
			if (first) {
				said.again = "yes";
				return first.clone();
			}
			if (r.ok) first = r.clone();
			return r;
		};
		return true;
	})()`))
	s.tap(`#items [aria-label="Tick White miso"]`)
	s.eventually("it's said", s.shows(`[data-hook=toast]`))
	s.tap(`#items [aria-label="Tick Carrots"]`)
	s.eventually("it's answered again", s.shows(`[data-again]`))
	s.settle()
	if s.count(`[data-times="1"]`) != 1 { // it may have faded by now
		t.Error("it wasn't said once")
	}
}

// What the page asks for as a form is sent leaves the form's toast for the
// page it goes to.
func TestListsToastOfForm(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	step(s, "look as the form's answer comes", chromedp.Evaluate[bool](`(() => {
		const real = window.fetch;
		let looked;
		window.fetch = async (url, how) => {
			if (how && how.method === "POST" && url.endsWith("/clear")) {
				const r = await real(url, how);
				await new Promise((go) => { looked = go; window.dispatchEvent(new Event("online")); });
				return r;
			}
			if (how && how.headers && how.headers["Niuet-Open"]) {
				if (!looked) return new Response("", { status: 503 }); // so the tick isn't seen yet
				await (await real(url, how)).text();
				setTimeout(looked, 100);
				return new Response("", { status: 503 });
			}
			return real(url, how);
		};
		return true;
	})()`))
	s.tap(`#items [aria-label="Tick Carrots"]`)
	s.eventually("it's ticked", s.shows(`#items [aria-label="Untick Carrots"]`))
	s.tap(`[data-hook=list-menu] summary`)
	s.tapToLoad(`form[action$="/clear"] button`)
	s.eventually("it's said", s.shows(`[data-hook=toast]`))
}

// Nor does one that was under way before it, whose answer comes later.
func TestListsToastOfFormOverLook(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	step(s, "a slow look", chromedp.Evaluate[bool](`(() => {
		const real = window.fetch;
		let answered, looked;
		const form = new Promise((go) => { answered = go; });
		window.fetch = async (url, how) => {
			if (how && how.method === "POST" && url.endsWith("/clear")) {
				const r = await real(url, how);
				answered();
				await looked;
				return r;
			}
			if (how && how.headers && how.headers["Niuet-Toast"] && !looked) {
				looked = form.then(() => real(url, how)).then((r) => r.text()).catch(() => {});
				document.body.dataset.looking = "";
				await looked;
				throw new TypeError("too late");
			}
			return real(url, how);
		};
		return true;
	})()`))
	s.tap(`#items [aria-label="Tick Carrots"]`)
	s.eventually("it's looking", s.shows(`body[data-looking]`))
	s.tap(`[data-hook=list-menu] summary`)
	s.tapToLoad(`form[action$="/clear"] button`)
	s.eventually("the form's is said", s.shows(`[data-hook=toast]`))
}

// If that form can't be sent, what the tick did is still said.
func TestListsToastAfterFailedForm(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	step(s, "look as a form fails", chromedp.Evaluate[bool](`(() => {
		const real = window.fetch;
		let looked;
		window.fetch = async (url, how) => {
			if (how && how.method === "POST" && url.endsWith("/clear")) {
				await new Promise((go) => setTimeout(go, 200)); // the finger has left the screen
				await new Promise((go) => { looked = go; window.dispatchEvent(new Event("online")); });
				throw new TypeError("no signal");
			}
			if (how && how.headers && how.headers["Niuet-Open"]) {
				if (!looked) return new Response("", { status: 503 }); // so the tick isn't seen yet
				setTimeout(looked, 500);
			}
			return real(url, how);
		};
		return true;
	})()`))
	s.tap(`#items [aria-label="Tick White miso"]`)
	s.eventually("it's ticked", s.shows(`#items [aria-label="Untick White miso"]`))
	s.tap(`[data-hook=list-menu] summary`)
	s.tap(`form[action$="/clear"] button`)
	s.eventually("the tick is said", s.shows(`[data-hook=toast] form`))
}

// Also if the look that asked for it was still being answered.
func TestListsToastAfterFailedFormOverLook(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	step(s, "a slow answer to a look", chromedp.Evaluate[bool](`(() => {
		const real = window.fetch;
		let failed, looked;
		const form = new Promise((go) => { failed = go; });
		window.fetch = async (url, how) => {
			if (how && how.method === "POST" && url.endsWith("/clear")) {
				setTimeout(failed, 200);
				throw new TypeError("no signal");
			}
			const r = await real(url, how);
			if (how && how.headers && how.headers["Niuet-Toast"] && !looked) {
				looked = true;
				const text = await r.text();
				r.text = () => new Promise((go, no) => {
					how.signal.addEventListener("abort", () => no(how.signal.reason));
					form.then(() => go(text));
					document.body.dataset.looking = "";
				});
			}
			return r;
		};
		return true;
	})()`))
	s.tap(`#items [aria-label="Tick White miso"]`)
	s.eventually("it's looking", s.shows(`body[data-looking]`))
	s.tap(`[data-hook=list-menu] summary`)
	s.tap(`form[action$="/clear"] button`)
	s.eventually("the tick is said", s.shows(`[data-hook=toast] form`))
}

// What one person does shows on the other's open list.
func TestListsShared(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	other := s.as(otherLogin)
	other.open("/lists/1")
	before := step(s, "history", chromedp.Evaluate[int](`history.length`))
	other.tap(`#items [aria-label="Tick Carrots"]`)
	other.eventually("it's ticked", other.shows(`#items .ticked [aria-label="Untick Carrots"]`))
	s.eventually("it's ticked here too", s.shows(`#items .ticked [aria-label="Untick Carrots"]`))
	if after := step(s, "history", chromedp.Evaluate[int](`history.length`)); after != before {
		t.Errorf("the history went from %d to %d pages", before, after)
	}
	// The field stays ready for the next.
	for _, text := range []string{"Oat milk", "Figs"} {
		step(s, "add "+text, chromedp.SendKeys(chromedp.CSS(`#add input`), text+kb.Enter))
		s.eventually(text+" is on it", s.shows(`#items [aria-label="Tick `+text+`"]`))
	}
	other.eventually("they're there too", other.shows(`#items [aria-label="Tick Figs"]`))
}

// holdAnswer has the page ask for what's new, and keeps the answer from it
// until releaseAnswer.
func (s *session) holdAnswer() {
	s.t.Helper()
	step(s, "hold the next answer back", chromedp.Evaluate[bool](`(() => {
		const real = window.fetch;
		window.fetch = async (url, how) => {
			if (how && how.method === "POST") return real(url, how);
			window.fetch = real;
			const answer = await real(url, how);
			window.held = true;
			return (await new Promise((go) => { window.release = go; })) || answer;
		};
		window.dispatchEvent(new Event("online"));
		return true;
	})()`))
	s.eventually("the answer is held", func(ctx context.Context) bool {
		held, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`window.held === true`))
		return err == nil && held
	})
}

// releaseAnswer gives the page its answer, or the one that as makes, once
// a tap just made is over: till then the page wouldn't use it.
func (s *session) releaseAnswer(as string) {
	s.t.Helper()
	step(s, "the late answer", chromedp.Evaluate[bool](`new Promise((r) => setTimeout(() => { window.release(`+as+`); setTimeout(r, 300, true); }, 100))`, chromedp.EvalAwaitPromise))
}

// What the page asked for before a tick was sent, and comes after, doesn't
// undo the tick on the screen.
func TestListsLateAnswer(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	s.holdAnswer()
	s.tap(`#items [aria-label="Tick Carrots"]`)
	const ticked = `#items .ticked [aria-label="Untick Carrots"]`
	s.eventually("it's ticked", s.shows(ticked))
	s.releaseAnswer("")
	if s.count(ticked) != 1 {
		t.Error("the late answer took the tick back")
	}
}

// One from while the list was deleted doesn't draw the page again once a
// newer one has shown that it's back.
func TestListsLateGone(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	step(s, "type", chromedp.SendKeys(chromedp.CSS(`#add input`), "Oat mi"))
	s.holdAnswer()
	other := s.as(otherLogin)
	other.open("/lists/1")
	other.tap(`#items [aria-label="Tick Carrots"]`)
	s.eventually("a newer answer", s.shows(`#items .ticked [aria-label="Untick Carrots"]`))
	step(s, "mark the page", chromedp.Evaluate[bool](`window.same = true`))
	s.releaseAnswer(`new Response("", { status: 404 })`)
	if !step(s, "look for the mark", chromedp.Evaluate[bool](`window.same === true && document.querySelector("#add input").value === "Oat mi"`)) {
		t.Error("the late answer drew the page again")
	}
}

// What's typed while an item is being added stays, for the next.
func TestListsTypeOn(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	step(s, "hold what's sent", chromedp.Evaluate[bool](`(() => {
		const real = fetch, go = new Promise((r) => { window.release = r; });
		window.fetch = async (u, o) => { if (o && o.method === "POST") await go; return real(u, o); };
		return true;
	})()`))
	step(s, "add", chromedp.SendKeys(chromedp.CSS(`#add input`), "Oat milk\r"))
	step(s, "type the next", chromedp.SetValue(chromedp.CSS(`#add input`), "Fi"))
	s.releaseAnswer("")
	s.eventually("the first is added", s.shows(`#items [aria-label="Tick Oat milk"]`))
	if v := step(s, "the field", chromedp.Value(chromedp.CSS(`#add input`))); v != "Fi" {
		t.Errorf("the next has %q", v)
	}
	step(s, "add it", chromedp.SendKeys(chromedp.CSS(`#add input`), "gs\r"))
	s.eventually("the next is added", s.shows(`#items [aria-label="Tick Figs"]`))
	s.eventually("the field is empty", func(context.Context) bool {
		return step(s, "the field", chromedp.Value(chromedp.CSS(`#add input`))) == ""
	})
}

// An answer from when there was signal doesn't hide that there's none and a
// tick is waiting.
func TestListsUnsentStays(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	s.holdAnswer()
	s.offline(func() {
		s.tap(`#items [aria-label="Tick Carrots"]`)
		s.eventually("it says there's no signal", s.shows(`[data-unsent]`))
		s.releaseAnswer("")
		if s.count(`[data-unsent]:not([hidden])`) != 1 {
			t.Error("the late answer hid that there's no signal")
		}
	})
	s.eventually("it's sent after", s.shows(`#items .ticked [aria-label="Untick Carrots"]`))
}

// What's added shows, also while it waits behind a tick that can't be sent.
func TestListsAddWithTickWaiting(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	step(s, "ticks don't arrive", chromedp.Evaluate[bool](`(() => {
		const real = fetch;
		window.fetch = (u, o) => (String(u).endsWith("/tick") ? Promise.reject(new TypeError("no signal")) : real(u, o));
		return true;
	})()`))
	s.tap(`#items [aria-label="Tick Carrots"]`)
	s.eventually("it says there's no signal", s.shows(`[data-unsent]:not([hidden])`))
	step(s, "add", chromedp.SendKeys(chromedp.CSS(`#add input`), "Oat milk\r"))
	s.eventually("it's there", s.shows(`#open [data-late]`))
	if s.count(`#items [aria-label="Untick Carrots"]`) != 1 || s.count(`[data-unsent]:not([hidden])`) != 1 {
		t.Error("what waits doesn't show any more")
	}
}

// One that was added and the page already has isn't shown twice, also when
// it says more than its name there.
func TestListsAddReminded(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/5")
	twice := step(s, "what waits", chromedp.Evaluate[int](`(() => {
		const text = document.querySelector("#open li:has(.due) .says").textContent, key = "waiting:1:x";
		localStorage.setItem(key, JSON.stringify({ url: "/lists/5/items", body: { text }, about: niuetSends.fold(text), page: "/lists/5", at: 1, done: true }));
		dispatchEvent(new StorageEvent("storage", { key }));
		return document.querySelectorAll("#open [data-late]").length;
	})()`))
	if twice != 0 {
		t.Error("what was added is there twice")
	}
}

// In the shop, without signal: the lists open, and what's ticked is sent
// when there's signal again, even if the app was closed meanwhile.
func TestListsOffline(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	s.eventually("the service worker to be there", func(ctx context.Context) bool {
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`navigator.serviceWorker.controller !== null`))
		return err == nil && ok
	})
	s.open("/lists/1")
	s.eventually("the other lists to be kept", func(ctx context.Context) bool {
		n, err := chromedp.Run(ctx, chromedp.Evaluate[int](`caches.open("niuet-pages").then(c => c.keys()).then(k => k.length)`, chromedp.EvalAwaitPromise))
		return err == nil && n == 5
	})
	s.offline(func() {
		s.tap(`#items [aria-label="Tick Carrots"]`)
		s.eventually("it's ticked", s.shows(`#items [aria-label="Untick Carrots"]`))
		s.eventually("it says there's no signal", s.shows(`[data-unsent]`))
		s.open("/lists")
		s.wantText("h1", "Market")
		s.eventually("still ticked", s.shows(`#items [aria-label="Untick Carrots"]`))
		s.tap(`#items [aria-label="Tick Tomatoes"]`)
		s.tap(`#items [aria-label="Untick Tomatoes"]`) // no, not that one
		for _, text := range []string{"Oat milk", "Fgis", "Figs"} {
			step(s, "add "+text, chromedp.SendKeys(chromedp.CSS(`#add input`), text+kb.Enter))
		}
		s.wantText(`#open li:last-child [data-text]`, "Figs")
		if n := s.count(`#open li:last-child .wait[aria-label="Not sent yet"] ~ button[aria-label="Don't add it: Figs"]`); n != 1 {
			t.Error("a screen reader isn't told what waits")
		}
		s.tap(`#open li:nth-last-child(2) button`) // no, not that either
		s.open("/lists/1")
		if n := s.count(`#open [data-late]`); n != 2 {
			t.Errorf("%d wait to be added, want 2", n)
		}
		s.open("/lists/2")
		s.wantText("h1", "Hardware store")
		s.open("/cooking")
		s.wantText("h1", "Can't reach home")
	})
	// From any page.
	s.open("/cooking")
	other := s.as(otherLogin)
	other.open("/lists/1")
	const ticked = `#items .ticked [aria-label="Untick Carrots"]`
	other.eventually("it's ticked for the other too", other.shows(ticked))
	// Sent isn't seen: the signal can go again before the list is.
	s.offline(func() {
		s.open("/lists/1")
		s.eventually("it's ticked still", s.shows(`#items [aria-label="Untick Carrots"]`))
		s.eventually("it says the list may be old", s.shows(`[data-unsent]:not([hidden])`))
		// One that was added and the page already has isn't shown twice.
		step(s, "something sent as the app was closed", chromedp.Evaluate[bool](`localStorage.setItem("waiting:1:x", JSON.stringify(
			{url: "/lists/1/items", body: {text: "Tomatoes"}, about: "tomatoes", page: "/lists/1", at: 1, done: true})), true`))
		s.open("/lists/1")
		s.eventually("it says so again", s.shows(`[data-unsent]:not([hidden])`))
		if twice := step(s, "what waits", chromedp.Evaluate[bool](`[...document.querySelectorAll("[data-late]")].some(l => l.textContent.includes("Tomatoes"))`)); twice {
			t.Error("what was added is there twice")
		}
	})
	other.eventually("what was added is there", other.shows(`#open [aria-label="Tick Figs"]`))
	if n := other.count(`#open [aria-label="Tick Oat milk"]`) + 2*other.count(`#open [aria-label="Tick Fgis"]`); n != 1 {
		t.Errorf("the others added aren't as they should be: %d", n)
	}
	s.open("/lists/1")
	s.eventually("there's signal again", s.shows(`[data-unsent][hidden]`))
	s.wantText(`#items [value=yes][aria-label="Tick Tomatoes"]`, "")
	if s.count(ticked) != 1 {
		t.Error("the tick wasn't sent")
	}
}

// One added to a list that has gone meanwhile isn't lost without a word.
func TestListsAddRefused(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/2")
	other := s.as(otherLogin)
	s.offline(func() {
		step(s, "add an item", chromedp.SendKeys(chromedp.CSS(`#add input`), "Hinges"+kb.Enter))
		s.eventually("it's there", s.shows(`#open [data-late]`))
		other.open("/lists/2")
		other.tap(`[data-hook=list-menu] summary`)
		other.tapToLoad(`form[action$="/delete"] button`)
		s.expectError(s.base + "/lists/2/items")
	})
	s.open("/lists/1")
	s.wantText(`.toast`, "Hinges: It couldn't be added. That list may have been archived or deleted.")
}

// Nor when the page it was typed on goes with the list.
func TestListsAddRefusedWhereTyped(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/2")
	other := s.as(otherLogin)
	s.offline(func() {
		step(s, "add an item", chromedp.SendKeys(chromedp.CSS(`#add input`), "Hinges"+kb.Enter))
		s.eventually("it's there", s.shows(`#open [data-late]`))
		other.open("/lists/2")
		other.tap(`[data-hook=list-menu] summary`)
		other.tapToLoad(`form[action$="/delete"] button`)
		s.expectError(s.base+"/lists/2/items", s.base+"/lists/2")
	})
	s.eventually("the page says the list is gone, and what wasn't added", s.shows(`main:not(:has(#add)) .toast`))
	s.wantText(`.toast`, "Hinges: It couldn't be added. That list may have been archived or deleted.")
}

// What the other does with the list itself shows too, and what's being
// typed stays.
func TestListsKeepUp(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	step(s, "type", chromedp.SendKeys(chromedp.CSS(`#add input`), "Oat mi"))
	other := s.as(otherLogin)
	other.open("/lists/1/name")
	step(other, "rename it", chromedp.SetValue(chromedp.CSS(`[name=name]`), "Greengrocer"))
	other.tapToLoad(`button.primary`)
	s.eventually("its new name", s.shows(`#adding input[placeholder*="Greengrocer"]:focus`))
	s.wantText("h1", "Greengrocer")
	step(s, "type on", chromedp.SendKeys(chromedp.CSS(`#add input`), "lk"+kb.Enter))
	s.eventually("the new item", s.shows(`#items [aria-label="Tick Oat milk"]`))

	other.tap(`[data-hook=list-menu] summary`)
	other.tapToLoad(`form[action$="/archive"] button`)
	s.eventually("it's archived", s.shows(`#away form`))
	if s.count(`[data-hook=list-menu] form[action$="/archive"]`) != 0 {
		t.Error("its menu still offers to archive it")
	}
	if s.count(`#add`) != 0 {
		t.Error("an archived list still takes things")
	}
	other.open("/lists/1")
	other.tapToLoad(`#away button`)
	s.eventually("it's back", s.shows(`#add`))
}
