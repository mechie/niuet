package web_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/push"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/web/webtest"
)

// phone is what a browser says of itself when notifications are turned on.
func phone(at string) url.Values {
	return url.Values{
		"endpoint": {"https://web.push.apple.com/" + at}, "origin": {"https://niuet.example.ts.net"}, "auth": {"BTBZMqHH6r4Tts7J_aSIgg"},
		"p256dh": {"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"},
	}
}

func newPush(t *testing.T, change func(*web.Config)) *webtest.Client {
	return webtest.NewWith(t, func(c *web.Config) {
		c.Push = &push.Sender{DB: c.House.DB, Now: c.Now, Log: c.Log}
		if change != nil {
			change(c)
		}
	})
}

// queued are the notifications to send: "/a: Fish / House".
func queued(t *testing.T, c *webtest.Client) string {
	t.Helper()
	var all sql.NullString
	if err := c.House.DB.QueryRow(`SELECT group_concat(substr(endpoint, 27) || ': ' || title || ' / ' || body || ' ' || path, ', ' ORDER BY m.id) FROM push_messages m JOIN push_devices d ON d.id = device_id`).Scan(&all); err != nil {
		t.Fatal(err)
	}
	return all.String
}

func TestDevices(t *testing.T) {
	t.Parallel()
	c := newPush(t, nil)
	c.Get("/settings").OK(200).Has(`id="notifications"`, `data-push="B`).Lacks(`data-hook="device"`)
	c.Headers["User-Agent"] = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X)"
	for range 2 { // sent again, it's there once
		c.Post("/settings/devices", phone("a")).OK(204)
	}
	c.Get("/settings").Has(">iPhone<", "On since 1 Mar 2026", `action="/settings/devices/1/off"`)
	if got := queued(t, c); got != "/a: Notifications are on / This is how a reminder arrives. /settings#notifications" {
		t.Errorf("queued %q", got)
	}
	c.Exec(`DELETE FROM push_messages`)
	c.Post("/settings/devices", phone("a")).OK(204)
	if got := queued(t, c); got != "" {
		t.Errorf("on already, queued %q", got)
	}
	c.Exec(`INSERT INTO push_messages (device_id, tag, title, body, path, at, until) VALUES (1, 'x', 'X', '', '/', '', '')`)
	sam := c.As(webtest.Sam)
	sam.Get("/settings").Lacks(`data-hook="device"`)
	sam.Post("/settings/devices/1/off", nil).OK(404)

	// The browser says where it is by now, and hears if it's been turned off.
	moved := phone("b")
	moved.Set("was", phone("a").Get("endpoint"))
	c.Post("/settings/devices", moved).OK(204)
	if got := queued(t, c); !strings.HasPrefix(got, "/b: ") {
		t.Errorf("moved, queued %q", got)
	}
	sam.Post("/settings/devices", moved).OK(404)
	c.Post("/settings/devices/1/off", nil).To("/settings#notifications")
	c.Post("/settings/devices", moved).OK(404)
	c.Get("/settings").Lacks(`data-hook="device"`)

	bad := phone("a")
	bad.Set("endpoint", "https://evil.example/a")
	c.Post("/settings/devices", bad).OK(422)
	mac := phone("c")
	mac.Set("kind", "ipad")
	sam.Post("/settings/devices", mac).OK(204)
	sam.Get("/settings").Has("iPad")

	c.Exec(`DROP TABLE push_messages`)
	c.Post("/settings/devices", phone("d")).OK(500)
	c.Get("/settings").Lacks(`data-hook="device"`) // and a second try sends the first one
	c.Exec(`DROP TABLE push_devices`)
	c.Post("/settings/devices", phone("d")).OK(500)
	c.Get("/settings").OK(500)
}

type sendFunc func(*http.Request) (*http.Response, error)

