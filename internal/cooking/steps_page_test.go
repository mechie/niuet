package cooking

import (
	"strings"
	"testing"
)

func TestStepsPage(t *testing.T) {
	t.Parallel()
	b := newBrowser(t)
	uses := ingredients("300 g lentils", "1 cup wine", "Salt")
	uses[2].Optional = true
	id := add(t, b.s, Details{Title: "Stew"}, Content{
		Yield:       Yield{Low: 4},
		Ingredients: uses,
		Steps:       []string{"Boil the lentils 25-30 min at 90 °C.", "Add the wine for 90 s.\nStir.", "Salt it."},
	})
	at := Path(id, "Stew")
	b.Get(at).OK(200).Has(`href="` + at + `/steps?version=1" data-key="start">Start cooking`)
	b.Get(at + "?for=8").OK(200).Has(`href="` + at + `/steps?for=8&amp;version=1"`)

	// However it's asked for, it's at an address the phone keeps.
	for asked, want := range map[string]string{
		at + "/steps":                        "step=1&version=1",
		"/cooking/r/1/steps?version=1":       "step=1&version=1",
		at + "/steps?step=x":                 "step=1&version=1",
		at + "/steps?step=77&version=1":      "step=3&version=1",
		at + "/steps?version=1&step=2":       "step=2&version=1",
		at + "/steps?step=2&for=8":           "for=8&step=2&version=1",
		at + "/steps?step=2&for=4&version=1": "step=2&version=1",
	} {
		b.Get(asked).To(at + "/steps?" + want)
	}

	page := b.Get(at + "/steps?version=1").OK(200)
	page.Has(`data-theme="dark"`, "Step 1 of 3", `<span data-other="194 °F" data-key="step1-1">90 °C</span>`, `data-timer="1500"`, "Set a timer: 25 min", "Serves 4", "Stop cooking",
		`href="`+at+`/steps?step=2&amp;version=1" data-swap="stop all step" data-top data-key="next"`, `href="`+at+`/steps?for=3&amp;step=1&amp;version=1"`, `href="`+at+`/steps?for=5&amp;step=1&amp;version=1"`)
	page.Lacks("Previous step", `class="tabs"`, "[cooking.")
	// In its own list and in the one with everything.
	if got := amounts(page); got != "300 g (11 oz), 1 cup (240 ml), , 300 g (11 oz)" {
		t.Errorf("step 1 has %s", got)
	}

	page.Has(`data-ahead="` + at + ` ` + at + `/steps?step=1&amp;version=1 ` + at + `/steps?step=2&amp;version=1 ` +
		at + `/steps?step=3&amp;version=1 ` + at + `/steps?version=1 ` + at + `/cook?version=1"`)
	page = b.Get(at + "/steps?for=8&step=2&version=1").OK(200)
	page.Has(`data-ahead="`+at+`?for=8 `, at+`/steps?for=8&amp;version=1 `+at+`/cook?version=1"`, `id="stop" href="`+at+`?for=8"`) // the ways in and out for as many
	page.Has("Step 2 of 3", "Stir.", "1 min 30 s", `href="`+at+`/steps?for=8&amp;step=1&amp;version=1" data-swap="stop all step" data-top data-key="previous"`, `href="`+at+`/steps?for=8&amp;step=3&amp;version=1"`)
	if got := amounts(page); got != "600 g (1⅓ lb), 2 cups (470 ml), , 2 cups (470 ml)" {
		t.Errorf("step 2 for 8 has %s", got)
	}
	b.Get(at+"/steps?step=3&version=1").OK(200).Has(`href="`+at+`/cook?version=1" data-key="next">Done`, `<span class="past"></span><span class="past"></span><span class="past"></span></div>`).Lacks("Next step", "data-timer=")
	if n := strings.Count(b.Get(at+"/steps?step=3&version=1").Body.String(), "(optional)"); n != 2 { // there too
		t.Errorf("the salt is optional in %d places, want 2", n)
	}
	b.Get(at+"/steps?step=1&version=1").OK(200).Has("Step 1 of 3", `<span class="past"></span><span></span><span></span></div>`)

	// One whose name isn't all ASCII, however that's escaped.
	half := Path(add(t, b.s, Details{Title: "Stew ½"}, Content{Steps: []string{"Boil."}}), "Stew ½") + "/steps?"
	b.Get(half + "step=1&version=1").OK(200).Has(half + "version=1 ")
	b.Get(strings.ToLower(half) + "step=1&version=1").To(half + "step=1&version=1")

	b.edit(t, id, 1, "", func(_ *Details, c *Content) { c.Steps = nil })
	b.Get(at).OK(200).Lacks("Start cooking").Has("I made it</a>")
	b.Get(at + "/steps").OK(404)
	b.Get(at+"/steps?step=3&version=1").OK(200).Has(`id="stop" href="`+at+`?version=1"`, `href="`+at+`/cook?version=1"`, `href="`+at+`/steps?step=2&amp;version=1"`)
	b.Get("/cooking/r/9/steps").OK(404)
}

func TestClock(t *testing.T) {
	t.Parallel()
	p := printer(t, "en")
	for s, want := range map[int]string{30: "30 s", 60: "1 min", 90: "1 min 30 s", 480: "8 min", 4800: "1 h 20 min"} {
		if got := clock(p, s); got != want {
			t.Errorf("clock(%d) = %s, want %s", s, got, want)
		}
	}
}
