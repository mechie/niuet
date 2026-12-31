//go:build site

// Package site drives the demo site (make site, into _site/) in headless
// Chrome, served as GitHub Pages serves it: run by make site-test.
package site

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/serviceworker"
	"github.com/chromedp/chromedp"
)

const dir = "../../_site"

// pages serves dir as GitHub Pages does: a missing file gets 404.html.
// With newSchema set, demo/meta.json names the next schema.
func pages(newSchema *atomic.Bool) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/demo/meta.json" && newSchema.Load() {
			b, _ := os.ReadFile(filepath.Join(dir, "demo", "meta.json"))
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(strings.Replace(string(b), `"schema":`, `"schema":1`, 1)))
			return
		}
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(r.URL.Path))); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			b, _ := os.ReadFile(filepath.Join(dir, "404.html"))
			w.Write(b)
			return
		}
		files.ServeHTTP(w, r)
	})
}

func browser(t *testing.T) context.Context {
	t.Helper()
	chrome := os.Getenv("NIUET_E2E_CHROME")
	if out, err := exec.Command("sh", "../getchrome.sh", "path").Output(); chrome == "" && err == nil {
		chrome = strings.TrimSpace(string(out))
	}
	if _, err := os.Stat(chrome); err != nil {
		if chrome, err = exec.LookPath("chromium"); err != nil {
			t.Skip("no Chrome: make chrome")
		}
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chrome), chromedp.UserDataDir(t.TempDir()), chromedp.WindowSize(412, 900))
	if os.Getenv("CI") != "" || os.Getenv("NIUET_E2E_NO_SANDBOX") == "1" {
		opts = append(opts, chromedp.NoSandbox)
	}
	// Not t.Context(): it ends before cleanups run, and reportViolations'
	// cleanup still talks to the browser. The cleanups below close it.
	actx, cancel := chromedp.NewExecAllocator(context.WithoutCancel(t.Context()), opts...)
	t.Cleanup(cancel)
	actx, cancel = context.WithTimeout(actx, 4*time.Minute)
	t.Cleanup(cancel)
	ctx, cancel := chromedp.NewContext(actx)
	t.Cleanup(cancel)
	reportViolations(t, ctx)
	return ctx
}

// reportViolations fails the test on any CSP violation, Trusted Types'
// included, on the pages the app's worker draws (they carry the app's
// policy) and on the site's own: as the e2e harness does, from a world
// of its own that pages can't see.
func reportViolations(t *testing.T, ctx context.Context) {
	t.Helper()
	const world = "site-csp"
	run(t, ctx, "listen for CSP violations", chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
		if _, err := cdp.Call(ctx, tg, runtime.AddBinding, runtime.AddBindingParams{Name: "cspViolation", ExecutionContextName: world}); err != nil {
			return err
		}
		_, err := cdp.Call(ctx, tg, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{WorldName: world,
			Source: `document.addEventListener("securitypolicyviolation", e => cspViolation(e.effectiveDirective + " " + e.sourceFile + ":" + e.lineNumber + " " + e.sample), true)`})
		return err
	}))
	var (
		mu   sync.Mutex
		seen []string
	)
	// Listen sees each event before the reply to any later command, so the
	// round trip in the cleanup delivers every violation sent before it.
	err := chromedp.Listen(ctx, func(ev any) {
		if ev, ok := ev.(*runtime.EventBindingCalled); ok && ev.Name == "cspViolation" {
			mu.Lock()
			seen = append(seen, ev.Payload)
			mu.Unlock()
		}
	})
	if err != nil {
		t.Fatalf("listen for CSP violations: %v", err)
	}
	t.Cleanup(func() {
		if ctx.Err() == nil {
			run(t, ctx, "deliver the last CSP violations", chromedp.Evaluate[int]("0"))
		} else {
			t.Errorf("the last CSP violations weren't delivered: %v", ctx.Err())
		}
		mu.Lock()
		defer mu.Unlock()
		for _, v := range seen {
			t.Errorf("CSP violation: %s", v)
		}
	})
}

func run[T any](t *testing.T, ctx context.Context, what string, a chromedp.Action[T]) T {
	t.Helper()
	v, err := chromedp.Run(ctx, a)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return v
}

func eval[T any](t *testing.T, ctx context.Context, js string) T {
	t.Helper()
	return run(t, ctx, js, chromedp.Evaluate[T](js, chromedp.EvalAwaitPromise))
}

// drawn holds once a page is drawn in the browser's time zone: on the
// first app page, app.js may set the zone and reload, which would replace
// a navigation the test starts meanwhile.
const drawn = `[undefined, Intl.DateTimeFormat().resolvedOptions().timeZone].includes(document.documentElement.dataset.tz)`

