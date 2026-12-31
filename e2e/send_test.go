package e2e

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// shareMenu is a phone's, which keeps what it was opened with.
const shareMenu = `
	navigator.canShare = function (d) { return d.files.length === 1; };
	navigator.share = function (d) {
		if (!navigator.userActivation.isActive) return Promise.reject(new Error("nobody tapped"));
		window.shared = d;
		return Promise.resolve();
	};`

// noMenu is a browser without one, where a picture is saved.
const noMenu = `
	delete Navigator.prototype.share;
	HTMLAnchorElement.prototype.click = function () { window.saved = this.download + " " + this.href.split(":")[0]; };`

// onEach runs a script before those of every page opened from now on.
func (s *session) onEach(script string) {
	s.t.Helper()
	step(s, "add a script to every page", chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
		_, err := cdp.Call(ctx, tg, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{Source: script})
		return err
	}))
}

// The picture that's sent is what the page shows, and the text what its
// field says.
func TestSendRecipe(t *testing.T) {
	s := start(t, seeded)
	s.onEach(shareMenu)
	s.open("/cooking/r/2")
	s.tap(`a[data-key=more]`)
	s.eventually("more servings", s.shows(`#send[href*="for="]`))
	s.tap(`[data-hook=recipe-menu] summary`)
	s.tapToLoad(`#send`)
	if at := s.path(); !strings.Contains(at, "/send?for=") {
		t.Errorf("sends %s, not the servings on screen", at)
	}
	s.eventually("the picture is ready", s.shows(`button[data-send]:not([hidden])`))
	s.wantText(`button[data-send] span:not([hidden])`, "Send")
	s.tap(`button[data-send]`)
	raw := step(s, "read the picture", chromedp.Evaluate[string](`new Promise(function (done) {
		var r = new FileReader();
		r.onload = function () { done(r.result); };
		r.readAsDataURL(window.shared.files[0]);
	})`, chromedp.EvalAwaitPromise))
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(raw, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("NIUET_QA_SHOTS"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "sent.png"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	size := step(s, "measure what's shown", chromedp.Evaluate[[]int](`(function () {
		var r = document.getElementById("sent").getBoundingClientRect();
		return [Math.floor(r.width * 3), Math.floor(r.height * 3)];
	})()`))
	if b := img.Bounds(); b.Dx() != size[0] || b.Dy() != size[1] {
		t.Errorf("the picture is %v, want %v", b, size)
	}
	// The title is written where it's shown, next to the dish.
	dark := 0
	box := step(s, "find the title", chromedp.Evaluate[[]int](`(function () {
		var e = document.getElementById("sent").getBoundingClientRect(), r = document.querySelector("#sent h2").getBoundingClientRect();
		return [(r.left - e.left) * 3, (r.top - e.top) * 3, (r.right - e.left) * 3, (r.bottom - e.top) * 3].map(Math.round);
	})()`))
	for x := box[0]; x < box[2]; x++ {
		for y := box[1]; y < box[3]; y++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r < 0x5000 {
				dark++
			}
		}
	}
	if of := (box[2] - box[0]) * (box[3] - box[1]); dark < of/50 || dark > of/2 {
		t.Errorf("%d of the %d pixels where the title is are dark", dark, of)
	}

	worked := func() {
		t.Helper()
		if n := s.count(`[data-send-failed]:not([hidden])`); n != 0 {
			t.Error("it says it failed")
		}
	}
	worked()
	s.tapToLoad(`.parts a:not([aria-current])`)
	s.tap(`button[data-send]`)
	if same := step(s, "compare the text", chromedp.Evaluate[bool](`window.shared.text === document.getElementById("sent").value && window.shared.text.length > 100`)); !same {
		t.Error("the text isn't what's shown")
	}
	worked()
}

func TestSendWithoutMenu(t *testing.T) {
	s := start(t, seeded)
	s.onEach(noMenu)
	s.open("/cooking/r/2/send")
	s.eventually("the picture is ready", s.shows(`button[data-send]:not([hidden])`))
	s.wantText(`button[data-send] span:not([hidden])`, "Save the picture")
	s.tap(`button[data-send]`)
	if saved := step(s, "what was saved", chromedp.Evaluate[string](`window.saved || ""`)); !strings.HasPrefix(saved, "2-") || !strings.HasSuffix(saved, ".png blob") {
		t.Errorf("saved %q", saved)
	}
	s.tapToLoad(`.parts a:not([aria-current])`)
	if n := s.count(`button[data-send][hidden]`); n != 1 {
		t.Error("there's no menu to send it with")
	}
	if n := s.count(`button[data-copy]:not([hidden])`); n != 1 {
		t.Error("the text can't be copied")
	}
}

// A word that takes two lines is drawn letter by letter, and an emoji is one.
func TestSendLongWord(t *testing.T) {
	s := start(t, seeded)
	s.onEach(shareMenu + `
		window.drawn = [];
		var long = "\u{1F35D}a\u{1F468}\u200D\u{1F373}e\u0301".repeat(20);
		var fill = CanvasRenderingContext2D.prototype.fillText;
		CanvasRenderingContext2D.prototype.fillText = function (text) { window.drawn.push(text); fill.apply(this, arguments); };
		new MutationObserver(function () {
			var h = document.querySelector("#sent h2");
			if (h && h.textContent !== long) h.textContent = long;
		}).observe(document, { childList: true, subtree: true });`)
	s.open("/cooking/r/2/send")
	s.eventually("the picture is ready", s.shows(`button[data-send]:not([hidden])`))
	if got := step(s, "read what was drawn", chromedp.Evaluate[string](`window.drawn.slice(0, 80).join(" ")`)); got != strings.TrimSpace(strings.Repeat("🍝 a 👨\u200d🍳 e\u0301 ", 20)) {
		t.Errorf("drew %q", got)
	}
}
