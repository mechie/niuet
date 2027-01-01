package e2e

import (
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	focused := step(s, "tap, and focus an amount", chromedp.Evaluate[string](`(() => { document.querySelector("a[data-key=more]").click(); const b = document.querySelectorAll("#ingredients button.other")[1]; b.focus(); return b.dataset.key; })()`))
	s.eventually("the amounts for 9", s.shows(`a[data-key=more][href*="for=10"]`))
	s.eventually("the amount keeps the focus", s.shows(`#ingredients button.other[data-key="`+focused+`"]:focus`))

	s.open("/cooking/r/2?for=2")
	step(s, "make less with the keyboard", chromedp.SendKeys(chromedp.CSS(`a[data-key=fewer]`), kb.Enter))
	s.eventually("nothing less than 1, and the focus on more", s.shows(`#ingredients:not(:has(a[data-key=fewer])) a[data-key=more]:focus`))
}

// A tap on what changes with the servings waits for them, if it comes
// before they're there.
func TestScaleAndGo(t *testing.T) {
	s := start(t, seeded)
	quickly := func(keys ...string) {
		t.Helper()
		for i, key := range keys {
			keys[i] = `document.querySelector("a[data-key=` + key + `]").click()`
		}
		step(s, "tap quickly", chromedp.Evaluate[bool](strings.Join(keys, "; ")+"; true"))
	}
	// The page may be on its way out as it's asked. The next has to be
	// loaded too, or its links are plain ones.
	loaded := func(path string) func(context.Context) bool {
		return func(ctx context.Context) bool {
			done, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`document.readyState === "complete" && location.pathname + location.search === "`+path+`"`))
			return err == nil && done
		}
	}
	s.open("/cooking/r/2")
	quickly("more", "more", "start")
	s.eventually("the first step for 8", loaded("/cooking/r/2-smoky-black-bean-chili/steps?for=8&version=2"))
	quickly("more", "next", "next", "fewer", "fewer")
	s.eventually("the second step for 7", func(context.Context) bool {
		return s.path() == "/cooking/r/2-smoky-black-bean-chili/steps?for=7&step=2&version=2"
	})
	// One that's gone by then doesn't take those after it along.
	s.open("/cooking/r/2?for=2")
	quickly("fewer", "fewer", "start")
	s.eventually("the first step for 1", loaded("/cooking/r/2-smoky-black-bean-chili/steps?for=1&version=2"))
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

// The faces follow the stars, and what's sent is on the recipe.
func TestRateCook(t *testing.T) {
	for name, opts := range map[string][]option{"": {seeded}, "without JavaScript": {seeded, withoutJS}} {
		t.Run(name, func(t *testing.T) {
			s := start(t, opts...)
			s.open("/cooking/r/5")
			s.tapToLoad(`[data-hook=made]`)
			shown := func(face string) bool {
				return step(s, "faces", chromedp.Evaluate[string](`getComputedStyle(document.querySelector(".faces `+face+`")).display`)) != "none"
			}
			if !shown(".cat-fine") || !shown(".dog-fine") || shown(".cat-happy") {
				t.Error("unrated, the two aren't just fine")
			}
			s.tap(`.halves label:nth-of-type(2)`)
			if !shown(".cat-yuck") || !shown(".dog-sad") || shown(".cat-fine") || shown(".dog-fine") {
				t.Error("one star doesn't show in their faces")
			}
			s.tap(`.halves label:nth-of-type(9)`)
			if !shown(".cat-happy") || !shown(".dog-happy") || shown(".cat-yuck") {
				t.Error("four and a half stars don't show in their faces")
			}
			// Taking the stars off with the keyboard keeps it there.
			step(s, "to no rating", chromedp.SendKeys(chromedp.CSS(`.halves input[value="1"]`), kb.ArrowLeft))
			s.eventually("no rating has the focus", s.shows(`.halves input[value="0"]:checked:focus`))
			s.tap(`.halves label:nth-of-type(9)`)
			step(s, "write a note", chromedp.SendKeys(chromedp.CSS(`textarea[name=notes]`), "Lovely."))
			s.tapToLoad(`button.primary`)
			s.wantText(`.cook .prose`, "Lovely.")
			if n := s.count(`.cook [aria-label="4.5 stars"]`); n != 1 {
				t.Errorf("%d ratings of 4.5 stars, want 1", n)
			}
		})
	}
}

