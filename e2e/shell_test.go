package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

const (
	darkTheme = `label:has(input[name=theme][value=dark])`
	catalan   = `label:has(input[name=locale][value=ca])`
)

// A choice in Settings is saved as it's tapped, and stays.
func TestSettings(t *testing.T) {
	s := start(t, seeded)
	s.open("/")
	s.tapToLoad(`a[href="/settings"]`)
	if n := s.count("[data-save] button"); n != 0 && step(s, "the save button shows", chromedp.Evaluate[bool](
		`document.querySelector("[data-save]").getBoundingClientRect().height > 0`)) {
		t.Error("with JavaScript, Settings still asks to be saved")
	}
	s.tapToLoad(darkTheme)
	s.tapToLoad(catalan)
	s.wantText("h1", "Configuració")
	s.open("/history")
	if got := step(s, "theme", chromedp.Evaluate[string](`document.documentElement.dataset.theme + " " + document.documentElement.lang`)); got != "dark ca" {
		t.Errorf("another page is %q, want dark ca", got)
	}
	// The other person keeps theirs.
	o := s.as(otherLogin)
	o.open("/settings")
	o.wantText("h1", "Settings")
}

// The service worker starts, with the page it's there for: a page doesn't
// say so when it couldn't.
func TestServiceWorker(t *testing.T) {
	s := start(t, seeded)
	s.open("/")
	s.eventually("the service worker", func(ctx context.Context) bool {
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`navigator.serviceWorker.getRegistration().then((r) =>
			Boolean(r && r.active) && caches.match("/offline").then(Boolean))`, chromedp.EvalAwaitPromise))
		return err == nil && ok
	})
}

// A choice made while the last one is being saved is saved too.
func TestSettingsTwoAtOnce(t *testing.T) {
	s := start(t, seeded)
	s.open("/settings")
	step(s, "tapping two choices at once", chromedp.Evaluate[bool](
		`document.querySelector("input[value=dark]").click(), document.querySelector("input[value=ca]").click(), true`))
	s.eventually("both saved", s.shows(`html[lang=ca][data-theme=dark]`))
}

// Of two choices, the first is saved and the second isn't: what was read
// ahead is from before the first.
func TestSettingsSecondFails(t *testing.T) {
	s := start(t, seeded)
	s.open("/settings")
	step(s, "a page read ahead, and signal for one choice", chromedp.Evaluate[bool](`(async function () {
		await navigator.serviceWorker.ready;
		await (await caches.open("niuet-ahead")).put("/cooking/r/2", new Response("before"));
		var real = window.fetch;
		window.fetch = function () {
			window.fetch = function () { return Promise.reject(new TypeError("no signal")); };
			return real.apply(window, arguments);
		};
		document.querySelector("input[value=ca]").click();
		document.querySelector("input[value=dark]").click();
		return true;
	})()`, chromedp.EvalAwaitPromise))
	s.eventually("the save button to show", s.shows(`[data-save]:not([hidden]) button`))
	if n := step(s, "what's read ahead", chromedp.Evaluate[int](`caches.open("niuet-ahead").then((c) => c.keys()).then((k) => k.length)`, chromedp.EvalAwaitPromise)); n != 0 {
		t.Error("the page from before the change is still there")
	}
}

// Whoever goes through the choices with the keyboard stays where they were
// as each is saved, and a tap leaves nothing marked.
func TestSettingsKeyboard(t *testing.T) {
	s := start(t, seeded)
	s.open("/settings")
	focused := chromedp.Evaluate[string](`document.activeElement.name + " " + document.activeElement.value`)
	step(s, "tab to the themes", chromedp.Evaluate[bool](`document.querySelector("input[name=theme]:checked").focus(), true`))
	for _, want := range []string{"light", "dark"} {
		step(s, "the next theme", chromedp.KeyEvent(kb.ArrowRight))
		s.eventually("it's saved", s.shows(`html[data-theme=`+want+`]`))
		s.eventually("the page to be drawn", s.shows(`[data-save][hidden]`))
		if got := step(s, "focus", focused); got != "theme "+want {
			t.Errorf("the focus is on %q, want the %s theme", got, want)
		}
	}
	s.tapToLoad(catalan)
	if got := step(s, "focus", focused); strings.HasPrefix(got, "locale") {
		t.Errorf("after a tap the focus is on %q", got)
	}
}

// Without signal a choice isn't lost: Save shows, to try again. The page
// for no signal looks as the settings say.
func TestSettingsOffline(t *testing.T) {
	s := start(t, seeded)
	s.open("/settings")
	s.eventually("the service worker to be there", func(ctx context.Context) bool {
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`navigator.serviceWorker.controller !== null`))
		return err == nil && ok
	})
	s.offline(func() {
		s.tap(darkTheme)
		s.eventually("the save button to show", s.shows(`[data-save]:not([hidden]) button`))
	})
	s.tapToLoad(`[data-save] button`)
	s.eventually("it's saved", s.shows(`html[data-theme=dark]`))
	s.tapToLoad(catalan)
	s.eventually("the page for no signal to be in Catalan", func(ctx context.Context) bool {
		text, err := chromedp.Run(ctx, chromedp.Evaluate[string](`caches.match("/offline").then(r => r.text())`, chromedp.EvalAwaitPromise))
		return err == nil && strings.Contains(text, `lang="ca" data-theme="dark"`)
	})
}

// Without signal, trying again asks for the page that was wanted.
func TestOfflineTryAgain(t *testing.T) {
	s := start(t, seeded)
	s.open("/")
	s.eventually("the service worker to be there", func(ctx context.Context) bool {
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`navigator.serviceWorker.controller !== null`))
		return err == nil && ok
	})
	s.offline(func() {
		s.open("/history")
		s.eventually("the offline page", s.shows(`[data-hook=empty] a.button`))
	})
	s.tapToLoad(`[data-hook=empty] a.button`)
	if at := s.path(); at != "/history" || s.count("[data-hook=empty]") != 0 {
		t.Errorf("it went to %s", at)
	}
}

