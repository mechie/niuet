package e2e

import (
	"testing"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// The list follows what's typed, and the address with it, without a page
// of history for each letter.
func TestSearchRecipes(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking")
	before := step(s, "history", chromedp.Evaluate[int](`history.length`))
	step(s, "type in the search", chromedp.SendKeys(chromedp.CSS(`input[name=q]`), "noodles"))
	s.eventually("only the noodles", s.shows(`#found:has(li:only-child a[href*="peanut-noodles"])`))
	s.wantText(`body > [aria-live].unseen`, "One recipe")
	s.tapToLoad(`#filters a[href*="status=queued"]`)
	if got := s.path(); got != "/cooking?q=noodles&status=queued" {
		t.Errorf("the filter leads to %s", got)
	}
	step(s, "go back", chromedp.NavigateBack())
	s.eventually("the noodles again", s.shows(`#found a[href*="peanut-noodles"]`))
	if after := step(s, "history", chromedp.Evaluate[int](`history.length`)); after != before+1 {
		t.Errorf("the history went from %d to %d pages", before, after)
	}
}

// The last recipe may have gone since the page was opened.
func TestSearchNoneLeft(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking")
	step(s, "have none left", chromedp.Evaluate[bool](`(() => {
		const real = window.fetch;
		window.fetch = async (...args) => {
			await real(...args);
			return new Response('<nav id="filters" hidden></nav><div id="found"><p data-say hidden>None</p></div>');
		};
		return true;
	})()`))
	step(s, "type in the search", chromedp.SendKeys(chromedp.CSS(`input[name=q]`), "x"))
	s.eventually("no filters", s.shows(`#filters[hidden]:not(:has(a))`))
	s.wantText(`body > [aria-live].unseen`, "None")
}

func TestSearchWithoutJavaScript(t *testing.T) {
	s := start(t, seeded, withoutJS)
	s.open("/cooking")
	step(s, "type in the search", chromedp.SendKeys(chromedp.CSS(`input[name=q]`), "noodles"+kb.Enter))
	s.eventually("only the noodles", s.shows(`#found:has(li:only-child a[href*="peanut-noodles"])`))
}

// Making more changes the amounts where they are, and an amount tapped to
// the other system stays in it.
func TestScaleRecipe(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking/r/2")
	first := func() string { return s.text(`#ingredients button.other`) }
	if got := first(); got != "2 tbsp" {
		t.Fatalf("the oil is %s", got)
	}
	s.tap(`#ingredients button.other`)
	if got := first(); got != "30 ml" {
		t.Errorf("tapped, the oil is %s", got)
	}
	before := step(s, "history", chromedp.Evaluate[int](`history.length`))
	s.tap(`a[data-key=more]`)
	s.eventually("the amounts for 7", s.shows(`a[data-key=more][href*="for=8"]`))
	s.eventually("the button keeps the focus", s.shows(`a[data-key=more]:focus`))
	if got := first(); got != "35 ml" {
		t.Errorf("for 7, the oil is %s", got)
	}
	if got := s.path(); got != "/cooking/r/2-smoky-black-bean-chili?for=7&version=2" {
		t.Errorf("the address is %s", got)
	}
	s.tap(`#ingredients button.other`)
	if got := first(); got != "2⅓ tbsp" {
		t.Errorf("tapped back, the oil is %s", got)
	}
	if after := step(s, "history", chromedp.Evaluate[int](`history.length`)); after != before {
		t.Errorf("the history went from %d to %d pages", before, after)
	}
}

// Two taps count twice, even before the first is answered, and at the
// fewest the focus goes to the way back.
func TestScaleQuickly(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking/r/2?for=6")
	step(s, "tap twice", chromedp.Evaluate[bool](`(() => { const a = document.querySelector("a[data-key=more]"); a.click(); a.click(); return true; })()`))
	s.eventually("the amounts for 8", s.shows(`a[data-key=more][href*="for=9"]`))
	s.wantText(`body > [aria-live].unseen`, "Serves 8")
	// What was focused meanwhile keeps the focus.
	step(s, "tap, and focus an amount", chromedp.Evaluate[bool](`(() => { document.querySelector("a[data-key=more]").click(); document.querySelectorAll("#ingredients button.other")[1].focus(); return true; })()`))
	focused := step(s, "which one", chromedp.Evaluate[string](`document.activeElement.dataset.key`))
	s.eventually("the amounts for 9", s.shows(`a[data-key=more][href*="for=10"]`))
	s.eventually("the amount keeps the focus", s.shows(`#ingredients button.other[data-key="`+focused+`"]:focus`))

	s.open("/cooking/r/2?for=2")
	step(s, "make less with the keyboard", chromedp.SendKeys(chromedp.CSS(`a[data-key=fewer]`), kb.Enter))
	s.eventually("nothing less than 1, and the focus on more", s.shows(`#ingredients:not(:has(a[data-key=fewer])) a[data-key=more]:focus`))
}

// A filter tapped before the list has followed keeps what was typed.
func TestFilterWhileTyping(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking")
	step(s, "type and tap", chromedp.WaitEvent(page.LoadEventFired, nil, chromedp.Evaluate[bool](`(() => {
		const q = document.querySelector("input[name=q]");
		q.value = "noodles";
		q.dispatchEvent(new Event("input", { bubbles: true }));
		document.querySelector('#filters a[href*="status=queued"]').click();
		return true;
	})()`)))
	if got := s.path(); got != "/cooking?status=queued&q=noodles" {
		t.Errorf("the filter leads to %s", got)
	}

	// However long that page takes, the search doesn't come first.
	s.open("/cooking")
	if first := step(s, "tap a filter of a slow page", chromedp.Evaluate[bool](`(async () => {
		const q = document.querySelector("input[name=q]");
		q.value = "noodles";
		q.dispatchEvent(new Event("input", { bubbles: true }));
		addEventListener("click", (ev) => ev.preventDefault());
		document.querySelector('#filters a[href*="status=queued"]').click();
		await new Promise((done) => setTimeout(done, 600));
		return location.search !== "";
	})()`, chromedp.EvalAwaitPromise)); first {
		t.Error("the search went on")
	}
}

func TestRestoreVersion(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking/r/2/versions")
	s.tapToLoad(`[data-hook=version]:last-child form button`)
	s.wantText(`a[href$="/versions"] strong`, "Version 3")
	s.tapToLoad(`[data-hook=toast] button`)
	s.wantText(`a[href$="/versions"] strong`, "Version 2")
}