// bigPhoto is a file with a picture larger than the app keeps.
func bigPhoto(t *testing.T) string {
	img := image.NewRGBA(image.Rect(0, 0, 2400, 1800))
	rnd := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = uint8(rnd.Uint32())
	}
	name := filepath.Join(t.TempDir(), "photo.jpg")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, nil); err != nil {
		t.Fatal(err)
	}
	return name
}

// A photo is sent as soon as it's picked, smaller than it was, and takes
// the drawing's place.
func TestAddPhoto(t *testing.T) {
	for name, opts := range map[string][]option{"": {seeded}, "without JavaScript": {seeded, withoutJS}} {
		t.Run(name, func(t *testing.T) {
			s := start(t, opts...)
			s.open("/cooking/r/2-smoky-black-bean-chili?for=7")
			pages := step(s, "how far back", chromedp.Evaluate[int](`history.length`))
			step(s, "pick a photo", chromedp.SetUploadFiles(chromedp.CSS(`#photos input[type=file]`), []string{bigPhoto(t)}))
			if name != "" {
				s.tapToLoad(`#photos button`)
			}
			s.eventually("the photo", s.shows(`#photos .shots img`))
			if got := s.path(); name == "" && got != "/cooking/r/2-smoky-black-bean-chili?for=7" {
				t.Errorf("with the photo added it's at %s", got)
			}
			if n := step(s, "how far back", chromedp.Evaluate[int](`history.length`)); name == "" && n != pages {
				t.Errorf("%d pages to go back to, not %d", n, pages)
			}
			s.eventually("it in place of the drawing", s.shows(`.hero img.dish`))
			s.tapToLoad(`#photos .shots a`)
			if got := step(s, "size", chromedp.Evaluate[int](`document.querySelector(".photo img").naturalWidth`)); got != 1600 {
				t.Errorf("the photo is %d pixels wide", got)
			}
			s.tapToLoad(`button[name=remove]`)
			if n := s.count(`.hero img`) + s.count(`#photos img`); n != 0 {
				t.Errorf("removed, but %d are there", n)
			}
			s.tapToLoad(`[data-hook=toast] button`)
			if n := s.count(`.hero img`) + s.count(`#photos img`); n != 2 {
				t.Errorf("%d are back, want 2", n)
			}
		})
	}
}

// One added while rating shows before it's sent, and lands on the cook.
func TestPhotoOfCook(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking/r/5/cook")
	step(s, "pick a photo", chromedp.SetUploadFiles(chromedp.CSS(`input[type=file]`), []string{bigPhoto(t)}))
	s.eventually("a small one", s.shows(`#picked canvas`))

	// Others picked before the first are read replace them, and what's
	// see-through is white, as it will be kept.
	step(s, "pick one that takes a while, then another", chromedp.Evaluate[bool](`(function () {
		var c = document.createElement("canvas"), real = window.createImageBitmap, late;
		c.width = c.height = 30;
		return new Promise(function (done) {
			window.createImageBitmap = function (f) {
				if (f.name !== "slow.png") return real(f).then(function (b) { setTimeout(late); return b; });
				return new Promise(function (go) { late = go; }).then(function () { return real(f); }).then(function (b) {
					window.createImageBitmap = real;
					setTimeout(done, 0, true); // once it's been drawn, if it is
					return b;
				});
			};
			c.toBlob(function (b) {
				["slow.png", "quick.png"].forEach(function (name, i) { setTimeout(function () {
					var picked = new DataTransfer(), input = document.querySelector("input[type=file]");
					picked.items.add(new File([b], name, { type: "image/png" }));
					input.files = picked.files;
					input.dispatchEvent(new Event("change"));
				}, i * 100); });
			});
		});
	})()`, chromedp.EvalAwaitPromise))
	if got := step(s, "what shows", chromedp.Evaluate[string](`Array.from(document.querySelectorAll("#picked canvas"), function (c) {
		return c.getAttribute("aria-label") + " " + c.getContext("2d").getImageData(9, 9, 1, 1).data.join();
	}).join("; ")`)); got != "quick.png 255,255,255,255" {
		t.Errorf("picked: %s", got)
	}
	s.tapToLoad(`button.primary`)
	s.eventually("it on the cook", s.shows(`.cook .shots img`))
}

