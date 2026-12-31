// Package e2e drives the real app in headless Chrome: it builds
// cmd/niuet, runs `niuet serve` on a scratch database behind a small
// proxy that adds the identity header (Tailscale Serve's job in
// production), and taps through pages on a phone-sized screen.
//
// Chrome is found through NIUET_E2E_CHROME, then the cache folder that
// getchrome.sh fills, then the usual names on PATH. Without one the tests
// skip, unless CI is set. Chrome runs sandboxed unless CI or
// NIUET_E2E_NO_SANDBOX=1 is set. With NIUET_E2E_COVER=FILE (make cover),
// the statements the tests ran in the app go into that coverage profile.
// Nothing leaves the machine.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	cdplog "github.com/chromedp/cdproto/log"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

const (
	login = "e2e@example.com"
	// otherLogin is let in too: someone the house hasn't seen yet.
	otherLogin = "other@example.com"
	// stepTimeout bounds one action: a wait that takes longer is a failure.
	stepTimeout = 15 * time.Second
	// tick is how often a wait looks again: about a frame.
	tick = 20 * time.Millisecond
	// stillFor is how long a page stays still to count as settled.
	stillFor = 50 * time.Millisecond
	// Phone-sized screen (a common Android size).
	screenW, screenH = 412, 915
)

var (
	appBinary  string          // the niuet binary built for this run
	demoBinary string          // niuet-demo, which seeds the demo house
	scratch    string          // this run's temporary folder
	browserCtx context.Context // the shared browser; each test gets its own browser context
	skipReason string          // why tests skip, when no Chrome was found
)

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	chrome := findChrome()
	if chrome == "" {
		skipReason = "no Chrome found: set NIUET_E2E_CHROME, or run e2e/getchrome.sh"
		if os.Getenv("CI") != "" {
			fmt.Fprintln(os.Stderr, "e2e:", skipReason, "(CI is set, so this fails)")
			return 1
		}
		return m.Run()
	}

	tmp, err := os.MkdirTemp("", "niuet-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	defer os.RemoveAll(tmp)
	scratch = tmp
	appBinary = filepath.Join(tmp, "niuet")
	demoBinary = filepath.Join(tmp, "niuet-demo")
	// For make cover the binaries are built to record coverage, and every
	// run of them writes it into a folder.
	coverArgs := []string{}
	profile := os.Getenv("NIUET_E2E_COVER")
	if profile != "" {
		coverArgs = []string{"-cover", "-coverpkg=github.com/mechie/niuet/..."}
		counters := filepath.Join(tmp, "cover")
		if err := os.Mkdir(counters, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "e2e:", err)
			return 1
		}
		os.Setenv("GOCOVERDIR", counters)
	}
	for _, b := range [][2]string{{appBinary, "./cmd/niuet"}, {demoBinary, "./cmd/niuet-demo"}} {
		build := exec.Command("go", append(append([]string{"build"}, coverArgs...), "-o", b[0], b[1])...)
		build.Dir = ".." // the repo root
		if out, err := build.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "e2e: building %s: %v\n%s", b[1], err, out)
			return 1
		}
	}

	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chrome),
		chromedp.UserDataDir(filepath.Join(tmp, "chrome")),
		// A mouse (a fine pointer that hovers), which headless Chrome
		// lacks; tabs that emulate touch (all but the tour's desktop) are
		// a phone's instead.
		chromedp.Flag("blink-settings", "primaryPointerType=4,availablePointerTypes=4,primaryHoverType=2,availableHoverTypes=2"),
	)
	// Ubuntu 24.04 (CI's runners) only lets programs with an AppArmor
	// profile create user namespaces, which the sandbox needs.
	if os.Getenv("CI") != "" || os.Getenv("NIUET_E2E_NO_SANDBOX") == "1" {
		opts = append(opts, chromedp.NoSandbox)
	}
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancelAlloc()
	ctx, cancel := chromedp.NewContext(allocCtx, chromedp.WithErrorf(debugf), chromedp.WithLogf(debugf))
	defer cancel()
	if err := chromedp.Do(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: starting %s: %v\n", chrome, err)
		return 1
	}
	browserCtx = ctx
	code := m.Run()
	if profile != "" {
		if out, err := exec.Command("go", "tool", "covdata", "textfmt", "-i="+os.Getenv("GOCOVERDIR"), "-o", profile).CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "e2e: coverage: %v\n%s", err, out)
			return 1
		}
	}
	return code
}

