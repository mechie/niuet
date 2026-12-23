package e2e

import (
	"testing"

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

func TestRestoreVersion(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking/r/2/versions")
	s.tapToLoad(`[data-hook=version]:last-child form button`)
	s.wantText(`a[href$="/versions"] strong`, "Version 3")
	s.tapToLoad(`[data-hook=toast] button`)
	s.wantText(`a[href$="/versions"] strong`, "Version 2")
}