// Photos shared to the app wait for someone to say what they're of. The
// phone sends them as a form would.
func TestSharePhoto(t *testing.T) {
	s := start(t, seeded)
	s.emulate(tourSetup{name: "share", width: screenW, height: screenH, mobile: true, locale: "en"})
	s.open("/cooking/shared")
	step(s, "pick a photo", chromedp.SetUploadFiles(chromedp.CSS(`input[type=file]`), []string{bigPhoto(t)}))
	s.eventually("what it could be of", s.shows(`button[value="recipe:5"]`))
	s.checkPage()
	if found := s.axe("document"); len(found) > 0 {
		t.Errorf("axe: %v", found)
	}
	if shots := os.Getenv("NIUET_QA_SHOTS"); shots != "" {
		png := step(s, "screenshot", chromedp.FullScreenshot(100))
		if err := os.WriteFile(filepath.Join(shots, "shared.png"), png, 0o600); err != nil {
			t.Error(err)
		}
	}
	step(s, "search", chromedp.SendKeys(chromedp.CSS(`input[name=q]`), "noodles"))
	s.eventually("only the noodles", s.shows(`#found:has(li:only-child button[value="recipe:3"])`))
	s.tapToLoad(`button[value^="cook:"]`)
	s.eventually("it on the cook", s.shows(`.cook .shots img`))
}

func TestWriteRecipe(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking")
	s.tapToLoad(`a[href="/cooking/new"]`)
	step(s, "write the title", chromedp.SendKeys(chromedp.CSS(`[name=title]`), "Paper cranes"))
	step(s, "write the ingredients", chromedp.SendKeys(chromedp.CSS(`[name=ingredients]`), "2 sheets of paper\n1 pinch salt (optional)"))
	step(s, "write the steps", chromedp.SendKeys(chromedp.CSS(`[name=steps]`), "Fold.\nEat."))

	// A save the server fails keeps what was written.
	step(s, "fail the next save", chromedp.Evaluate[bool](`(function () {
		var real = window.fetch;
		window.fetch = function () {
			window.fetch = real;
			return Promise.resolve(new Response("busy", { status: 503 }));
		};
		return true;
	})()`))
	s.tap(`button.primary`)
	s.wantText(`.toast`, "Niuet couldn't save that. It's all still here: try again in a moment.")
	if title := step(s, "title", chromedp.Evaluate[string](`document.querySelector("[name=title]").value`)); title != "Paper cranes" {
		t.Errorf("the form that failed says %q", title)
	}
	step(s, "be done with the toast", chromedp.Evaluate[bool](`(document.querySelector(".toast").remove(), true)`))
	s.tapToLoad(`button.primary`)
	s.wantText(`h1`, "Paper cranes")
	if n := s.count(`.ingredients li`) + s.count(`.steps li`); n != 4 {
		t.Errorf("%d ingredients and steps, want 4", n)
	}

	// Four toppings: the first makes way, and the drawing follows.
	at := s.path()
	s.tap(`.menu summary`)
	s.tapToLoad(`.menu a[href$="/dish"]`)
	drawn := func() string {
		return step(s, "preview", chromedp.Evaluate[string](`document.getElementById("preview").innerHTML`))
	}
	was := drawn()
	for _, pick := range []string{"vessel][value=bowl", "food][value=rice", "colour][value=red", "topping][value=peas", "topping][value=egg", "topping][value=carrot", "topping][value=herbs"} {
		s.tap(`label:has([name=` + pick + `])`)
	}
	s.eventually("the drawing to follow", s.shows(`#preview:has(g > path[fill="#3f7d42"]):not(:has(g > circle[fill="#7cb342"]))`))
	if drawn() == was || s.count(`#preview g[transform]`) != 9 || s.count(`[name=topping]:checked`) != 3 || s.count(`[value=peas]:checked`) != 0 {
		t.Error("the first of four toppings didn't make way")
	}
	s.tapToLoad(`button.primary`)
	if got := s.path(); !strings.HasPrefix(at, got) || s.count(`.hero.tint-red`) != 1 {
		t.Errorf("saved, at %s", got)
	}

	// A menu closes on a tap elsewhere, and Delete comes back.
	s.tap(`.menu summary`)
	s.tap(`.ingredients`)
	if s.count(`.menu[open]`) != 0 {
		t.Error("the menu stayed open")
	}
	s.tap(`.menu summary`)
	s.tapToLoad(`.menu button.remove`)
	s.tapToLoad(`[data-hook=toast] button`)
	s.open(at)
	s.wantText(`h1`, "Paper cranes")
}

