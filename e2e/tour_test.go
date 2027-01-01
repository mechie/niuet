package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

// strictTapTargets turns the tap-target report into failures: every
// control is at least minTarget square, or has an invisible hit area
// that is.
const strictTapTargets = true

// minTarget is the smallest comfortable tap target, in CSS pixels.
const minTarget = 44

// tourSkip are GET routes the crawl doesn't look for: files rather than
// pages.
var tourSkip = []string{"/healthz", "/manifest.webmanifest", "/sw.js", "/static/", "/export", "/cooking/r/{recipe}/dish.svg"}

// tourExtra are pages the crawl wouldn't reach from links alone, visited
// last.
var tourExtra = []string{
	"/offline",           // the service worker's fallback
	"/cooking?q=rhubarb", // nothing found
	"/cooking?without=nuts&without=sesame",
	"/cooking?without=gluten&without=milk&q=rhubarb",
	"/cooking/icons/own",
	"/cooking/r/2?for=9&version=1", // an old version, scaled
	"/cooking/r/2/edit",            // with everything in it
	"/cooking/r/2/send?for=9",
	"/cooking/r/2/send?as=text",
	"/cooking/r/2/dish",
	"/cooking/r/2/steps?for=9&step=3", // step by step
	"/cooking/r/2/steps?step=4",
	"/cooking/cooks/5", // rated by both, and only the month is known
	"/cooking/cooks/3", // rated, of an old version
	"/cooking/shared",  // where a phone shares photos to, with none
	"/cooking/kitchen/tastes/item",
	"/cooking/kitchen/tastes/item?who=g:",
	"/cooking/kitchen/guests/item",
	"/cooking/kitchen/notes/item",
	"/notes?q=rhubarb",  // nothing found
	"/lists/5/items/20", // a reminder that repeats
	consent,             // where an assistant sends someone
}

// tourEvery are routes the tour visits at every URL it finds, not only
// the first, as each is a different case; but not each amount a recipe
// can be made in.
var tourEvery = []string{"/cooking/r/{recipe}", "/cooking/kitchen/{part}", "/lists/{list}", "/notes/{note}"}

type tourSetup struct {
	name          string
	width, height int64
	mobile        bool
	dark          bool
	locale        string
	long          bool // on the house whose every text is long
}

// tour is one setup's run: where its screenshots and findings go.
type tour struct {
	s     *session
	setup tourSetup
	shots string
	rep   *report
	// checked are the folds already opened, by kind (see openEach).
	checked map[string]bool
}

// The tour visits every page with the demo house in several setups,
// and every sheet, menu and fold on each, and checks what a person would
// trip over: errors, sideways scrolling, unlabelled fields, images
// without alt text, pages without a heading, and controls too small to
// tap. With NIUET_QA_SHOTS=DIR it also saves screenshots and a report
// there (make qa).
//
// Each setup is a test of its own rather than a subtest: Go starts a
// test's parallel subtests only after every test already waiting for a
// turn, which left the longest tests for last.

func TestTourPhoneLight(t *testing.T) {
	tourIn(t, tourSetup{name: "phone-light-en", width: screenW, height: screenH, mobile: true, locale: "en"})
}

func TestTourPhoneDark(t *testing.T) {
	tourIn(t, tourSetup{name: "phone-dark-ca", width: screenW, height: screenH, mobile: true, dark: true, locale: "ca"})
}

func TestTourSmallPhone(t *testing.T) {
	tourIn(t, tourSetup{name: "small-phone-ca", width: 320, height: 640, mobile: true, locale: "ca"})
}

func TestTourSmallPhoneLong(t *testing.T) {
	tourIn(t, tourSetup{name: "small-phone-long-en", width: 320, height: 640, mobile: true, locale: "en", long: true})
}

func TestTourDesktop(t *testing.T) {
	tourIn(t, tourSetup{name: "desktop-en", width: 1280, height: 800, locale: "en"})
}

// tourFindings are every setup's, for report.txt.
var tourFindings report