// debugf shows chromedp's own messages only when NIUET_E2E_DEBUG is set.
func debugf(format string, args ...any) {
	if os.Getenv("NIUET_E2E_DEBUG") != "" {
		fmt.Fprintf(os.Stderr, "chromedp: "+format+"\n", args...)
	}
}

func findChrome() string {
	if p := os.Getenv("NIUET_E2E_CHROME"); p != "" {
		return p
	}
	if out, err := exec.Command("sh", "getchrome.sh", "path").Output(); err == nil {
		p := strings.TrimSpace(string(out))
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	for _, name := range []string{"chrome-headless-shell", "headless-shell", "google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// app is a running `niuet serve`: its socket and data folder.
type app struct {
	sock, data string
	transport  *http.Transport
	sessions   []*session // in it
}

// startApp runs `niuet serve` on a fresh database (seeded as c says)
// with its clock in c.serverTZ.
func startApp(t *testing.T, c config) *app {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{"data", "backups"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if c.seed {
		seed := demoHouse
		if c.long {
			seed = longHouse
		}
		demo, err := seed()
		if err != nil {
			t.Fatalf("seeding: %v", err)
		}
		if err := os.CopyFS(filepath.Join(dir, "data"), os.DirFS(demo)); err != nil {
			t.Fatal(err)
		}
	}
	// A socket in the test's folder, not a port, so parallel tests can't
	// pick the same address.
	sock := filepath.Join(dir, "app.sock")
	var logs syncBuffer
	cmd := exec.Command(appBinary, "serve")
	cmd.Env = []string{
		"NIUET_ADDR=unix:" + sock,
		"NIUET_DATA_DIR=" + filepath.Join(dir, "data"),
		"NIUET_BACKUP_DIR=" + filepath.Join(dir, "backups"),
		"NIUET_ALLOWED_LOGINS=" + login + "," + otherLogin,
		"NIUET_MCP_ADDR=unix:" + filepath.Join(dir, "mcp.sock"),
		"NIUET_MCP_URL=https://niuet-mcp.example.ts.net",
		"NIUET_APP_URL=https://niuet.example.ts.net",
		"TZ=" + c.serverTZ,
		"NIUET_UNDO_DAYS=35",             // as the demo house (demo.UndoDays)
		"HTTPS_PROXY=http://127.0.0.1:1", // nobody's: a notification goes nowhere
	}
	if dir := os.Getenv("GOCOVERDIR"); dir != "" {
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+dir)
	}
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			cmd.Process.Kill()
			<-done
		}
		if t.Failed() {
			t.Logf("app log:\n%s", logs.String())
		}
	})

	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", sock)
	}}
	t.Cleanup(transport.CloseIdleConnections)
	deadline := time.Now().Add(30 * time.Second)
	for {
		res, err := (&http.Client{Transport: transport}).Get("http://app/healthz")
		if err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("app didn't become healthy: %v\n%s", err, logs.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	return &app{sock: sock, data: filepath.Join(dir, "data"), transport: transport}
}

// demoHouse seeds the demo house once per run, in a data folder each app
// that starts with it copies; longHouse, the one whose every text is long.
var (
	demoHouse = sync.OnceValues(func() (string, error) { return seedHouse("demo") })
	longHouse = sync.OnceValues(func() (string, error) { return seedHouse("long", "-long") })
)

func seedHouse(name string, args ...string) (string, error) {
	dir := filepath.Join(scratch, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", err
	}
	if out, err := exec.Command(demoBinary, append(args, "-db", filepath.Join(dir, "niuet.db"), "-login", login)...).CombinedOutput(); err != nil {
		return "", fmt.Errorf("%v\n%s", err, out)
	}
	return dir, nil
}

// proxy returns the URL of a proxy in front of the app that signs
// requests in as login, called name, and drops them while away, which
// returns true for each that's to be dropped.
func (a *app) proxy(t *testing.T, login, name string, away func(path string) bool) string {
	t.Helper()
	target := &url.URL{Scheme: "http", Host: "app"}
	rp := &httputil.ReverseProxy{Transport: a.transport, Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = r.In.Host
		r.Out.Header.Set("Tailscale-User-Login", login)
		r.Out.Header.Set("Tailscale-User-Name", name)
		// The tests read English text, whatever the machine's locale.
		r.Out.Header.Set("Accept-Language", "en")
	}}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if away(r.URL.RequestURI()) {
			panic(http.ErrAbortHandler)
		}
		rp.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	return proxy.URL
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// session is one test's app and browser tab.
type session struct {
	t     *testing.T
	ctx   context.Context
	app   *app
	c     config
	login string
	base  string
	taps  int // taps and clicks so far

	mu       sync.Mutex
	away     bool
	dropped  map[string]time.Time // when each URL was last asked for while away
	problems []string             // console errors, exceptions, CSP violations, error pages
	errorAt  []string             // the URLs that are meant to answer with an error
}

type config struct {
	serverTZ, browserTZ string
	noJS                bool
	seed                bool  // start with the demo house (internal/demo)
	long                bool  // whose every name, title and text is long
	width, height       int64 // the screen, in CSS pixels; 0: the default phone
}

// seeded starts the app with the demo house.
func seeded(c *config) { c.seed = true }

// seededLong starts it with the demo house where every name, title and
// text is long, the signed-in person's name too.
func seededLong(c *config) { c.seed, c.long = true, true }

type option func(*config)

// zones runs the server's clock in one zone and the browser in another.
func zones(server, browser string) option {
	return func(c *config) { c.serverTZ, c.browserTZ = server, browser }
}

// withoutJS turns off JavaScript in the tab.
func withoutJS(c *config) { c.noJS = true }

// start launches an app and opens a tab on it, in its own browser context
// (no cookies or service workers shared with other tests).
func start(t *testing.T, opts ...option) *session {
	t.Helper()
	if skipReason != "" {
		t.Skip(skipReason)
	}
	// Each test has its own app and browser context, so they can overlap.
	t.Parallel()
	// By default both clocks are in UTC, so app.js finds the zone the
	// page was drawn in and never reloads it.
	c := config{serverTZ: "UTC", browserTZ: "UTC", width: screenW, height: screenH}
	for _, o := range opts {
		o(&c)
	}
	return newSession(t, startApp(t, c), c, login)
}

// as opens a tab of its own on the same app, signed in as another login
// (otherLogin).
func (s *session) as(login string) *session {
	s.t.Helper()
	return newSession(s.t, s.app, s.c, login)
}

func newSession(t *testing.T, a *app, c config, login string) *session {
	t.Helper()
	ctx, cancel := chromedp.NewContext(browserCtx, chromedp.WithNewBrowserContext())
	t.Cleanup(cancel)
	s := &session{t: t, ctx: ctx, app: a, c: c, login: login}
	name := "E2E Tester"
	if c.long {
		name = "Maximiliana Extraordinarily-Unforgettable of the Northern Mountains"
	}
	s.base = a.proxy(t, login, name, s.drop)
	err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
		if _, err := cdp.Call(ctx, tg, emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{
			Width: c.width, Height: c.height, DeviceScaleFactor: 2.625, Mobile: true,
			ScreenOrientation: &emulation.ScreenOrientation{Type: emulation.ScreenOrientationTypePortraitPrimary},
		}); err != nil {
			return err
		}
		if _, err := cdp.Call(ctx, tg, emulation.SetTouchEmulationEnabled, emulation.SetTouchEmulationEnabledParams{Enabled: true, MaxTouchPoints: 5}); err != nil {
			return err
		}
		if _, err := cdp.Call(ctx, tg, emulation.SetTimezoneOverride, emulation.SetTimezoneOverrideParams{TimezoneID: c.browserTZ}); err != nil {
			return err
		}
		if _, err := cdp.Call(ctx, tg, emulation.SetScriptExecutionDisabled, emulation.SetScriptExecutionDisabledParams{Value: c.noJS}); err != nil {
			return err
		}
		return reportViolations(ctx, tg)
	}))
	if err != nil {
		t.Fatalf("setting up the tab: %v", err)
	}
	if err := s.watch(); err != nil {
		t.Fatalf("watching the tab: %v", err)
	}
	a.sessions = append(a.sessions, s)
	t.Cleanup(s.finish)
	return s
}