func TestKitchen(t *testing.T) {
	for name, opts := range map[string][]option{"": {seeded}, "without JavaScript": {seeded, withoutJS}} {
		t.Run(name, func(t *testing.T) {
			s := start(t, opts...)
			s.open("/cooking")
			s.tapToLoad(`nav.tabs a[href="/cooking/kitchen"]`)
			cumin := func(tier string) int {
				return s.count(`form:has([value=Cumin]) button[value=` + tier + `][aria-pressed=true]`)
			}
			if cumin("always") != 1 {
				t.Fatal("Cumin isn't always there")
			}
			row := `details:has([value=Cumin]) `
			s.tap(row + `summary`)
			s.tapToLoad(row + `button[value=sometimes]`)
			if cumin("sometimes") != 1 {
				t.Error("Cumin didn't move")
			}
			s.open("/cooking/kitchen") // without the toast, which may be over it
			s.tap(row + `summary`)
			s.tapToLoad(row + `button.out`)
			if n := s.count(row + `summary .out`); n != 1 {
				t.Error("Cumin isn't out")
			}
			s.tapToLoad(`[data-hook=toast] button`)
			if n := s.count(row + `summary .out`); n != 0 {
				t.Error("Undo didn't bring it back")
			}
			if cumin("sometimes") != 1 {
				t.Error("Cumin isn't as it was before it ran out")
			}
			// What ran out can go on a list, once.
			s.open("/cooking/kitchen")
			s.tap(row + `summary`)
			s.tapToLoad(row + `button.out`)
			if name == "" { // a save that fails is said over the offer
				step(s, "fail a save", chromedp.Evaluate[bool](`(function () {
					var real = window.fetch;
					window.fetch = function () {
						window.fetch = real;
						return Promise.resolve(new Response("busy", { status: 503 }));
					};
					document.querySelector("form:has([value=Cumin]):has([value=always])").requestSubmit();
					return true;
				})()`))
				s.eventually("the failure on top", s.shows(`main [role=alert].toast`))
				if !step(s, "what's on top", chromedp.Evaluate[bool](`(function () {
					var t = document.querySelector("main [role=alert].toast"), r = t.getBoundingClientRect();
					var offer = document.querySelector(".toast.offers");
					return !!offer && t.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2));
				})()`)) {
					t.Error("the offer hides that a save failed")
				}
				step(s, "be done with it", chromedp.Evaluate[bool](`(document.querySelector("main [role=alert].toast").remove(), true)`))
			}
			s.tapToLoad(`[data-hook=toast] [data-hook=put]`)
			s.open("/cooking/kitchen")
			s.tap(row + `summary`)
			if n := s.count(row + `[data-hook=put]`); n != 0 {
				t.Error("it's offered again")
			}
			s.tapToLoad(row + `a[href^="/lists/"]`)
			if n := s.count(`#items ul:not(.ticked) button[aria-label="Tick Cumin"]`); n != 1 {
				t.Error("Cumin isn't on the list")
			}
		})
	}
}

