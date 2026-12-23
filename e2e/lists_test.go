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
			s.wantText(`#items ul:not(.ticked) li:last-child a`, "Oat milk")
			s.tap(`#items ul:not(.ticked) li:last-child button`)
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

// What the page asked for before a tick was sent, and comes after, doesn't
// undo the tick on the screen.
func TestListsLateAnswer(t *testing.T) {
	s := start(t, seeded)
	s.open("/lists/1")
	step(s, "hold the next answer back", chromedp.Evaluate[bool](`(() => {
		const real = window.fetch;
		window.fetch = async (url, how) => {
			const answer = await real(url, how);
			if (!(how && how.method === "POST")) {
				window.fetch = real;
				window.held = true;
				await new Promise((go) => { window.release = go; });
			}
			return answer;
		};
		window.dispatchEvent(new Event("online"));
		return true;
	})()`))
	s.eventually("the answer is held", func(ctx context.Context) bool {
		held, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`window.held === true`))
		return err == nil && held
	})
	s.tap(`#items [aria-label="Tick Carrots"]`)
	const ticked = `#items .ticked [aria-label="Untick Carrots"]`
	s.eventually("it's ticked", s.shows(ticked))
	step(s, "the late answer", chromedp.Evaluate[bool](`(window.release(), new Promise((r) => setTimeout(r, 300, true)))`, chromedp.EvalAwaitPromise))
	if s.count(ticked) != 1 {
		t.Error("the late answer took the tick back")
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
		return err == nil && n == 4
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
	s.open("/lists/1")
	s.wantText(`#items [value=yes][aria-label="Tick Tomatoes"]`, "")
	if s.count(ticked) != 1 {
		t.Error("the tick wasn't sent")
	}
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
	if s.count(`#add`) != 0 {
		t.Error("an archived list still takes things")
	}
	other.open("/lists/1")
	other.tapToLoad(`#away button`)
	s.eventually("it's back", s.shows(`#add`))
}
