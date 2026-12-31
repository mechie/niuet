package e2e

import (
	"context"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// What's in a recipe, from its row of icons and a person's check to
// leaving it out of the list.
func TestIcons(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking/r/9")
	s.tap(`.contains li:nth-child(1) summary`)
	s.eventually("an icon says its name", s.shows(`.contains li:nth-child(1) .says strong`))
	s.tap(`.contains li:nth-child(2) summary`)
	s.eventually("one at a time", s.shows(`.contains li:nth-child(1) details:not([open])`))

	s.tapToLoad(`[data-hook=not-checked]`)
	s.tap(`[data-hook=more-icons] summary`)
	s.tap(`input[name=icon][value=sesame]`)
	s.tapToLoad(`main form button.primary`)
	s.eventually("it's checked", func(ctx context.Context) bool {
		return s.count(`[data-hook=not-checked], .contains .maybe`) == 0
	})
	s.checkPage()

	s.open("/cooking")
	listed := s.count(`#found [href*="/cooking/r/9"]`)
	if listed != 1 {
		t.Fatalf("the pie is listed %d times", listed)
	}
	s.tap(`[data-hook=without] summary`)
	s.tap(`input[name=without][value=sesame]`)
	s.eventually("nothing with sesame", func(ctx context.Context) bool {
		return s.count(`#found [href*="/cooking/r/9"]`) == 0
	})
	s.wantText(`#left-out .meta`, "Sesame")
	s.tap(`[data-hook=vegetarian]`)
	s.eventually("vegetarian picks the rest", s.shows(`[data-hook=vegetarian][aria-current]`))
	if got := s.count(`input[name=without]:checked`); got != 8 {
		t.Errorf("%d are ticked, want sesame and the seven with meat or fish", got)
	}
	s.tap(`[data-hook=vegetarian]`)
	s.eventually("and again lets them go", s.shows(`[data-hook=vegetarian]:not([aria-current])`))
	if got := s.count(`input[name=without]:checked`); got != 1 {
		t.Errorf("%d are ticked, want sesame alone", got)
	}

	// A filter tapped before the list has caught up takes them along.
	step(s, "tick, untick and go on", chromedp.Evaluate[any](`for (const name of ["sesame", "milk"]) document.querySelector("input[name=without][value=" + name + "]").click();
		document.querySelector('#filters a[href*="status=keeper"]').click(); 0`))
	s.eventually("the keepers without milk", func(ctx context.Context) bool {
		at, err := chromedp.Run(ctx, chromedp.Evaluate[string](`location.search`))
		return err == nil && strings.Contains(at, "status=keeper")
	})
	if at := step(s, "what's left out", chromedp.Evaluate[string](`location.search`)); !strings.Contains(at, "without=milk") || strings.Contains(at, "sesame") {
		t.Errorf("the filter leads to %s", at)
	}

	// So does Vegetarian, which goes by what's ticked by then.
	meatAndFish := []string{"fish", "crustaceans", "molluscs", "beef", "pork", "poultry", "lamb"}
	for _, tt := range []struct {
		at   string
		want int
	}{
		{"/cooking?without=fish", 7},
		{"/cooking?without=" + strings.Join(meatAndFish, "&without="), 7},
		{"/cooking?without=" + strings.Join(meatAndFish[1:], "&without="), 0},
	} {
		s.open(tt.at)
		step(s, "tap a box and Vegetarian", chromedp.Evaluate[any](`window.before = true;
			document.querySelector("input[name=without][value=fish]").click();
			document.querySelector("[data-hook=vegetarian]").click(); 0`))
		s.eventually("Vegetarian leads on", func(ctx context.Context) bool {
			ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`!window.before && document.readyState === "complete"`))
			return err == nil && ok
		})
		if at := step(s, "what's left out", chromedp.Evaluate[string](`location.search`)); strings.Count(at, "without=") != tt.want {
			t.Errorf("from %s, Vegetarian leads to %s; want %d left out", tt.at, at, tt.want)
		}
	}
}