// appPage holds on an app page drawn in the browser's time zone.
const appPage = `!!document.querySelector("nav.tabs a[href='/lists']") && ` + drawn

// open goes to url and waits for an app page.
func open(t *testing.T, ctx context.Context, url string) string {
	t.Helper()
	run(t, ctx, "go to "+url, chromedp.Navigate(url))
	waitFor(t, ctx, "app page at "+url, appPage)
	return eval[string](t, ctx, `document.title`)
}

// waitFor waits up to ten seconds for js to hold on a page that has loaded.
func waitFor(t *testing.T, ctx context.Context, what, js string) {
	t.Helper()
	js = `document.readyState === "complete" && (` + js + `)`
	for range 100 {
		if ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](js, chromedp.EvalAwaitPromise)); err == nil && ok {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	at, _ := chromedp.Run(ctx, chromedp.Evaluate[string](`location.pathname + ": " + document.body.innerText.slice(0, 600)`))
	t.Fatalf("timed out waiting for %s, at %s", what, at)
}

func stopWorkers(t *testing.T, ctx context.Context) {
	t.Helper()
	run(t, ctx, "stop the worker", chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
		if _, err := cdp.Call(ctx, tg, serviceworker.Enable, cdp.Empty{}); err != nil {
			return err
		}
		_, err := cdp.Call(ctx, tg, serviceworker.StopAllWorkers, cdp.Empty{})
		return err
	}))
}

// added holds on the list's page once what the tests add is on it.
const added = `!!document.querySelector('#items [aria-label$=" Site test"]')`

// add puts it there, with the form.
func add(t *testing.T, ctx context.Context) {
	t.Helper()
	run(t, ctx, "add an item", chromedp.SendKeys(chromedp.CSS("#add input"), "Site test\r"))
	waitFor(t, ctx, "the item", added)
}