// A new guest's name is asked for only when it's one's, and what they
// can't eat is by theirs.
func TestGuests(t *testing.T) {
	for name, opts := range map[string][]option{"": {seeded}, "without JavaScript": {seeded, withoutJS}} {
		t.Run(name, func(t *testing.T) {
			s := start(t, opts...)
			s.open("/cooking/kitchen/tastes")
			s.tapToLoad(`a.add-one`)
			asked := func(want bool) {
				t.Helper()
				if step(s, "look for the name", chromedp.Evaluate[bool](`document.querySelector("[name=guest]").offsetParent !== null`)) != want {
					t.Errorf("the name is asked for: %v", !want)
				}
			}
			asked(true)
			s.tap(`label:has([name=who][value="0"])`)
			asked(false)
			s.tap(`label:has([name=who][value="g:"])`)
			step(s, "say who", chromedp.SendKeys(chromedp.CSS(`[name=guest]`), "Noor"))
			step(s, "say what", chromedp.SendKeys(chromedp.CSS(`[name=name]`), "Rhubarb"))
			s.tapToLoad(`button.primary`)
			row := `details:has([name=was][value=Noor]) `
			if n := s.count(`li:has([name=was][value=Noor]) + li.theirs [value=Rhubarb]`); n == 0 {
				t.Error("Noor's rhubarb isn't by Noor")
			}
			s.open("/cooking/kitchen/tastes")
			s.tap(row + `summary`)
			s.tapToLoad(row + `button.gone-for-good`)
			if n := s.count(`main [value=Rhubarb]`); n != 0 {
				t.Error("the rhubarb outlived Noor")
			}
		})
	}
}

// More and fewer servings while cooking leave the focus on their buttons
// and a temperature in the scale it was turned to.
func TestScaleStep(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking/r/4/steps?step=3")
	s.tap(`.now button.other`)
	turned := s.text(`.now button.other`)
	if !strings.Contains(turned, "°C") {
		t.Fatalf("the oven is at %s", turned)
	}
	s.tap(`[data-hook=all-ingredients] summary`)
	s.tap(`#all a[data-key=more]`)
	s.eventually("the amounts for 2", s.shows(`#all a[data-key=more][href*="for=3"]`))
	s.eventually("the button keeps the focus", s.shows(`#all a[data-key=more]:focus`))
	if got := s.text(`.now button.other`); got != turned {
		t.Errorf("for 2, the oven is at %s, not %s", got, turned)
	}
}