func tourIn(t *testing.T, setup tourSetup) {
	shots := os.Getenv("NIUET_QA_SHOTS")
	house := seeded
	if setup.long {
		house = seededLong
	}
	s := start(t, house)
	if shots != "" {
		t.Cleanup(func() {
			if err := tourFindings.save(filepath.Join(shots, "report.txt")); err != nil {
				t.Error(err)
			}
			t.Logf("screenshots and report.txt in %s", shots)
		})
	}
	tr := &tour{s: s, setup: setup, shots: shots, rep: &tourFindings, checked: map[string]bool{}}
	tr.prepare(s)
	s.crawl(getRoutes(t), tr.visit)
	tr.errorPage(s, "/nothing-here", http.StatusNotFound)
}

// prepare sets a tab up for the setup: its screen and language.
func (tr *tour) prepare(s *session) {
	s.emulate(tr.setup)
	s.open("/offline")
	if mouse := step(s, "pointer", chromedp.Evaluate[bool](`matchMedia("(hover: hover) and (pointer: fine)").matches`)); mouse == tr.setup.mobile {
		s.t.Errorf("%s: a mouse = %v", tr.setup.name, mouse)
	}
	if tr.setup.locale != "en" {
		s.open("/settings")
		s.tapToLoad("label:has(input[name=locale][value=" + tr.setup.locale + "])")
	}
}

// errorPage opens a page that answers with an error status, and tours
// it.
func (tr *tour) errorPage(s *session, path string, status int64) {
	s.t.Helper()
	s.expectError(s.base + path)
	res := step(s, "open "+path, chromedp.NavigateResponse(s.base+path))
	if res.Status != status {
		s.t.Errorf("%s: HTTP %d, want %d", path, res.Status, status)
	}
	s.settle()
	tr.audit(s, path, "", nil)
}