func (f sendFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The first one goes at once, and not when the next minute begins.
func TestWelcomeAtOnce(t *testing.T) {
	t.Parallel()
	var sent []string
	var sender *push.Sender
	c := newPush(t, func(c *web.Config) {
		sender = c.Push
		sender.Client = &http.Client{Transport: sendFunc(func(r *http.Request) (*http.Response, error) {
			sent = append(sent, r.URL.Path)
			return &http.Response{StatusCode: http.StatusCreated, Body: http.NoBody}, nil
		})}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		go sender.Run(ctx, func(context.Context) {})
		synctest.Wait() // it has looked, and waits for the minute to end
		c.Post("/settings/devices", phone("a")).OK(204)
		synctest.Wait()
		if !slices.Equal(sent, []string{"/a"}) {
			t.Errorf("sent to %q", sent)
		}
		stop()
		synctest.Wait()
	})
}

// What's queued for someone who isn't let in by now isn't sent.
func TestNotLetInSince(t *testing.T) {
	t.Parallel()
	allowed := []string{webtest.Alex, webtest.Sam}
	var sent []string
	var sender *push.Sender
	c := newPush(t, func(c *web.Config) {
		c.AllowedLogins, sender = allowed, c.Push
		sender.Client = &http.Client{Transport: sendFunc(func(r *http.Request) (*http.Response, error) {
			sent = append(sent, r.URL.Path)
			return &http.Response{StatusCode: http.StatusCreated, Body: http.NoBody}, nil
		})}
	})
	c.Post("/settings/devices", phone("a")).OK(204)
	c.As(webtest.Sam).Post("/settings/devices", phone("s")).OK(204)
	allowed[0] = "other@example.com"
	if next, err := sender.Send(t.Context()); err != nil || !next.IsZero() || !slices.Equal(sent, []string{"/s"}) {
		t.Errorf("sent to %q, the next at %v: %v", sent, next, err)
	}
}

// A phone has the app send it a notification for when a timer ends.
func TestTimers(t *testing.T) {
	t.Parallel()
	c := newPush(t, nil)
	timer := func(changes ...string) url.Values {
		f := url.Values{"endpoint": phone("a")["endpoint"], "tag": {"timer-1"}, "title": {" Simmer "}, "path": {"/cooking/r/1/steps?step=2"}, "in": {"300"}}
		for i := 0; i < len(changes); i += 2 {
			f.Set(changes[i], changes[i+1])
		}
		return f
	}
	c.Post("/notifications", timer()).OK(404)
	c.Post("/settings/devices", phone("a")).OK(204)
	c.Exec(`DELETE FROM push_messages`)
	c.Post("/notifications", timer()).OK(204)
	c.Post("/notifications", timer("tag", "timer-"+strings.Repeat("9", 94), "title", "Rest", "in", "86400")).OK(204)
	c.Post("/notifications", timer("tag", "timer-3", "in", "1")).OK(204)
	c.Post("/notifications/off", timer("tag", "timer-3")).OK(204)
	const want = "/a: Simmer / Time's up /cooking/r/1/steps?step=2, /a: Rest / Time's up /cooking/r/1/steps?step=2"
	if got := queued(t, c); got != want {
		t.Errorf("queued %q", got)
	}
	var at, until string
	if err := c.House.DB.QueryRow(`SELECT at, until FROM push_messages WHERE tag = 'timer-1'`).Scan(&at, &until); err != nil || !strings.HasPrefix(at, "2026-03-01T12:05:03") || !strings.HasPrefix(until, "2026-03-01T12:35:03") {
		t.Errorf("it goes at %s, until %s: %v", at, until, err)
	}
	for _, bad := range [][]string{{"in", "0"}, {"in", "-1"}, {"in", "86401"}, {"in", "x"}, {"title", " "}, {"tag", "item-1"}, {"tag", "timer-" + strings.Repeat("9", 95)}, {"path", "https://evil.example"}} {
		c.Post("/notifications", timer(bad...)).OK(422)
	}
	sam := c.As(webtest.Sam)
	sam.Post("/notifications", timer()).OK(404)
	sam.Post("/notifications/off", timer()).OK(404)
	if got := queued(t, c); got != want {
		t.Errorf("after those refused, queued %q", got)
	}
}

func TestNoPush(t *testing.T) {
	t.Parallel()
	c := webtest.New(t)
	c.Get("/settings").OK(200).Lacks(`id="notifications"`, "data-push")
	c.Post("/settings/devices", phone("a")).OK(404)
	c.Post("/settings/devices/1/off", nil).OK(404)
	c.Post("/notifications", nil).OK(404)
	c.Post("/notifications/off", nil).OK(404)
}

func TestDue(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	var who int64
	var fails error
	section := web.Section{Name: "x", Due: func(ctx context.Context, h *house.House, tell web.Tell) error {
		if fails != nil {
			return fails
		}
		tx, err := h.DB.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := tell(ctx, tx, who, func(p *i18n.Printer) web.Notice {
			return web.Notice{Tag: "fish", Title: p.T("settings.title"), Body: "x", Path: "/x"}
		}); err != nil {
			return err
		}
		return tx.Commit()
	}}
	allowed := []string{webtest.Alex, webtest.Sam}
	c := newPush(t, func(cfg *web.Config) {
		cfg.Sections = []web.Section{{Name: "never"}, section}
		cfg.AllowedLogins = allowed
		cfg.Log = slog.New(slog.NewTextHandler(&log, nil))
	})
	sam := c.As(webtest.Sam)
	c.Post("/settings/devices", phone("a")).OK(204)
	c.Post("/settings/devices", phone("b")).OK(204)
	sam.Headers["Accept-Language"] = "ca"
	sam.Post("/settings/devices", phone("s")).OK(204)
	told := func(want string) {
		t.Helper()
		c.Exec(`DELETE FROM push_messages`)
		c.App.Due(t.Context())
		if got := queued(t, c); got != want {
			t.Errorf("told %q, want %q", got, want)
		}
	}
	told("/a: Settings / x /x, /b: Settings / x /x, /s: Configuració / x /x")
	var until string
	if err := c.House.DB.QueryRow(`SELECT min(until) FROM push_messages`).Scan(&until); err != nil || !strings.HasPrefix(until, "2026-03-02T00:00:00") {
		t.Errorf("told until %s: %v", until, err)
	}
	who = 1
	c.Post("/settings", url.Values{"locale": {"ca"}})
	told("/a: Configuració / x /x, /b: Configuració / x /x")
	// One who isn't let in any more isn't told.
	allowed[0] = "other@example.com"
	told("")
	who = 0
	told("/s: Configuració / x /x")
	if log.Len() > 0 && strings.Contains(log.String(), "what's due") {
		t.Errorf("logged %s", &log)
	}
	fails = errors.New("broken")
	told("")
	if !strings.Contains(log.String(), "section=x err=broken") {
		t.Errorf("logged %s", &log)
	}
}
