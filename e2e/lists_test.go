package e2e

import (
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
