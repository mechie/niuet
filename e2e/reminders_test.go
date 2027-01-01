package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// A reminder set in an item's form shows on the list, with JavaScript and
// without, and goes from there.
func TestReminder(t *testing.T) {
	for name, opts := range map[string][]option{"js": {seeded}, "no js": {seeded, withoutJS}} {
		t.Run(name, func(t *testing.T) {
			s := start(t, opts...)
			s.open("/lists/5")
			s.tapToLoad(`#open a[href="/lists/5/items/23"]`)
			s.tap(`[data-hook=reminder] summary`)
			if s.count(`.often`) != 1 || step(s, "how often", chromedp.Evaluate[bool](`document.querySelector(".often").checkVisibility()`)) {
				t.Error("it asks how often before it's to repeat")
			}
			day := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
			step(s, "pick a day", chromedp.SetValue(chromedp.CSS(`[name=day]`), day))
			s.tap(`[name=repeat][value=tick]`)
			step(s, "every two", chromedp.SetValue(chromedp.CSS(`[name=every]`), "2"))
			s.tapToLoad(`form[action="/lists/5/items/23"] button.primary`)
			s.wantText(`#i23 .due`, "Tomorrow, every 2 weeks")
			// What it doesn't ask any more can't keep it from being saved.
			s.tapToLoad(`#i23 a`)
			step(s, "every none", chromedp.SetValue(chromedp.CSS(`[name=every]`), "0"))
			s.tap(`[name=repeat][value=no]`)
			s.tapToLoad(`form[action="/lists/5/items/23"] button.primary`)
			s.wantText(`#i23 .due`, "Tomorrow")
			s.tapToLoad(`#i23 a`)
			s.tapToLoad(`form[action$="/unremind"] button`)
			if s.count(`#i23 .due`) != 0 {
				t.Error("it's still there")
			}
		})
	}
}

// pushService is the browser's side of notifications, which would sign up
// with its maker's service.
const pushService = `
	Object.defineProperty(Notification, "permission", { get: function () { return localStorage.may || "default"; } });
	Notification.requestPermission = function () {
		if (!navigator.userActivation.isActive) return Promise.reject(new Error("nobody tapped"));
		return Promise.resolve(localStorage.may = localStorage.will || "granted");
	};
	(function () {
		var sub = function () {
			if (!localStorage.sub) return null;
			return { endpoint: localStorage.sub, toJSON: function () { return { keys: { auth: "AAAAAAAAAAAAAAAAAAAAAA", p256dh: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4" } }; },
				unsubscribe: function () { localStorage.removeItem("sub"); return Promise.resolve(true); } };
		};
		PushManager.prototype.getSubscription = function () { return Promise.resolve(sub()); };
		PushManager.prototype.subscribe = function (o) {
			if (o.applicationServerKey.length !== 87 || localStorage.broken) return Promise.reject(new Error("no"));
			localStorage.sub = "https://web.push.apple.com/one";
			return Promise.resolve(sub());
		};
	})();`

// Notifications are turned on with a tap, are the phone's from then on,
// and stay off once turned off from another.
func TestNotifications(t *testing.T) {
	s := start(t, seeded)
	s.onEach(pushService)
	const button = `[data-push] button:not([hidden])`
	set := func(key, value string) {
		t.Helper()
		step(s, "set "+key, chromedp.Evaluate[string](`localStorage.`+key+` = "`+value+`"`))
	}
	s.open("/settings")
	devices := s.count(`[data-hook=device]`) // the demo's
	s.eventually("they can be turned on", s.shows(button))

	set("broken", "yes")
	s.tap(button)
	s.eventually("it says it failed", s.shows(`[data-push-says=failed]:not([hidden])`))
	step(s, "mend it", chromedp.Evaluate[bool](`delete localStorage.broken`))
	s.tapToLoad(button)
	if n := s.count(`[data-hook=device]`); n != devices+1 {
		t.Errorf("%d devices, there were %d", n, devices)
	}
	settled := func(what string) {
		t.Helper()
		s.eventually(what, func(ctx context.Context) bool {
			known, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`JSON.parse(localStorage.push || "{}").at === localStorage.sub && document.querySelector("[data-push]").hidden`))
			return err == nil && known
		})
		if s.count(button) != 0 {
			t.Errorf("%s: it's offered", what)
		}
	}
	settled("it's on")
	s.open("/lists/5/items/20")
	settled("it's on, on an item")

	// The browser gives it another address, which the app hears of.
	set("sub", "https://web.push.apple.com/two")
	s.open("/settings")
	settled("it's on at another address")
	if n := s.count(`[data-hook=device]`); n != devices+1 {
		t.Errorf("%d devices after it moved", n)
	}

	s.expectError(s.base + "/settings/devices") // which is how it hears of that
	other := s.as(login)
	other.open("/settings")
	other.tapToLoad(`[data-hook=device]:last-child button`)
	s.open("/settings")
	s.eventually("they can be turned on again", s.shows(button))
	if left := step(s, "the browser's side", chromedp.Evaluate[bool](`!!localStorage.sub`)); left {
		t.Error("the browser is still signed up")
	}
	set("will", "denied")
	s.tap(button)
	s.eventually("it says they're blocked", s.shows(`[data-push-says=denied]:not([hidden])`))
}