// Two timers are two, even if they end together, and one that ended a while
// ago doesn't start ringing on a page opened now.
func TestTimersApart(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking/r/2/steps?step=2")
	step(s, "stop the clock", chromedp.Evaluate[bool](`(() => { const now = Date.now(); Date.now = () => now; return true; })()`))
	s.tap(`[data-timer]`)
	s.tap(`[data-timer]`)
	s.tap(`.timer button`)
	time.Sleep(600 * time.Millisecond) // they look twice
	if n := s.count(`.timer`); n != 1 {
		t.Errorf("%d timers left of two that end together", n)
	}
	s.tap(`.timer button`)
	step(s, "have old ones", chromedp.Evaluate[bool](`(() => {
		for (const [id, hours] of [["a", 1], ["b", 25]]) {
			localStorage.setItem("timer " + id, JSON.stringify({ id, ends: Date.now() - hours * 3600000, what: id, page: "/cooking" }));
		}
		return true;
	})()`))
	s.open("/cooking")
	if n := s.count(`.timer`); n != 0 {
		t.Errorf("%d old timers ring", n)
	}
	// One from the version before.
	step(s, "have another", chromedp.Evaluate[bool](`localStorage.setItem("timer c", JSON.stringify({ id: "c", ends: Date.now() + 60000, step: "Step 2 of 4", stop: "Stop", done: "Done" })), true`))
	s.open("/cooking")
	s.wantText(`.timer a[href="/"]`, "Step 2 of 4")
	s.tap(`.timer button`)
	if left := step(s, "which are kept", chromedp.Evaluate[string](`Object.keys(localStorage).filter((k) => k.startsWith("timer ")).join()`)); left != "timer a" {
		t.Errorf("kept: %q", left)
	}
}

// Once it's opened step by step, a recipe is cooked to the end without
// signal, also when the phone closed the app meanwhile.
func TestCookingWithoutSignal(t *testing.T) {
	s := start(t, seeded)
	const at = "/cooking/r/2-smoky-black-bean-chili"
	s.open(at + "/steps?for=6&version=2")
	s.tap(`[data-hook=all-ingredients] summary`)
	s.tap(`#all [data-key=more]`)
	s.eventually("the way out to follow", s.shows(`#stop[href$="?for=7"]`))
	s.eventually("the steps to be read", func(ctx context.Context) bool {
		all, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`caches.open("niuet-ahead").then((c) =>
			Promise.all(document.querySelector("[data-ahead]").dataset.ahead.split(" ").map((a) => c.match(a)))).then((all) => all.every(Boolean))`, chromedp.EvalAwaitPromise))
		return err == nil && all
	})
	s.offline(func() {
		s.tap(`[data-key=next]`)
		s.eventually("the second step", s.shows(`.at .past:nth-of-type(2)`))
		s.tap(`[data-hook=all-ingredients] summary`)
		s.tap(`#all [data-key=more]`)
		s.eventually("it says there's no signal for more servings", s.shows(`[data-hook=toast][role=alert]`))
		if s.count(`.at .past:nth-of-type(2)`) != 1 || s.count(`:root.loading`) != 0 {
			t.Error("it isn't where it was")
		}
		s.open("/")
		s.eventually("the step it was at", s.shows(`.at .past:nth-of-type(2)`))
		s.tapToLoad(`.steps-top a[href="` + at + `?for=7"]`)
		s.wantText("h1", "Smoky black bean chili")
		if s.count(`:root[data-is-copy] .is-copy`) != 1 {
			t.Error("the recipe doesn't say it's a copy")
		}
		s.tapToLoad(`#start .primary`)
		for s.count(`[data-key=next][data-swap]`) == 1 {
			n := s.count(`.at .past`)
			s.tap(`[data-key=next]`)
			s.eventually("the next step", s.shows(fmt.Sprintf(`.at .past:nth-of-type(%d)`, n+1)))
		}
		s.tapToLoad(`[data-key=next]`)
		if s.count(`.rate`) != 1 {
			t.Errorf("it ends at %s", s.path())
		}
		step(s, "write how it went", chromedp.SendKeys(chromedp.CSS(`[name=notes]`), "Smokier next time"))
		s.tap(`.rate button.primary`)
		s.eventually("it says there's no signal to save it", s.shows(`[data-hook=toast][role=alert]`))
		if got := step(s, "what was written", chromedp.Evaluate[string](`document.querySelector(".rate [name=notes]").value`)); got != "Smokier next time" {
			t.Errorf("what was written is now %q", got)
		}
	})
	s.open("/cooking/r/2/edit")
	s.tapToLoad(`main form button.primary`)
	s.offline(func() {
		s.open(at + "?for=7")
		if s.count(`[data-art=asleep]`) != 1 {
			t.Error("the copy from before a change is still shown")
		}
	})
}