// violationWorld is where the tab listens for CSP violations, Trusted
// Types' included: a world of its own, so pages can't see or call it.
const violationWorld = "e2e-csp"

// violationScript reports each violation on every page the tab opens,
// naming the directive, the line and what was refused. Chrome also logs
// each one as an error, which watch's logs catch, but in words that change
// between versions. A page written in place (app.js's post) drops this
// listener with its own; Chrome's log still reports a violation there
// ("This document requires 'TrustedHTML' assignment").
const violationScript = `document.addEventListener("securitypolicyviolation", e => cspViolation(JSON.stringify({
	directive: e.effectiveDirective, blocked: e.blockedURI, at: e.sourceFile + ":" + e.lineNumber, sample: e.sample,
})), true)`

func reportViolations(ctx context.Context, tg *chromedp.Target) error {
	if _, err := cdp.Call(ctx, tg, runtime.AddBinding, runtime.AddBindingParams{Name: "cspViolation", ExecutionContextName: violationWorld}); err != nil {
		return err
	}
	_, err := cdp.Call(ctx, tg, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{Source: violationScript, WorldName: violationWorld})
	return err
}

// watch records what a healthy page never produces. It listens rather
// than ranging over chromedp.Events, whose goroutines could record an error
// after finish has looked: with Listen, what arrives before an action's
// reply is recorded before the action returns.
func (s *session) watch() error {
	return chromedp.Listen(s.ctx, func(ev any) {
		switch ev := ev.(type) {
		case *runtime.EventBindingCalled:
			if ev.Name == "cspViolation" {
				s.problem("CSP violation: %s", ev.Payload)
			}
		case *runtime.EventExceptionThrown:
			d := ev.ExceptionDetails
			msg := d.Text
			if d.Exception != nil {
				msg += " " + d.Exception.Description
			}
			// A page's crossfade (app.css) that Chrome drops because the
			// service worker is still installing (a session's first pages)
			// rejects a promise no page can catch; the page just appears.
			if strings.Contains(msg, "ViewTransition opt-in disabled") {
				return
			}
			s.problem("exception: %s (%s:%d)", msg, d.URL, d.LineNumber)
		case *runtime.EventConsoleAPICalled:
			if ev.Type == runtime.ConsoleAPICalledTypeError || ev.Type == runtime.ConsoleAPICalledTypeAssert {
				var args []string
				for _, a := range ev.Args {
					args = append(args, a.Description+string(a.Value))
				}
				s.problem("console.%s: %s", ev.Type, strings.Join(args, " "))
			}
		case *cdplog.EventEntryAdded:
			// CSP violations arrive here as errors from the "security"
			// source; failed loads as errors from "network".
			if e := ev.Entry; e.Level == cdplog.EntryLevelError && s.wasDropped(e) {
				return
			} else if e.Level == cdplog.EntryLevelError && (e.Source != cdplog.EntrySourceNetwork || !s.mayFail(e.URL)) {
				s.problem("log (%s): %s %s", e.Source, e.Text, e.URL)
			}
		case *network.EventResponseReceived:
			if r := ev.Response; r.Status >= 400 && !s.mayFail(r.URL) {
				s.problem("HTTP %d for %s", r.Status, r.URL)
			}
		}
	})
}

