package e2e

import (
	"testing"

	"github.com/chromedp/chromedp"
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

// A choice made while the last one is being saved is saved too.
func TestSettingsTwoAtOnce(t *testing.T) {
	s := start(t, seeded)
	s.open("/settings")
	step(s, "tapping two choices at once", chromedp.Evaluate[bool](
		`document.querySelector("input[value=dark]").click(), document.querySelector("input[value=ca]").click(), true`))
	s.eventually("both saved", s.shows(`html[lang=ca][data-theme=dark]`))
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