func TestSite(t *testing.T) {
	if _, err := os.Stat(filepath.Join(dir, "demo", "niuet.wasm")); err != nil {
		t.Skip("no site: make site")
	}
	var newSchema atomic.Bool
	srv := httptest.NewServer(pages(&newSchema))
	t.Cleanup(srv.Close)
	base := srv.URL
	ctx := browser(t)

	// A deep link opened before the worker exists gets the landing page,
	// and opening the demo goes on to it.
	run(t, ctx, "deep link", chromedp.Navigate(base+"/history"))
	run(t, ctx, "open the demo", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "/history", `location.pathname === "/history" && !document.querySelector("[data-open]") && `+drawn)

	// The site's address is the landing page even with the worker running,
	// from the other language's page too.
	run(t, ctx, "the site's address", chromedp.Navigate(base+"/"))
	run(t, ctx, "the landing page", chromedp.WaitVisible(chromedp.CSS("[data-open]")))
	run(t, ctx, "the Catalan page", chromedp.Click(chromedp.CSS(`a[hreflang="ca"]`)))
	waitFor(t, ctx, "/ca.html", `location.pathname === "/ca.html"`)
	// The English one turns to the language that was picked, with where to go.
	run(t, ctx, "English with a deep link", chromedp.Navigate(base+"/?to=%2Fhistory"))
	waitFor(t, ctx, "Catalan with it", `location.pathname + location.search === "/ca.html?to=%2Fhistory"`)
	run(t, ctx, "English without", chromedp.Navigate(base+"/?utm_source=example"))
	waitFor(t, ctx, "Catalan without", `location.pathname + location.search === "/ca.html"`)
	run(t, ctx, "back to English", chromedp.Click(chromedp.CSS(`a[hreflang="en"]`)))
	waitFor(t, ctx, "the English landing page", `location.pathname === "/" && document.documentElement.lang === "en" && !!document.querySelector("[data-open]")`)
	run(t, ctx, "open the demo again", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "the app's home", `location.pathname === "/cooking" && `+appPage)

	for _, p := range []string{"/cooking", "/cooking/kitchen", "/lists/1", "/notes"} {
		if title := open(t, ctx, base+p); !strings.Contains(title, "Niuet") {
			t.Errorf("%s: title %q", p, title)
		}
	}
	if got := eval[int](t, ctx, `fetch("/100%").then(r => r.status)`); got != 400 {
		t.Errorf("/100%% answers %d", got)
	}

	// The app speaks the landing page's language, whose button works after
	// a hard reload too: that leaves the page without its worker.
	run(t, ctx, "the Catalan page again", chromedp.Navigate(base+"/ca.html"))
	run(t, ctx, "a hard reload", chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
		_, err := cdp.Call(ctx, tg, page.Reload, page.ReloadParams{IgnoreCache: new(true)})
		return err
	}))
	waitFor(t, ctx, "no worker", `!!document.querySelector("[data-open]") && !navigator.serviceWorker.controller`)
	run(t, ctx, "open the demo in Catalan", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "the app in Catalan", `document.documentElement.lang === "ca" && `+appPage)

	// It opens where it was left.
	open(t, ctx, base+"/notes")
	run(t, ctx, "the landing page again", chromedp.Navigate(base+"/"))
	run(t, ctx, "open the demo where it was left", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "the notes", `location.pathname === "/notes" && `+appPage)

	open(t, ctx, base+"/lists/1")
	add(t, ctx)
	// The app waits up to a second for an answer after each form.
	if !eval[bool](t, ctx, `new Promise((done) => {
		const told = new MessageChannel();
		told.port1.onmessage = () => done(true);
		setTimeout(done, 5000, false);
		navigator.serviceWorker.controller.postMessage({changed: ["/lists/1"]}, [told.port2]);
	})`) {
		t.Error("the worker doesn't say that a change is seen to")
	}
	// The toast travels in a cookie the worker keeps for the page.
	run(t, ctx, "the list's menu", chromedp.Click(chromedp.CSS("[data-hook=list-menu] summary")))
	run(t, ctx, "clear what's ticked", chromedp.Click(chromedp.CSS(`form[action$="/clear"] button`)))
	waitFor(t, ctx, "the toast", `!!document.querySelector("[data-hook=toast]") && `+appPage)

	// A photo is a file the app writes: fs.js holds it, the worker keeps it.
	open(t, ctx, base+"/notes")
	note := eval[string](t, ctx, `document.querySelector('main a[href^="/notes/"]:not([href$="/new"], [href$="/archived"])').getAttribute("href")`)
	open(t, ctx, base+note)
	// How many photos it has, and whether they all show: off the screen
	// they wait to load.
	const photos = `document.querySelectorAll('img[src^="/photos/"]').length`
	const shown = `[...document.querySelectorAll('img[src^="/photos/"]')].every(i => (i.loading = "eager", i.complete && i.naturalWidth > 0))`
	before := eval[int](t, ctx, photos)
	eval[bool](t, ctx, `(async () => {
		const c = new OffscreenCanvas(64, 64), g = c.getContext("2d");
		g.fillStyle = "#c0392b"; g.fillRect(0, 0, 64, 64);
		const file = new File([await c.convertToBlob({type: "image/png"})], "photo.png", {type: "image/png"});
		const input = document.querySelector("[data-hook=add-photo] input[type=file]"), dt = new DataTransfer();
		dt.items.add(file); input.files = dt.files;
		input.dispatchEvent(new Event("change", {bubbles: true}));
		return true;
	})()`)
	more := fmt.Sprintf("%s === %d && %s", photos, before+1, shown)
	waitFor(t, ctx, "the photo", more)

	stopWorkers(t, ctx)
	open(t, ctx, base+"/lists/1")
	if !eval[bool](t, ctx, added) {
		t.Error("the item is gone after the worker restarted")
	}
	open(t, ctx, base+note)
	waitFor(t, ctx, "the photo after the worker restarted", more)
	// The browser keeps photos too: ask the app itself for each.
	if !eval[bool](t, ctx, `Promise.all([...document.querySelectorAll('img[src^="/photos/"]')].map(i =>
		fetch(i.src, {cache: "reload"}).then(async r => r.ok && (await r.blob()).size > 0))).then(a => a.every(Boolean))`) {
		t.Error("a photo's file is gone after the worker restarted")
	}

	newSchema.Store(true)
	stopWorkers(t, ctx)
	open(t, ctx, base+"/lists/1")
	if eval[bool](t, ctx, added) {
		t.Error("a house saved under an older schema was kept")
	}
}