// expectError says that urls answer with an error status, which is then no
// problem; any other error there still is.
func (s *session) expectError(urls ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.errorAt = urls
}

func (s *session) mayFail(url string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.errorAt, url)
}

// offline runs do with the app out of reach, as on a phone without
// signal.
func (s *session) offline(do func()) {
	s.t.Helper()
	set := func(away bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.away = away
	}
	set(true)
	do()
	set(false)
}

func (s *session) drop(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.away {
		if s.dropped == nil {
			s.dropped = map[string]time.Time{}
		}
		s.dropped[s.base+path] = time.Now()
	}
	return s.away
}

// wasDropped is whether e is what the browser says of a request that was
// dropped. It may be told later, but it failed then.
func (s *session) wasDropped(e *cdplog.Entry) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.dropped[e.URL]
	return ok && strings.Contains(e.Text, "net::ERR_") && time.UnixMilli(int64(e.Timestamp)).Before(at.Add(time.Second))
}

func (s *session) problem(format string, args ...any) {
	p := fmt.Sprintf(format, args...)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.problems = append(s.problems, p)
}

// takeProblems returns and forgets what watch recorded.
func (s *session) takeProblems() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.problems
	s.problems = nil
	return p
}

// finish fails the test on recorded problems and, for a failed test, saves
// a screenshot and the page's HTML. Those of the app's other sessions count
// too: the first to finish has to know that the test failed.
func (s *session) finish() {
	for _, o := range s.app.sessions {
		for _, p := range o.takeProblems() {
			s.t.Errorf("browser (%s): %s", o.login, p)
		}
	}
	if !s.t.Failed() {
		return
	}
	dir := os.Getenv("NIUET_E2E_ARTIFACTS")
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "niuet-e2e-artifacts")
	}
	dir = filepath.Join(dir, strings.NewReplacer("/", "_", " ", "_").Replace(s.t.Name()))
	if s.login != login {
		dir = filepath.Join(dir, s.login)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.t.Logf("artifacts: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, stepTimeout)
	defer cancel()
	if png, err := chromedp.Run(ctx, chromedp.FullScreenshot(100)); err == nil {
		os.WriteFile(filepath.Join(dir, "screenshot.png"), png, 0o644)
	}
	if html, err := chromedp.Run(ctx, chromedp.OuterHTML(chromedp.CSS("html"))); err == nil {
		os.WriteFile(filepath.Join(dir, "page.html"), []byte(html), 0o644)
	}
	loc, _ := chromedp.Run(ctx, chromedp.Location())
	s.t.Logf("last page %s; screenshot and HTML in %s", loc, dir)
}

// step runs one action with a timeout and fails the test if it fails.
func step[T any](s *session, what string, a chromedp.Action[T]) T {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(s.ctx, stepTimeout)
	defer cancel()
	v, err := chromedp.Run(ctx, a)
	if err != nil {
		s.t.Fatalf("%s: %v", what, err)
	}
	return v
}

// open loads a path and checks the page.
func (s *session) open(path string) {
	s.t.Helper()
	res := step(s, "open "+path, chromedp.NavigateResponse(s.base+path))
	if res.Status != http.StatusOK {
		s.t.Fatalf("open %s: HTTP %d", path, res.Status)
	}
	s.settle()
	s.checkPage()
}

// tap taps an element that changes the page in place (a chip, a summary).
// Taps and typing wait for the element to be visible: a tap's effect, such
// as opening a details element, can land after the call returns.
func (s *session) tap(sel string) {
	s.t.Helper()
	s.taps++
	s.reach(sel)
	step(s, "tap "+sel, chromedp.Tap(chromedp.CSS(sel), chromedp.NodeVisible))
}

// tapToLoad taps an element that loads a new page (a link, a submit
// button) and waits for that page.
func (s *session) tapToLoad(sel string) {
	s.t.Helper()
	s.taps++
	s.reach(sel)
	step(s, "tap "+sel, chromedp.WaitEvent(page.LoadEventFired, nil, chromedp.Tap(chromedp.CSS(sel), chromedp.NodeVisible)))
	s.settle()
	s.checkPage()
}

// reach scrolls an element to the middle of the screen, as a thumb would
// before tapping it: at the edge, the fixed tab bar can cover it and catch
// the tap. It fails when something still covers the element.
func (s *session) reach(sel string) {
	s.t.Helper()
	step(s, "wait for "+sel, chromedp.WaitVisible(chromedp.CSS(sel)))
	s.settle()
	arg, _ := json.Marshal(sel)
	hit := step(s, "scroll to "+sel, chromedp.Evaluate[bool](`((sel) => {
		const e = document.querySelector(sel);
		e.scrollIntoView({block: "center", inline: "center"});
		const r = e.getBoundingClientRect();
		const at = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
		return e === at || e.contains(at);
	})(`+string(arg)+`)`))
	if !hit {
		s.t.Fatalf("tap %s: another element covers it", sel)
	}
}

// settle waits for what's moving on the page (a page fading in, a
// section sliding open, a row gliding to its place) to come to rest, as a
// thumb would before the next tap; meanwhile a page fading in takes no
// taps. It polls rather than awaits in the page, so it works without
// JavaScript too, after a moment for a page just loaded to start its
// transition. Long or endless animations (a spinner, the loading bar) and
// scroll-driven ones don't count.
func (s *session) settle() {
	s.t.Helper()
	time.Sleep(tick)
	// Still for a while: what an animation does when it ends (a fold
	// closing its <details>) runs a moment after it stops.
	var since time.Time
	s.eventually("the page to settle", func(ctx context.Context) bool {
		still, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`!document.activeViewTransition &&
			!document.getAnimations().some(a => a.timeline === document.timeline && a.effect &&
				a.effect.getComputedTiming().endTime <= 1000 && (a.playState === "running" || a.pending))`))
		if err != nil || !still {
			since = time.Time{}
			return false
		}
		if since.IsZero() {
			since = time.Now()
		}
		return time.Since(since) >= stillFor
	})
}

