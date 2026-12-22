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