// The landing page downloads nothing of the app until its button is
// pressed, keeps a deep link when its language changes, says when the demo
// didn't start and lets it be tried again, a deep link opens on this site
// whatever its slashes, and a new release keeps what was saved while it
// downloaded.
func TestLanding(t *testing.T) {
	if _, err := os.Stat(filepath.Join(dir, "demo", "niuet.wasm")); err != nil {
		t.Skip("no site: make site")
	}
	var newSchema, broken, noLibrary, clicked, release atomic.Bool
	// The app's download comes in dribs, and not all of it, until this is closed.
	var held atomic.Pointer[chan struct{}]
	hold := func() (letGo func()) {
		c := make(chan struct{})
		held.Store(&c)
		return func() { close(c) }
	}
	site := pages(&newSchema)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/demo/") && !clicked.Load() {
			t.Errorf("%s before the button was pressed", r.URL.Path)
		}
		if r.URL.Path == "/sw.js" && release.Load() {
			b, err := os.ReadFile(filepath.Join(dir, "sw.js"))
			if err != nil {
				t.Error(err)
				return
			}
			w.Header().Set("Content-Type", "text/javascript")
			w.Write(append(b, "\n// the next release\n"...))
			return
		}
		if r.URL.Path == "/demo/demo.db" && noLibrary.Load() {
			http.NotFound(w, r)
			return
		}
		switch until := held.Load(); {
		case r.URL.Path != "/demo/niuet.wasm":
		case broken.Load():
			http.NotFound(w, r)
			return
		case until != nil:
			b, err := os.ReadFile(filepath.Join(dir, "demo", "niuet.wasm"))
			if err != nil {
				t.Error(err)
				return
			}
			w.Header().Set("Content-Type", "application/wasm")
			for {
				select {
				case <-*until:
					w.Write(b)
					return
				case <-r.Context().Done():
					return
				case <-time.After(50 * time.Millisecond):
					n := len(b) / 20
					w.Write(b[:n])
					w.(http.Flusher).Flush()
					b = b[n:]
				}
			}
		}
		site.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	ctx := browser(t)

	broken.Store(true)
	run(t, ctx, "deep link", chromedp.Navigate(srv.URL+"//evil.example/x"))
	run(t, ctx, "the other language", chromedp.Click(chromedp.CSS(`a[hreflang="ca"]`)))
	waitFor(t, ctx, "the Catalan page", `document.documentElement.lang === "ca" && location.pathname === "/ca.html"`)
	clicked.Store(true)
	run(t, ctx, "open the demo", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "the failure", `!document.querySelector("[data-failed]").hidden && !document.querySelector("[data-open]").disabled`)

	// The app downloads but can't start: the worker activates all the same.
	broken.Store(false)
	noLibrary.Store(true)
	letGo := hold()
	run(t, ctx, "open it again", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "the download's progress", `(() => {
		const b = document.querySelector("[data-open]"), part = parseFloat(b.style.getPropertyValue("--downloaded"));
		return b.disabled && b.textContent === b.dataset.downloading && part > 0 && part < 1;
	})()`)
	letGo()
	waitFor(t, ctx, "the failure to start", `!document.querySelector("[data-failed]").hidden && !document.querySelector("[data-open]").disabled`)

	noLibrary.Store(false)
	run(t, ctx, "open it once more", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "the deep link on this site", `location.origin === "`+srv.URL+`" && location.pathname === "/evil.example/x" && `+drawn)

	// A deep link the browser would read as another site's (it drops the
	// tab) opens the app's home instead.
	run(t, ctx, "a deep link off the site", chromedp.Navigate(srv.URL+"/ca.html?to=%09%2F%2Fexample.invalid%2Fx"))
	run(t, ctx, "open the demo", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "the app's home", `location.origin === "`+srv.URL+`" && location.pathname === "/cooking" && `+appPage)
	// Nor one that is no address at all.
	run(t, ctx, "a deep link with no host", chromedp.Navigate(srv.URL+"/ca.html?to=%09%2F"))
	run(t, ctx, "open the demo", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "the app's home", `location.origin === "`+srv.URL+`" && location.pathname === "/cooking" && `+appPage)
	// A landing page's own query isn't a deep link.
	run(t, ctx, "a landing page with a query", chromedp.Navigate(srv.URL+"/ca.html?utm_source=example"))
	run(t, ctx, "open the demo", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "the app's home", `location.origin === "`+srv.URL+`" && location.pathname === "/cooking" && `+appPage)
	// Nor one whose dots resolve to two slashes.
	run(t, ctx, "a deep link with dots", chromedp.Navigate(srv.URL+"/ca.html?to=%2F.%2F%2Fexample.invalid%2Fx"))
	run(t, ctx, "open the demo", chromedp.Click(chromedp.CSS("[data-open]")))
	waitFor(t, ctx, "this site", `location.origin === "`+srv.URL+`" && location.pathname === "/example.invalid/x" && `+drawn)

	// A new release's worker downloads while the last one still answers;
	// what's saved meanwhile is in the library it takes over with.
	open(t, ctx, srv.URL+"/lists/1")
	release.Store(true)
	letGo = hold()
	eval[bool](t, ctx, `(navigator.serviceWorker.getRegistration().then((r) => { window.last = r.active; return r.update(); }), true)`)
	waitFor(t, ctx, "the next release installing", `navigator.serviceWorker.getRegistration().then((r) => !!r.installing)`)
	add(t, ctx)
	if !eval[bool](t, ctx, `navigator.serviceWorker.getRegistration().then((r) => !!r.installing)`) {
		t.Fatal("the next release took over before the item was saved")
	}
	letGo()
	waitFor(t, ctx, "the next release in charge", `navigator.serviceWorker.getRegistration().then((r) => !r.installing && !r.waiting && r.active !== window.last && r.active?.state === "activated")`)
	open(t, ctx, srv.URL+"/lists/1")
	if !eval[bool](t, ctx, added) {
		t.Error("the item saved while the next release downloaded is gone")
	}
}
