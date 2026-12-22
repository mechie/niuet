package e2e

import (
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// consent is where the demo house's assistant sends someone to connect it.
const consent = "/oauth/authorize?client_id=demo-claude&redirect_uri=https%3A%2F%2Fclaude.ai%2Fapi%2Fmcp%2Fauth_callback" +
	"&response_type=code&code_challenge=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa&code_challenge_method=S256&state=s"

func TestDisconnect(t *testing.T) {
	s := start(t, seeded)
	s.open("/settings")
	if n := s.count(`[data-hook="connection"]`); n != 2 {
		t.Fatalf("%d connections, want 2", n)
	}
	s.reach(`button[data-copy]`)
	if h := step(s, "the copy button shows", chromedp.Evaluate[float64](`document.querySelector("button[data-copy]").getBoundingClientRect().height`)); h < 44 {
		t.Errorf("the copy button is %v high", h)
	}
	s.tapToLoad(`form[action="/settings/connections/1/disconnect"] button`)
	if n := s.count(`[data-hook="connection"]`); n != 1 {
		t.Errorf("%d connections after disconnecting one of 2", n)
	}
	// What it did is still there, with its name.
	s.open("/history")
	if got := s.text(`[data-hook="actions"]`); !strings.Contains(got, "through Claude") {
		t.Errorf("the history doesn't say who did it: %s", got)
	}
}

// The copy button says when it copied, and when the browser refuses
// leaves the address selected to copy by hand.
func TestCopyAddress(t *testing.T) {
	s := start(t, seeded)
	s.open("/settings")
	const button, failed = `button[data-copy]`, `[data-copy-failed]`
	clipboard := func(write string) {
		step(s, "stand in for the clipboard", chromedp.Evaluate[bool](`Object.defineProperty(navigator, "clipboard",
			{configurable: true, value: {writeText: function (t) { `+write+` }}}), true`))
	}
	clipboard(`return Promise.reject(new DOMException("no", "NotAllowedError"));`)
	s.reach(button)
	s.tap(button)
	s.eventually("the address is ready to copy by hand", s.shows(failed))
	if got := step(s, "what is selected", chromedp.Evaluate[string](`(function () {
		var f = document.activeElement;
		return f.id === "connect-url" ? f.value.slice(f.selectionStart, f.selectionEnd) : "";
	})()`)); !strings.HasPrefix(got, "https://") {
		t.Errorf("selected %q, want the address", got)
	}
	clipboard(`window.copied = t; return Promise.resolve();`)
	s.tap(button)
	s.eventually("it says it copied", s.shows(button+`.copied`))
	if !step(s, "copied the address", chromedp.Evaluate[bool](`window.copied === document.getElementById("connect-url").value`)) {
		t.Error("copied something else")
	}
	if step(s, "the old warning", chromedp.Evaluate[bool](`!document.querySelector("[data-copy-failed]").hidden`)) {
		t.Error("still says it couldn't copy")
	}
}