// They're on once the app knows, also if the browser keeps nothing.
func TestNotificationsNothingKept(t *testing.T) {
	s := start(t, seeded)
	s.onEach(pushService)
	s.onEach(`(function () {
		var set = Storage.prototype.setItem;
		Storage.prototype.setItem = function (key, value) {
			if (key === "push") throw new Error("full");
			set.call(this, key, value);
		};
	})();`)
	s.open("/settings")
	devices := s.count(`[data-hook=device]`)
	s.tapToLoad(`[data-push] button:not([hidden])`)
	if n := s.count(`[data-hook=device]`); n != devices+1 {
		t.Errorf("%d devices, there were %d", n, devices)
	}
}

// An iPhone's browser has none until the app is on the Home Screen.
func TestNotificationsNeedHomeScreen(t *testing.T) {
	s := start(t, seeded)
	s.onEach(`delete window.PushManager; Object.defineProperty(navigator, "userAgent", { get: function () { return "iPhone"; } });`)
	s.open("/settings")
	s.eventually("it says so", s.shows(`[data-push-says=home]:not([hidden])`))
	if s.count(`[data-push] button:not([hidden])`) != 0 {
		t.Error("there's a button that can't work")
	}
}

// The app is to notify the phone that starts a timer when it ends, and not
// if it's stopped, or rings with the page in sight.
func TestTimerNotifies(t *testing.T) {
	s := start(t, seeded)
	s.onEach(pushService + `
		(function () {
			var real = window.fetch;
			window.fetch = function (url, how) {
				if (String(url).indexOf("/notifications/timer-") !== 0) return real(url, how);
				if (window.noSignal || localStorage.noSignal) return Promise.reject(new TypeError("no signal"));
				if (window.broken) return Promise.resolve(new Response("", { status: 500 }));
				var late = how.body.get("in") && window.slow || 0;
				return new Promise(function (go) { setTimeout(go, late); }).then(function () { return real(url, how); }).then(function (r) {
					localStorage.asked = (localStorage.asked || "") + (how.body.get("title") || "off") + " " + (how.body.get("in") || "") + " " + r.status + ";";
					return r;
				});
			};
		})();`)
	asked := func(want string) {
		t.Helper()
		s.eventually("the app to be asked: "+want, func(ctx context.Context) bool {
			got, err := chromedp.Run(ctx, chromedp.Evaluate[string](`localStorage.asked || ""`))
			return err == nil && got == want
		})
	}
	s.open("/cooking/r/2/steps?step=2")
	const button = `[data-push] button:not([hidden])`
	s.eventually("it offers to ring when locked", s.shows(button))
	s.tap(`[data-key=next]`)
	s.eventually("the third step", s.shows(`.at .past:nth-of-type(3)`))
	s.tap(`[data-key=previous]`)
	s.eventually("it still offers it", s.shows(button))
	step(s, "a short time", chromedp.Evaluate[any](`document.querySelector("[data-timer]").dataset.timer = 60`))
	s.tap(`[data-timer]`)
	what := s.text(`.timer a`)
	s.tap(button) // with one going, which counts too
	const off = "off  204;"
	s.eventually("the app is asked", func(ctx context.Context) bool {
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](`localStorage.asked || ""`))
		return err == nil && strings.HasPrefix(got, what+" ") && strings.HasSuffix(got, " 204;")
	})
	clear := func() { step(s, "forget what was asked", chromedp.Evaluate[bool](`delete localStorage.asked`)) }
	clear()
	s.open("/cooking") // it's asked once
	s.tapToLoad(`.timer a`)
	if !strings.Contains(s.path(), "step=2") {
		t.Errorf("the timer leads to %s", s.path())
	}
	s.tap(`.timer button`)
	asked(off)

	clear()
	s.open("/cooking/r/2/steps?step=2")
	step(s, "a time that ends", chromedp.Evaluate[any](`document.querySelector("[data-timer]").dataset.timer = 1`))
	s.tap(`[data-timer]`)
	s.eventually("it rings", s.shows(`.timer.done`))
	asked(what + " 1 204;" + off)
	s.tap(`.timer button`)

	// What can't be sent is when it can: that one started, or only that it
	// was stopped.
	clear()
	step(s, "without signal", chromedp.Evaluate[any](`window.noSignal = true; document.querySelector("[data-timer]").dataset.timer = 600; 0`))
	s.tap(`[data-timer]`)
	step(s, "with signal", chromedp.Evaluate[bool](`new Promise((r) => setTimeout(() => { window.noSignal = false; window.dispatchEvent(new Event("online")); r(true); }, 100))`, chromedp.EvalAwaitPromise))
	asked(what + " 600 204;")
	step(s, "without signal again", chromedp.Evaluate[any](`window.noSignal = true; 0`))
	s.tap(`.timer button`)
	s.open("/cooking")
	asked(what + " 600 204;" + off)

	// Nor is it forgotten if the app can't take it at first.
	clear()
	s.open("/cooking/r/2/steps?step=2")
	step(s, "a broken server", chromedp.Evaluate[any](`window.broken = true; document.querySelector("[data-timer]").dataset.timer = 600; 0`))
	s.tap(`[data-timer]`)
	step(s, "mend it", chromedp.Evaluate[bool](`new Promise((r) => setTimeout(() => { window.broken = false; window.dispatchEvent(new Event("online")); r(true); }, 100))`, chromedp.EvalAwaitPromise))
	asked(what + " 600 204;")

	// Stopped in a tab that was there before it was asked to.
	clear()
	step(s, "as that tab has it", chromedp.Evaluate[any](`document.querySelector(".timer").timer.told = false; 0`))
	s.tap(`.timer button`)
	asked(off)

	// Rung, or stopped, before the app has heard that it started.
	clear()
	step(s, "a slow line", chromedp.Evaluate[any](`window.slow = 1500; document.querySelector("[data-timer]").dataset.timer = 1; 0`))
	s.tap(`[data-timer]`)
	s.eventually("it rings", s.shows(`.timer.done`))
	asked(what + " 1 204;" + off)
	s.tap(`.timer button`)
	clear()
	step(s, "a longer one", chromedp.Evaluate[any](`document.querySelector("[data-timer]").dataset.timer = 600; 0`))
	s.tap(`[data-timer]`)
	s.tap(`.timer button`)
	asked(what + " 600 204;" + off)

	// Rung with nobody looking, until somebody is.
	clear()
	step(s, "out of sight", chromedp.Evaluate[any](`window.slow = 0;
		Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" });
		document.querySelector("[data-timer]").dataset.timer = 1; 0`))
	s.tap(`[data-timer]`)
	s.eventually("it rings", s.shows(`.timer.done`))
	asked(what + " 1 204;")
	step(s, "in sight", chromedp.Evaluate[any](`delete document.visibilityState; 0`))
	asked(what + " 1 204;" + off)
	step(s, "the notification comes now", chromedp.Evaluate[any](`window.putAway = "";
		ServiceWorkerRegistration.prototype.getNotifications = function (which) {
			return Promise.resolve([{ close: function () { window.putAway += which.tag; } }]);
		}; window.tag = "timer-" + document.querySelector(".timer").timer.id; 0`))
	s.tap(`.timer button`)
	s.eventually("it's closed", func(ctx context.Context) bool {
		closed, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`window.putAway === window.tag`))
		return err == nil && closed
	})

	// The phone's address changes before the app hears of the timer.
	clear()
	step(s, "without signal once more", chromedp.Evaluate[any](`localStorage.noSignal = "yes"; document.querySelector("[data-timer]").dataset.timer = 600; 0`))
	s.tap(`[data-timer]`)
	step(s, "another address", chromedp.Evaluate[any](`localStorage.sub = "https://web.push.apple.com/moved"; 0`))
	s.open("/cooking/r/2/steps?step=2")
	s.eventually("the app has the new address", func(ctx context.Context) bool {
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](`localStorage.push || ""`))
		return err == nil && strings.Contains(got, "/moved")
	})
	step(s, "with signal once more", chromedp.Evaluate[any](`delete localStorage.noSignal; window.dispatchEvent(new Event("online")); 0`))
	s.eventually("the app is asked with the new address", func(ctx context.Context) bool {
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](`localStorage.asked || ""`))
		return err == nil && strings.HasPrefix(got, what+" ") && strings.HasSuffix(got, " 204;")
	})
}

// They're offered too after coming in at a step with no time in it.
func TestOfferedLater(t *testing.T) {
	s := start(t, seeded)
	s.onEach(pushService)
	s.open("/cooking/r/2/steps?step=4")
	if s.count(`[data-push]`) != 0 {
		t.Fatal("the last step offers them already")
	}
	s.tap(`[data-key=previous]`)
	s.eventually("they're offered", s.shows(`[data-push] button:not([hidden])`))
}