// text returns an element's visible text with whitespace collapsed.
func (s *session) text(sel string) string {
	s.t.Helper()
	return squash(step(s, "text of "+sel, chromedp.Text(chromedp.CSS(sel))))
}

func (s *session) count(sel string) int {
	s.t.Helper()
	return len(step(s, "find "+sel, chromedp.Nodes(chromedp.CSSAll(sel), chromedp.AtLeast(0))))
}

func (s *session) path() string {
	s.t.Helper()
	u, err := url.Parse(step(s, "location", chromedp.Location()))
	if err != nil {
		s.t.Fatal(err)
	}
	if u.RawQuery != "" {
		return u.Path + "?" + u.RawQuery
	}
	return u.Path
}

// Same pattern as internal/web's tests: a message ID rendered as "[id]".
var missingMessage = regexp.MustCompile(`\[[a-z_]+\.[a-z0-9_.%]*\]`)

// checkPage fails on untranslated messages.
func (s *session) checkPage() {
	s.t.Helper()
	// Not by its node, which goes when the script writes a page in its place.
	html := step(s, "page HTML", chromedp.Evaluate[string](`document.documentElement.outerHTML`))
	if m := missingMessage.FindAllString(html, -1); m != nil {
		s.t.Errorf("%s: untranslated messages %v", s.path(), m)
	}
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

func (s *session) wantText(sel, want string) {
	s.t.Helper()
	if got := s.text(sel); got != want {
		s.t.Errorf("%s on %s: got %q, want %q", sel, s.path(), got, want)
	}
}

// eventually polls cond until it holds, for conditions no single event
// signals (a page that reloads itself, a message the browser logs).
func (s *session) eventually(what string, cond func(ctx context.Context) bool) {
	s.t.Helper()
	deadline := time.Now().Add(stepTimeout)
	for {
		ctx, cancel := context.WithTimeout(s.ctx, time.Second)
		ok := cond(ctx)
		cancel()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(tick)
	}
}

// shows waits, in eventually, for an element that matches.
func (s *session) shows(sel string) func(context.Context) bool {
	return func(context.Context) bool { return s.count(sel) > 0 }
}