func TestCookingMode(t *testing.T) {
	s := start(t, seeded)
	s.open("/cooking/r/2")
	s.tap(`[data-key=more]`)
	s.eventually("the way in to follow", s.shows(`#start a[href*="for=7"]`))
	s.tapToLoad(`#start .primary`)
	s.tap(`[data-key=next]`)
	s.eventually("the second step", s.shows(`.at .past:nth-of-type(2)`))
	s.wantText(`body > [aria-live].unseen`, "Step 2 of 4")
	if got := s.path(); got != "/cooking/r/2-smoky-black-bean-chili/steps?for=7&step=2&version=2" {
		t.Errorf("the second step is at %s", got)
	}

	// A timer goes on over the steps and out of them, rings, and goes with
	// a tap for good.
	step(s, "shorten", chromedp.Evaluate[any](`document.querySelector("[data-timer]").dataset.timer = 2`))
	s.tap(`[data-timer]`)
	what := s.text(`.timer a`)
	if what == "" || strings.HasPrefix(what, "Step") {
		t.Errorf("the timer is called %q", what)
	}
	// A step longer than the screen: the next is shown from its top.
	step(s, "scroll down", chromedp.Evaluate[any](`document.querySelector(".now").style.minHeight = "2000px"`))
	s.tap(`[data-key=next]`)
	s.eventually("the third step", s.shows(`.at .past:nth-of-type(3)`))
	if y := step(s, "how far down", chromedp.Evaluate[float64](`scrollY`)); y != 0 {
		t.Errorf("the next step shows from %v px down", y)
	}
	at := s.path()
	if s.count(`.timer`) != 1 {
		t.Error("the next step has no timer")
	}
	s.tapToLoad(`.steps-top a[href="/cooking/r/2-smoky-black-bean-chili?for=7"]`)
	s.eventually("it to ring", s.shows(`.timer.done`))
	s.wantText(`body > [role=alert].unseen`, "Time's up: "+what)
	s.tap(`.timer.done`)
	s.open(at)
	if s.count(`.timer`) != 0 {
		t.Error("the timer is still there")
	}
	// One that there's no room to keep goes on here, beside one that's kept.
	s.open("/cooking/r/2/steps?step=2")
	s.tap(`[data-timer]`)
	step(s, "fill the storage", chromedp.Evaluate[any](`Storage.prototype.setItem = () => { throw new Error("full"); }`))
	s.tap(`[data-timer]`)
	time.Sleep(600 * time.Millisecond) // they look twice
	if n := s.count(`.timer`); n != 2 {
		t.Errorf("%d timers", n)
	}
	for range 2 {
		s.tap(`.timer button`)
	}
	if s.count(`.timer`) != 0 {
		t.Error("a timer is still there")
	}
	s.open(at)

	// The list with everything stays open as its amounts change.
	s.tap(`.all summary`)
	s.tap(`.all [data-key=more]`)
	s.eventually("more of it", func(context.Context) bool {
		return s.path() == "/cooking/r/2-smoky-black-bean-chili/steps?for=8&step=3&version=2"
	})
	if s.count(`.all[open]`) != 1 {
		t.Error("the list closed")
	}
	// The beans and the tomatoes, each in both lists.
	for _, list := range []string{".all", ".needs"} {
		text := s.text(list)
		for _, want := range []string{"667 g dried black beans", "1⅓ cans chopped tomatoes"} {
			if !strings.Contains(text, want) {
				t.Errorf("for more, %s has no %q: %s", list, want, text)
			}
		}
	}
	s.tap(`.steps-top .clip`)
	s.tap(`[data-key=next]`)
	s.eventually("the last step", s.shows(`.at span:last-child.past`))
	s.tapToLoad(`[data-key=next]`)
	if s.count(`.rate`) != 1 {
		t.Errorf("it ends at %s", s.path())
	}
}