// Saving a form where it is leaves nothing to go back through.
func TestSettingsLeaveNoHistory(t *testing.T) {
	s := start(t, seeded)
	s.open("/")
	s.tapToLoad(`a[href="/settings"]`)
	before := step(s, "history", chromedp.Evaluate[int](`history.length`))
	s.tapToLoad(darkTheme)
	if after := step(s, "history", chromedp.Evaluate[int](`history.length`)); after != before {
		t.Errorf("the browser's history went from %d to %d pages", before, after)
	}
}

func TestSettingsWithoutJavaScript(t *testing.T) {
	s := start(t, seeded, withoutJS)
	s.open("/settings")
	s.tap(catalan)
	s.tapToLoad(`[data-save] button`)
	s.wantText("h1", "Configuració")
}

// The first page is drawn in the server's time zone, and drawn again in
// the device's.
func TestTimeZone(t *testing.T) {
	s := start(t, zones("UTC", "Pacific/Auckland"))
	s.open("/")
	s.eventually("the page in the device's zone", s.shows(`html[data-tz="Pacific/Auckland"]`))
}

// The app opens on the page it was left on, without signal too, if that's
// one it keeps.
func TestReopen(t *testing.T) {
	s := start(t, seeded)
	s.open("/notes/2")
	s.open("/")
	s.wantText("h1", "Weekend trip")
	s.open("/lists/2")
	s.eventually("the service worker to be there", func(ctx context.Context) bool {
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`navigator.serviceWorker.controller !== null`))
		return err == nil && ok
	})
	s.open("/lists/2")
	s.offline(func() {
		s.open("/")
		s.eventually("the list", s.shows(`body[data-at="/lists"]`))
		s.wantText("h1", "Hardware store")
	})
	// Nowhere to go without signal but where it was left before.
	s.open("/notes/2")
	s.offline(func() {
		s.open("/")
		s.eventually("the offline page", s.shows(`[data-art=asleep]`))
		time.Sleep(300 * time.Millisecond) // it would have gone by now
		if at := s.path(); at != "/" {
			t.Errorf("went to %s, which isn't kept", at)
		}
	})
	s.open("/")
	s.wantText("h1", "Weekend trip")
	// Signal that goes just after the server said where to: it's tried again.
	step(s, "have it say to go to a note", chromedp.Evaluate[bool](`(async () => {
		document.cookie = "at=%2Fnotes%2F3; Path=/";
		await fetch("/", { redirect: "manual" });
		return true;
	})()`, chromedp.EvalAwaitPromise))
	s.offline(func() {
		s.open("/notes/3")
		s.eventually("the offline page", s.shows(`[data-art=asleep]`))
	})
	s.open("/")
	if at := s.path(); at != "/notes/3" {
		t.Errorf("with signal again it opens on %s", at)
	}
	// A page someone went to and couldn't see isn't one to open on, not
	// even if it opened on that one before.
	s.open("/lists/2")
	s.offline(func() {
		for _, unseen := range []string{"/settings", "/notes/3"} {
			s.open(unseen)
			s.eventually("the offline page", s.shows(`[data-art=asleep]`))
		}
	})
	s.open("/")
	if at := s.path(); at != "/lists/2" {
		t.Errorf("after pages that couldn't be seen it opens on %s", at)
	}
	// A form that's refused is still where it was left.
	s.open("/notes/new")
	s.expectError(s.base + "/notes/new")
	s.tap(`button.primary`)
	s.eventually("why it's refused", s.shows(`[aria-invalid], .error`))
	s.open("/")
	if at := s.path(); at != "/notes/new" {
		t.Errorf("after a refused form it opens on %s", at)
	}
	step(s, "forget the page, not the tab", chromedp.Evaluate[string](`document.cookie = "at=; Path=/; Max-Age=0"`))
	s.open("/")
	s.eventually("the notes", s.shows(`body[data-at="/notes"]`))
}

// What's searched for is part of where it was left, and a page that's gone
// is tried once.
func TestReopenSwapped(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking")
	step(s, "search", chromedp.SendKeys(chromedp.CSS(`input[name=q]`), "chili"))
	s.eventually("the search in the address", func(ctx context.Context) bool {
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`location.search.includes("chili") && document.cookie.includes("chili")`))
		return err == nil && ok
	})
	// The page that's shown then says whether it's one to come back to.
	step(s, "have it say no", chromedp.Evaluate[bool](`(() => {
		const real = window.fetch;
		window.fetch = async (...args) => new Response((await (await real(...args)).text()).replace(/ data-at="[^"]*"/, ""));
		return true;
	})()`))
	step(s, "search on", chromedp.SendKeys(chromedp.CSS(`input[name=q]`), "x"))
	s.eventually("the new search in the address", func(ctx context.Context) bool {
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`location.search.includes("chilix")`))
		return err == nil && ok
	})
	if step(s, "read the cookie", chromedp.Evaluate[bool](`document.cookie.includes("chilix")`)) {
		t.Error("it's written down as where it was left")
	}

	step(s, "be on one that's gone", chromedp.Evaluate[string](`document.cookie = "at=%2Fnotes%2F999; Path=/"`))
	s.expectError(s.base + "/notes/999")
	step(s, "open it", chromedp.Navigate(s.base+"/notes/999"))
	s.eventually("it's forgotten", func(ctx context.Context) bool {
		ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`!document.cookie.includes("999")`))
		return err == nil && ok
	})
}