// getRoutes reads the GET page routes from the source of the shell and
// the sections, so a new page joins the tour (or tourSkip) without anyone
// remembering to.
func getRoutes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("../internal/*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`"GET (/[^"]*)"`).FindAllStringSubmatch(string(src), -1) {
			if !slices.Contains(tourSkip, m[1]) {
				out = append(out, m[1])
			}
		}
	}
	if len(out) < 4 {
		t.Fatalf("found only the GET routes %v: has their format changed?", out)
	}
	return out
}

// routeRegexp turns a route pattern into a regexp for paths.
func routeRegexp(route string) *regexp.Regexp {
	if route == "/{$}" {
		return regexp.MustCompile(`^/$`)
	}
	return regexp.MustCompile("^" + regexp.MustCompile(`\\\{[a-z]+\\\}`).ReplaceAllString(regexp.QuoteMeta(route), `[^/]+`) + "$")
}

// crawl follows links from the home page until it has one URL for every
// route, and tourExtra, last. It calls visit on each of those as it finds
// it, while the page is open. IDs come from links, never from guesses.
func (s *session) crawl(routes []string, visit func(path string)) {
	s.t.Helper()
	res := make([]*regexp.Regexp, len(routes))
	for i, r := range routes {
		res[i] = routeRegexp(r)
	}
	// routeOf is the route path belongs to: a literal one (/recipes/new)
	// wins over a pattern (/recipes/{id}), as in the app's mux.
	routeOf := func(path string) string {
		if slices.Contains(routes, path) {
			return path
		}
		if i := slices.IndexFunc(res, func(re *regexp.Regexp) bool { return re.MatchString(path) }); i >= 0 {
			return routes[i]
		}
		return ""
	}
	found := map[string]bool{} // routes with a URL
	queued := map[string]bool{}
	var queue []string
	add := func(u string) {
		if !queued[u] {
			queued[u] = true
			queue = append(queue, u)
		}
	}
	add("/")
	extras := tourExtra
	for len(queue) > 0 || len(extras) > 0 {
		if len(queue) == 0 {
			for _, u := range extras {
				add(u)
			}
			extras = nil
			continue
		}
		u := queue[0]
		queue = queue[1:]
		path, _, _ := strings.Cut(u, "?")
		found[routeOf(path)] = true
		s.open(u)
		// getAttribute, not .href: SVG links' href isn't a string.
		links := step(s, "links on "+u, chromedp.Evaluate[[]string](`[...document.querySelectorAll("a[href]")]
			.map(a => URL.parse(a.getAttribute("href"), location.href)).filter(l => l && l.origin === location.origin)
			.map(l => l.pathname + l.search)`))
		for _, l := range links {
			path, _, _ := strings.Cut(l, "?")
			if r := routeOf(path); r != "" && (!found[r] || slices.Contains(tourEvery, r) && !strings.Contains(l, "for=")) {
				found[r] = true
				add(l)
			}
		}
		visit(u)
	}
	for _, r := range routes {
		if !found[r] {
			s.t.Errorf("tour: no link leads to %s with the demo house: link to it, seed what it needs, or add it to tourSkip", r)
		}
	}
}

// emulate sets the screen and colour scheme for a setup, and asks for
// less motion: the tour checks what's open at rest, and with less motion
// sheets fade rather than slide and pages swap without a crossfade
// (app.css), so it needn't wait for them.
func (s *session) emulate(setup tourSetup) {
	s.t.Helper()
	scale := 1.0
	if setup.mobile {
		scale = 2.625
	}
	scheme := "light"
	if setup.dark {
		scheme = "dark"
	}
	step(s, "emulate "+setup.name, chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
		if _, err := cdp.Call(ctx, tg, emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{
			Width: setup.width, Height: setup.height, DeviceScaleFactor: scale, Mobile: setup.mobile,
		}); err != nil {
			return err
		}
		// A phone has a touch screen; a desktop a mouse, which hovers.
		if _, err := cdp.Call(ctx, tg, emulation.SetTouchEmulationEnabled, emulation.SetTouchEmulationEnabledParams{
			Enabled: setup.mobile, MaxTouchPoints: 5,
		}); err != nil {
			return err
		}
		_, err := cdp.Call(ctx, tg, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
			Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: scheme}, {Name: "prefers-reduced-motion", Value: "reduce"}},
		})
		return err
	}))
}

// audit is what tourScript finds on a page.
type audit struct {
	Overflow  int      `json:"overflow"`
	Unlabeled []string `json:"unlabeled"`
	NoAlt     int      `json:"noAlt"`
	H1        bool     `json:"h1"`
	Small     []string `json:"small"`
	Spills    []string `json:"spills"`
	Wide      []string `json:"wide"`
	Pixels    []string `json:"pixels"`
	// Axe is what axe-core finds (axe_test.go).
	Axe []string `json:"-"`
}

// tourScript measures the page, or what's inside root (an open sheet):
// a function of root. Tap targets: links, buttons, fields, summaries,
// and the labels of radios and checkboxes (the chips), but not links
// inside running text, which may be small (WCAG 2.5.8's inline
// exception).
var tourScript = `(root => {
	const min = ` + fmt.Sprint(minTarget) + `;
	const visible = el => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== "hidden"; };
	const name = el => (el.getAttribute("aria-label") || el.textContent || el.name || el.getAttribute("href") || "").trim().replace(/\s+/g, " ").slice(0, 40);
	// What a tap can land on: the element, or its ::after or ::before
	// when that is positioned over a larger area (a row's stretched title
	// link, or an invisible pad around a short one).
	const hitArea = el => {
		let r = el.getBoundingClientRect();
		r = { width: r.width, height: r.height };
		for (const pseudo of ["::after", "::before"]) {
			const p = getComputedStyle(el, pseudo);
			if (p.content === "none" || p.position !== "absolute") continue;
			const cb = (getComputedStyle(el).position !== "static" ? el : el.offsetParent || el).getBoundingClientRect();
			const px = v => parseFloat(v) || 0;
			r = { width: Math.max(r.width, cb.width - px(p.left) - px(p.right)), height: Math.max(r.height, cb.height - px(p.top) - px(p.bottom)) };
		}
		return r;
	};
	const small = new Set();
	for (const el of root.querySelectorAll("a[href], button, input:not([type=hidden]), select, textarea, summary")) {
		let target = el;
		if (el.matches("input[type=radio], input[type=checkbox], input[type=file]")) {
			target = el.closest("label");
			if (!target) continue;
		} else if (el.matches("input, select, textarea") && el.closest("label")) {
			target = el.closest("label"); // a tap on the label lands in the field
		}
		if (el.matches("a") && el.parentElement && el.parentElement.matches("p, li, td, dd, span") &&
			el.parentElement.textContent.trim() !== el.textContent.trim() && !el.closest(".results")) continue;
		// A chart's bars and segments link too, but each figure also has a
		// text link of full size (its label, or "The numbers").
		if (el.closest("svg")) continue;
		// Ten halves of a star share a phone's width, each 28px by 56.
		if (el.closest(".halves")) continue;
		// Kept from assistive technology and the keyboard: a mouse's
		// convenience (a strip's arrows), not a tap target.
		if (el.matches('[aria-hidden=true][tabindex="-1"]')) continue;
		// Its opposite: clipped out of sight until the keyboard focuses it
		// (a story's back and next buttons), so no tap lands on it.
		if (getComputedStyle(target).clipPath === "inset(50%)") continue;
		if (!visible(target)) continue;
		const r = hitArea(target);
		if (r.width < min - 0.5 || r.height < min - 0.5) small.add(target.tagName.toLowerCase() + ' "' + name(target) + '" ' + Math.round(r.width) + "x" + Math.round(r.height));
	}
	const unlabeled = [];
	for (const el of root.querySelectorAll("input:not([type=hidden]):not([type=submit]):not([type=button]), select, textarea")) {
		const labelled = el.closest("label") || (el.id && document.querySelector('label[for="' + el.id + '"]')) ||
			el.getAttribute("aria-label") || el.getAttribute("aria-labelledby") || el.getAttribute("title");
		if (!labelled) unlabeled.push(el.tagName.toLowerCase() + "[name=" + el.name + "]");
	}
	const doc = document.documentElement;
	// What makes the page scroll sideways: each element past the screen's
	// right edge whose box (its parent's) isn't, outside anything that
	// clips or scrolls it.
	const wide = [];
	const clips = el => { for (let a = el.parentElement; a && a !== document.body; a = a.parentElement) if (getComputedStyle(a).overflowX !== "visible") return true; return false; };
	if (doc.scrollWidth > doc.clientWidth) for (const el of document.body.querySelectorAll("*")) {
		const r = el.getBoundingClientRect(), p = el.parentElement.getBoundingClientRect();
		if (r.right > doc.clientWidth + 0.5 && (p.right <= doc.clientWidth + 0.5 || el.parentElement === document.body) && r.width > 0 &&
			getComputedStyle(el).position !== "fixed" && !clips(el))
			wide.push(el.tagName.toLowerCase() + [...el.classList].map(c => "." + c).join("") + ' "' + name(el) + '" by ' + Math.round(r.right - doc.clientWidth) + "px");
	}
	// What's drawn off the device pixel grid, so that it looks out of
	// line (app.css, "Device pixels"), at this screen's density and at
	// common phone and laptop ones: whether a width rounds evenly
	// shouldn't hang on the tour's. First, straight-edged SVG shapes (a
	// chart's bars and columns) between device pixels, smoothed: each
	// edge blurs by a different amount and neighbouring colours bleed
	// together. Icons and illustrations are curves, smoothed on purpose;
	// so is a shape with rounded corners, a gradient or a blur, and a
	// backdrop that fills its whole svg.
	const pixels = new Set();
	const densities = [devicePixelRatio, 1.25, 1.5, 1.75, 2.625, 2.75, 3];
	const off = v => densities.some(d => Math.abs(v * d - Math.round(v * d)) > 0.01);
	const label = el => el.tagName.toLowerCase() + [...el.classList].map(c => "." + c).join("");
	const paints = p => p !== "none" && p !== "transparent" && !p.startsWith("url(") && !/^rgba\(.*, 0\)$/.test(p);
	for (const el of root.querySelectorAll("svg rect, svg line")) {
		const svg = el.ownerSVGElement, cs = getComputedStyle(el);
		if (svg.closest("svg.icon, svg.art") || el.hasAttribute("rx") || el.hasAttribute("ry") || !visible(el)) continue;
		if (cs.shapeRendering === "crispedges" || getComputedStyle(svg).filter !== "none") continue;
		if (!paints(el.tagName === "rect" ? cs.fill : cs.stroke)) continue;
		const r = el.getBoundingClientRect(), b = svg.getBoundingClientRect();
		if (r.left === b.left && r.top === b.top && r.right === b.right && r.bottom === b.bottom) continue;
		if (off(r.left) || off(r.top) || off(r.right) || off(r.bottom)) pixels.add(label(svg) + " " + label(el) + ": edges between device pixels");
	}
	// A row of three or more textless painted boxes (a strip's segments)
	// whose gaps, each edge rounded to the device pixel as Chrome paints
	// it, come out at different widths.
	for (const el of root.querySelectorAll("*")) {
		const kids = [...el.children].filter(k => visible(k) && !k.textContent.trim() && paints(getComputedStyle(k).backgroundColor));
		if (kids.length < 3) continue;
		const rs = kids.map(k => k.getBoundingClientRect());
		if (rs.some(r => Math.abs(r.top - rs[0].top) > 0.01 || Math.abs(r.height - rs[0].height) > 0.01)) continue;
		for (const d of densities) {
			const gaps = new Set(rs.slice(1).map((r, i) => Math.round(r.left * d) - Math.round(rs[i].right * d)));
			if (gaps.size > 1) {
				pixels.add(label(el) + ": gaps of " + [...gaps].sort().join(" and ") + " device pixels at " + d + "x");
				break;
			}
		}
	}
	return {
		pixels: [...pixels],
		wide: wide.slice(0, 3),
		overflow: doc.scrollWidth - doc.clientWidth,
		unlabeled,
		noAlt: [...root.querySelectorAll("img")].filter(i => !i.hasAttribute("alt")).length,
		h1: !!document.querySelector("h1"),
		small: [...small],
		spills: ` + spillsIn + `(root === document ? document.body : root),
	};
})`

// spillsIn lists text inside root that sticks out of the sides of the box
// it sits in (the nearest element with a border, background or shadow),
// as a word too long for a chip, or, along with that box, out of what cuts
// it off, as a chip too wide for a card. Text that scrolls, ends in an ellipsis or is only for screen readers is meant to.
var spillsIn = `(root => {
	const visible = el => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== "hidden"; };
	const name = el => (el.getAttribute("aria-label") || el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 40);
	const boxed = cs => parseFloat(cs.borderLeftWidth) > 0 || cs.backgroundColor !== "rgba(0, 0, 0, 0)" || cs.boxShadow !== "none";
	const meant = cs => ["auto", "scroll"].includes(cs.overflowX) || cs.textOverflow === "ellipsis" || cs.clipPath === "inset(50%)";
	const past = (el, cs, r) => {
		const b = el.getBoundingClientRect();
		return Math.max(b.left + parseFloat(cs.borderLeftWidth) - r.left, r.right - b.right + parseFloat(cs.borderRightWidth));
	};
	const spills = [];
	const range = document.createRange();
	for (const el of root.querySelectorAll("*")) {
		const texts = [...el.childNodes].filter(n => n.nodeType === Node.TEXT_NODE && n.textContent.trim());
		if (!texts.length || el.closest("svg") || !visible(el)) continue;
		let box = el, cs = getComputedStyle(el);
		while (box !== document.body && cs.overflowX === "visible" && !boxed(cs)) cs = getComputedStyle(box = box.parentElement);
		if (box === document.body || meant(cs)) continue;
		const rects = [];
		for (const t of texts) {
			range.selectNodeContents(t);
			rects.push(...[...range.getClientRects()].filter(r => r.width > 0));
		}
		let over = Math.max(0, ...rects.map(r => past(box, cs, r)));
		let cut = box.parentElement, ccs = getComputedStyle(cut);
		while (cut !== document.body && ccs.overflowX === "visible") ccs = getComputedStyle(cut = cut.parentElement);
		if (cut !== document.body && !meant(ccs)) over = Math.max(over, ...[...rects, box.getBoundingClientRect()].map(r => past(cut, ccs, r)));
		if (over > 0.5) spills.push(el.tagName.toLowerCase() + ' "' + name(el) + '" by ' + Math.ceil(over) + "px");
	}
	return spills;
})`

// TestSpills checks spillsIn on a card 100 pixels wide.
func TestSpills(t *testing.T) {
	s := start(t)
	s.open("/settings")
	for name, c := range map[string]struct{ card, chip, want string }{
		"fits":                  {"overflow: hidden", "width: 60px", "[]"},
		"a chip too wide":       {"overflow: hidden", "width: 140px", `[span "Word" by 40px]`},
		"one too wide, not cut": {"", "width: 140px", "[]"},
		"in a row that scrolls": {"overflow-x: auto", "width: 140px", "[]"},
		"text too wide":         {"", "width: 10px", `[span "Word" by `},
	} {
		got := step(s, name, chromedp.Evaluate[[]string](fmt.Sprintf(`(() => {
			const card = document.createElement("div"), chip = document.createElement("span");
			card.style.cssText = "position: absolute; width: 100px; background: white; %s";
			chip.style.cssText = "display: block; background: teal; font: 16px monospace; white-space: nowrap; %s";
			chip.textContent = "Word";
			card.append(chip);
			const root = document.createElement("div");
			root.append(card);
			document.body.append(root);
			const out = %s(root);
			root.remove();
			return out;
		})()`, c.card, c.chip, spillsIn)))
		if !strings.HasPrefix(fmt.Sprint(got), c.want) {
			t.Errorf("%s: %v, want %s", name, got, c.want)
		}
	}
}

// visit checks the page that's open, as path, then each sheet, menu and
// fold on it.
func (tr *tour) visit(path string) {
	tr.s.t.Helper()
	tr.audit(tr.s, path, "", nil)
	tr.openEach(path, "", "")
}

// foldsJS lists the closed <details> a tap can open, in page order:
// those showing in the page, or inside the one marked open (within). Each
// is marked (data-tour) to find again, and named for its screenshot by
// its data-hook, id or classes, numbered when several share them; of
// those in a list's rows (each row's menu), only the first counts. Each
// comes with its shape (a hash of its elements with their classes, hooks
// and fields, and which are checked, but not their text, links or how
// many times a row repeats) and whether it is in main.
const foldsJS = `(within => {
	const root = within ? document.querySelector('[data-tour="' + within + '"]') : document;
	const visible = el => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== "hidden"; };
	const shape = el => {
		let s = el.tagName;
		for (const a of ["class", "name", "type", "role", "data-hook", "hidden", "open", "disabled"]) {
			if (el.hasAttribute(a)) s += "[" + a + "=" + el.getAttribute(a) + "]";
		}
		if (el.matches("input[type=radio], input[type=checkbox]")) s += "[" + el.value + (el.checked ? "*" : "") + "]";
		const kids = [];
		for (const c of el.children) {
			const k = shape(c);
			if (k !== kids.at(-1)) kids.push(k);
		}
		return s + "(" + kids.join() + ")";
	};
	const hash = str => {
		let h = 2166136261;
		for (let i = 0; i < str.length; i++) h = Math.imul(h ^ str.charCodeAt(i), 16777619);
		return (h >>> 0).toString(36);
	};
	const seen = new Map(), out = [];
	for (const d of root.querySelectorAll("details:not([open])")) {
		const s = d.querySelector(":scope > summary");
		if (!s || !visible(s)) continue;
		const name = (d.dataset.hook || s.dataset.hook || d.id || [...d.classList].join("-") || "details").replace(/[^a-zA-Z0-9-]+/g, "-");
		const n = (seen.get(name) || 0) + 1;
		if (n > 1 && d.closest("li, tr")) continue;
		seen.set(name, n);
		d.dataset.tour ||= String(document.querySelectorAll("[data-tour]").length + 1);
		out.push([d.dataset.tour, n > 1 ? name + "-" + n : name, hash(shape(d)), String(!!d.closest("main"))]);
	}
	return out;
})`

// toggleJS taps a marked <details>' summary, as a person would, and
// reports whether the tap left the page as it was (no navigation).
const toggleJS = `(id => {
	window.tourHere = location.href;
	const d = document.querySelector('[data-tour="' + id + '"]');
	d.querySelector(":scope > summary").click();
	return true;
})`

// idSegment is a row's ID in a path, with its title after it or not.
var idSegment = regexp.MustCompile(`/[0-9]+(-[^/]*)?(/|$)`)

// openEach opens, checks and closes each fold within the open one marked
// within ("" for the page), and those inside each in turn. It opens one
// fold of each kind: its name and shape, on the same route (an entry's
// sheets are the same on every entry of its kind and state), or on any
// page for those outside main (the header's menus).
func (tr *tour) openEach(path, within, prefix string) {
	s := tr.s
	s.t.Helper()
	arg, _ := json.Marshal(within)
	folds := step(s, "folds on "+path, chromedp.Evaluate[[][4]string](foldsJS+"("+string(arg)+")"))
	route, _, _ := strings.Cut(path, "?")
	route = idSegment.ReplaceAllString(route, "/{id}$2")
	for _, f := range folds {
		id, name := f[0], prefix+f[1]
		kind := name + " " + f[2]
		if f[3] == "true" {
			kind = route + " " + kind
		}
		if tr.checked[kind] {
			continue
		}
		tr.checked[kind] = true
		arg, _ := json.Marshal(id)
		step(s, "open "+name, chromedp.Evaluate[bool](toggleJS+"("+string(arg)+")"))
		s.settle()
		if !step(s, "still on "+path, chromedp.Evaluate[bool](`window.tourHere === location.href`)) {
			s.t.Errorf("%s %s: opening %s left the page", tr.setup.name, path, name)
			s.open(path)
			return
		}
		root := step(s, "opened "+name, chromedp.Evaluate[bool](`document.querySelector('[data-tour=`+string(arg)+`]').open`))
		if root {
			tr.audit(s, path, name, &id)
			tr.openEach(path, id, name+"~")
			// It shuts at once: with less motion, nothing slides.
			step(s, "close "+name, chromedp.Evaluate[bool](toggleJS+"("+string(arg)+")"))
		}
	}
}

// audit checks what's open: the page, as path, or the fold marked
// within, named fold. It screenshots it when the tour keeps them.
func (tr *tour) audit(s *session, path, fold string, within *string) {
	s.t.Helper()
	root := "document"
	where := tr.setup.name + " " + path
	if within != nil {
		root = `document.querySelector('[data-tour="` + *within + `"]')`
		where += " ~" + fold
	}
	script := tourScript + "(" + root + ")"
	if tr.setup.mobile {
		// Chrome's synthetic mouse moves after a tap show a mouse's
		// controls (app.js, "mouse"), which a phone doesn't.
		script = `(document.documentElement.classList.remove("mouse"), ` + script + `)`
	}
	a := step(s, "audit "+where, chromedp.Evaluate[audit](script))
	a.Axe = s.axe(root)
	if a.Overflow > 0 {
		s.t.Errorf("%s: scrolls sideways by %dpx: %v", where, a.Overflow, a.Wide)
	}
	if len(a.Unlabeled) > 0 {
		s.t.Errorf("%s: fields without a label: %v", where, a.Unlabeled)
	}
	if a.NoAlt > 0 {
		s.t.Errorf("%s: %d images without alt", where, a.NoAlt)
	}
	if !a.H1 {
		s.t.Errorf("%s: no h1", where)
	}
	if len(a.Spills) > 0 {
		s.t.Errorf("%s: text out of its box: %v", where, a.Spills)
	}
	if len(a.Axe) > 0 {
		s.t.Errorf("%s: axe: %v", where, a.Axe)
	}
	if len(a.Pixels) > 0 {
		s.t.Errorf("%s: drawn off the device pixel grid: %v", where, a.Pixels)
	}
	if len(a.Small) > 0 {
		if strictTapTargets {
			s.t.Errorf("%s: tap targets under %dpx: %v", where, minTarget, a.Small)
		} else {
			s.t.Logf("%s: %d tap targets under %dpx", where, len(a.Small), minTarget)
		}
	}
	label := path
	if fold != "" {
		label += " ~" + fold
	}
	tr.rep.add(tr.setup.name, label, a)
	if tr.shots == "" {
		return
	}
	dir := filepath.Join(tr.shots, tr.setup.name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.t.Fatal(err)
	}
	slug := strings.Trim(regexp.MustCompile(`[^a-zA-Z0-9]+`).ReplaceAllString(path, "_"), "_")
	if slug == "" {
		slug = "home"
	}
	if fold != "" {
		slug += "~" + fold
	}
	png := step(s, "screenshot "+where, chromedp.CaptureScreenshot())
	if err := os.WriteFile(filepath.Join(dir, slug+".png"), png, 0o644); err != nil {
		s.t.Fatal(err)
	}
	if fold != "" {
		return
	}
	// The tab bar is fixed to the screen; in a full-page shot it would
	// sit in the middle of the page. Unfix it from script (an injected
	// <style> is blocked by the CSP), but not the side rail it becomes
	// on a wide screen, which a full page shows down its side.
	step(s, "unfix the tab bar", chromedp.Evaluate[bool](`(() => {
		const n = document.querySelector("nav.tabs");
		if (n && !matchMedia("(min-width: 60rem)").matches) n.style.position = "static";
		return true;
	})()`))
	png = step(s, "full screenshot "+where, chromedp.FullScreenshot(100))
	step(s, "put the tab bar back", chromedp.Evaluate[bool](`document.querySelector("nav.tabs")?.style.removeProperty("position"), true`))
	if err := os.WriteFile(filepath.Join(dir, slug+".full.png"), png, 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// report collects the tour's findings for report.txt.
type report struct {
	mu    sync.Mutex
	lines map[string][]string // setup → lines
}

func (r *report) add(setup, path string, a audit) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lines == nil {
		r.lines = map[string][]string{}
	}
	var f []string
	if a.Overflow > 0 {
		f = append(f, fmt.Sprintf("  scrolls sideways by %dpx", a.Overflow))
	}
	for _, u := range a.Unlabeled {
		f = append(f, "  no label: "+u)
	}
	if a.NoAlt > 0 {
		f = append(f, fmt.Sprintf("  %d images without alt", a.NoAlt))
	}
	if !a.H1 {
		f = append(f, "  no h1")
	}
	for _, sm := range a.Small {
		f = append(f, "  small tap target: "+sm)
	}
	for _, sp := range a.Spills {
		f = append(f, "  spills out of its box: "+sp)
	}
	for _, x := range a.Axe {
		f = append(f, "  axe: "+x)
	}
	for _, p := range a.Pixels {
		f = append(f, "  off the device pixel grid: "+p)
	}
	if len(f) > 0 {
		r.lines[setup] = append(r.lines[setup], path+"\n"+strings.Join(f, "\n"))
	}
}

// save writes every setup's findings so far, so the last setup to finish
// writes them all.
func (r *report) save(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return os.WriteFile(path, []byte(r.text()), 0o644)
}

func (r *report) text() string {
	var b strings.Builder
	setups := make([]string, 0, len(r.lines))
	for k := range r.lines {
		setups = append(setups, k)
	}
	sort.Strings(setups)
	for _, k := range setups {
		fmt.Fprintf(&b, "== %s\n%s\n\n", k, strings.Join(r.lines[k], "\n"))
	}
	if b.Len() == 0 {
		return "Nothing found.\n"
	}
	return b.String()
}
