package e2e

import (
	"context"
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
