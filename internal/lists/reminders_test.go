package lists

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/web/webtest"
)

// A calendar is a store whose clock is set by hand, and what it tells.
type calendar struct {
	*Store
	t    *testing.T
	now  time.Time
	told []string
	list int64
}

func newCalendar(t *testing.T, texts ...string) *calendar {
	c := &calendar{Store: newStore(t), t: t}
	c.at("2026-03-01 12:00")
	c.House.Now = func() time.Time { return c.now }
	c.list = c.with(t, "House", texts...)
	return c
}

func (c *calendar) at(moment string) {
	c.t.Helper()
	var err error
	if c.now, err = time.ParseInLocation("2006-01-02 15:04", moment, time.Local); err != nil {
		c.t.Fatal(err)
	}
}

func (c *calendar) set(text string, r Reminder) (int64, error) {
	i := c.find(c.t, c.list, text)
	return c.SaveItem(c.t.Context(), alex, c.list, i, text, c.list, r.Set)
}

func (c *calendar) tick(text string, on bool) {
	c.t.Helper()
	did(c.t)(c.Tick(c.t.Context(), alex, c.list, c.find(c.t, c.list, text), on))
}

func (c *calendar) item(text string) Item {
	c.t.Helper()
	i, err := c.Item(c.t.Context(), c.list, c.find(c.t, c.list, text))
	if err != nil {
		c.t.Fatal(err)
	}
	return i
}

// due is who's told what at a moment: "2: Fish / House, from Alex".
func (c *calendar) due(moment string) string {
	c.t.Helper()
	c.at(moment)
	c.told = nil
	if err := Due(c.t.Context(), c.House, c.tell); err != nil {
		c.t.Fatal(err)
	}
	return strings.Join(c.told, ", ")
}

func (c *calendar) tell(_ context.Context, _ *sql.Tx, user int64, say func(*i18n.Printer) web.Notice) error {
	n := say(printer("en"))
	c.told = append(c.told, fmt.Sprintf("%d: %s / %s", user, n.Title, n.Body))
	return nil
}

func printer(lang string) *i18n.Printer {
	b, err := i18n.Merge(Messages)
	if err != nil {
		panic(err)
	}
	return b.For(lang)
}

func (c *calendar) wantDue(moment, want string) {
	c.t.Helper()
	if got := c.due(moment); got != want {
		c.t.Errorf("at %s: told %q, want %q", moment, got, want)
	}
}

func (c *calendar) wantDay(text, day string) {
	c.t.Helper()
	i := c.item(text)
	got := ""
	if i.Reminder != nil {
		got = strings.TrimSpace(i.Reminder.Day + map[bool]string{true: " ticked"}[i.Ticked])
	}
	if got != day {
		c.t.Errorf("%s is to do %q, want %q", text, got, day)
	}
}

func TestOnce(t *testing.T) {
	t.Parallel()
	c := newCalendar(t, "Fish")
	did(t)(c.set("Fish", Reminder{Day: "2026-03-01", Time: "18:00", User: 2}))
	c.wantDue("2026-03-01 17:59", "")
	before := len(actions(t, c.House))
	c.wantDue("2026-03-01 18:00", "2: Fish / House, from Alex")
	c.wantDue("2026-03-01 18:01", "")
	if n := len(actions(t, c.House)); n != before {
		t.Errorf("telling of it is in the history: %d more", n-before)
	}
	c.wantDay("Fish", "2026-03-01")
	c.tick("Fish", true)
	c.wantDay("Fish", "ticked")
	c.tick("Fish", false) // by mistake
	c.wantDay("Fish", "2026-03-01")
	c.wantDue("2026-03-01 18:02", "")
	c.tick("Fish", true)
	did(t)(c.AddItem(t.Context(), sam, c.list, "Fish")) // another day's
	if r := c.item("Fish").Reminder; r != nil {
		t.Errorf("the one it had is there: %+v", r)
	}

	// Another moment is told of again, and one long gone isn't.
	did(t)(c.set("Fish", Reminder{Day: "2026-03-02"}))
	c.wantDue("2026-03-02 09:00", "0: Fish / House, from Sam")
	did(t)(c.set("Fish", Reminder{Day: "2026-03-02", Time: "10:00"}))
	c.wantDue("2026-03-02 10:05", "0: Fish / House, from Sam")
	did(t)(c.set("Fish", Reminder{Day: "2026-03-04"}))
	c.wantDue("2026-03-05 09:00", "")
	did(t)(c.set("Fish", Reminder{Day: "2026-03-06"}))
	c.wantDue("2026-03-07 08:59", "0: Fish / House, from Sam")
	did(t)(c.set("Fish", Reminder{Day: "2026-03-08"}))
	did(t)(c.Archive(t.Context(), alex, c.list))
	c.wantDue("2026-03-08 09:00", "")
}

func TestAfterTicking(t *testing.T) {
	t.Parallel()
	c := newCalendar(t, "Plants")
	did(t)(c.set("Plants", Reminder{Day: "2026-03-02", Every: 3, Unit: "day"}))
	c.wantDue("2026-03-02 09:00", "0: Plants / House, every 3 days")
	c.wantDue("2026-03-03 09:00", "") // nobody has, and it's said once
	c.at("2026-03-04 20:00")
	c.tick("Plants", true)
	c.wantDay("Plants", "2026-03-07 ticked")
	// It stays when the ticked ones are cleared.
	if action, err := c.Clear(t.Context(), alex, c.list); err != nil || action != 0 {
		t.Errorf("cleared: action %d, %v", action, err)
	}
	c.wantDue("2026-03-07 08:59", "")
	c.wantDay("Plants", "2026-03-07 ticked")
	c.wantDue("2026-03-07 09:00", "0: Plants / House, every 3 days")
	c.wantDay("Plants", "2026-03-07")
	if last := actions(t, c.House)[0]; last != "item.again Plants (House) 0" {
		t.Errorf("the history has %q", last)
	}
	// Ticked and unticked it's as it was, and put back by hand it goes on
	// from when it's to do next.
	c.tick("Plants", true)
	c.tick("Plants", false)
	c.wantDay("Plants", "2026-03-07")
	c.tick("Plants", true)
	// Asked for before it was ticked, by a phone without signal, it stays so.
	if _, err := c.LateAdd(t.Context(), sam, c.list, "key", "Plants", time.Hour); err != nil {
		t.Fatal(err)
	}
	c.wantDay("Plants", "2026-03-10 ticked")
	c.tick("Plants", false)
	c.wantDay("Plants", "2026-03-07")
	c.tick("Plants", true)
	did(t)(c.AddItem(t.Context(), sam, c.list, "Plants"))
	c.wantDay("Plants", "2026-03-10")
	var before sql.NullString
	if err := c.House.DB.QueryRow(`SELECT ticked_day FROM lists_reminders`).Scan(&before); err != nil || before.Valid {
		t.Errorf("unticking could take it back to %q: %v", before.String, err)
	}
	c.tick("Plants", true)
	did(t)(c.Unremind(t.Context(), alex, c.list, c.find(t, c.list, "Plants")))
	c.wantDay("Plants", "")
	did(t)(c.Clear(t.Context(), alex, c.list))
	c.want(t, c.list, "|")
}

func TestFixedDays(t *testing.T) {
	t.Parallel()
	c := newCalendar(t, "Bins")
	did(t)(c.set("Bins", Reminder{Day: "2026-03-02", Time: "20:00", Every: 1, Unit: "week", Fixed: true}))
	c.at("2026-03-02 12:00") // done early: next week's is next
	c.tick("Bins", true)
	c.wantDay("Bins", "2026-03-09 ticked")
	c.wantDue("2026-03-09 20:00", "0: Bins / House, every week")
	// Not done, it's told of again each time.
	c.wantDue("2026-03-16 19:59", "")
	c.wantDue("2026-03-16 20:00", "0: Bins / House, every week")
	c.wantDue("2026-03-16 20:01", "")
	c.at("2026-03-25 12:00")
	c.tick("Bins", true)
	c.wantDay("Bins", "2026-03-30 ticked")
}

func TestNextDay(t *testing.T) {
	for _, tc := range []struct {
		r         Reminder
		at        string
		want      string
		wantFixed string
	}{
		{Reminder{Day: "2026-01-31", Every: 1, Unit: "month"}, "2026-01-31", "2026-02-28", "2026-02-28"},
		{Reminder{Day: "2026-02-28", since: "2026-01-31", Every: 1, Unit: "month"}, "2026-02-28", "2026-03-28", "2026-03-31"},
		{Reminder{Day: "2024-02-29", Every: 1, Unit: "year"}, "2024-02-29", "2025-02-28", "2025-02-28"},
		{Reminder{Day: "2024-02-29", Every: 1, Unit: "year"}, "2027-07-01", "2028-07-01", "2028-02-29"},
		{Reminder{Day: "2026-03-01", Every: 99, Unit: "day"}, "2026-03-01", "2026-06-08", "2026-06-08"},
		{Reminder{Day: "2020-01-06", Every: 2, Unit: "week"}, "2026-03-02", "2026-03-16", "2026-03-09"},
		{Reminder{Day: "2016-01-31", Every: 1, Unit: "month"}, "2026-03-31", "2026-04-30", "2026-04-30"},
		{Reminder{Day: "2026-12-15", Every: 3, Unit: "month"}, "2026-12-16", "2027-03-16", "2027-03-15"},
		{Reminder{Day: "2026-12-15"}, "2026-12-16", "", ""},
	} {
		r := tc.r
		r.Time = "09:00"
		if r.since == "" {
			r.since = r.Day
		}
		at := r.at(tc.at).Add(time.Hour)
		if got := r.ticked(at); got != tc.want {
			t.Errorf("%+v ticked on %s: %q, want %q", tc.r, tc.at, got, tc.want)
		}
		r.Fixed = true
		if got := r.ticked(at); got != tc.wantFixed {
			t.Errorf("%+v, fixed, ticked on %s: %q, want %q", tc.r, tc.at, got, tc.wantFixed)
		}
	}
}

// What isn't on its days is due once, however late it gets.
func TestDueOnce(t *testing.T) {
	r := Reminder{Day: "2026-03-02", since: "2026-03-02", Time: "09:00", Every: 1, Unit: "day"}
	now := r.at("2026-03-06")
	if got := r.due(now); !got.Equal(r.at("2026-03-02")) {
		t.Errorf("due %v", got)
	}
	r.Fixed = true
	if got := r.due(now); !got.Equal(now) {
		t.Errorf("fixed, due %v", got)
	}
}

// Someone may have changed an item, or told of it, since it was found due.
func TestDueSince(t *testing.T) {
	t.Parallel()
	c := newCalendar(t, "Fish")
	did(t)(c.set("Fish", Reminder{Day: "2026-03-02"}))
	c.at("2026-03-02 09:00")
	for _, item := range []int64{c.find(t, c.list, "Fish"), 99, c.find(t, c.list, "Fish")} {
		if _, err := c.House.Do(t.Context(), house.By{}, "item.again", "", func(a *house.Act) error {
			return due(t.Context(), a, item, c.now, c.tell)
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.told) != 1 {
		t.Errorf("told %q", c.told)
	}
}

// Not in parallel with others: the server's time zone is theirs too.
func TestServerZone(t *testing.T) {
	was := time.Local
	defer func() { time.Local = was }()
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	time.Local = tokyo
	for _, zone := range []string{"", "Nowhere/Else"} {
		r := Reminder{Day: "2026-03-02", Time: "09:00", Zone: zone}
		if at := r.at(r.Day); !at.Equal(time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("zone %q: at %v", zone, at)
		}
	}
	r := Reminder{Day: "2026-03-02", Time: "09:00", Zone: "UTC"}
	if got := r.plain(false); got != "2026-03-02 09:00 UTC" {
		t.Errorf("it reads %q", got)
	}
}

func TestZones(t *testing.T) {
	t.Parallel()
	c := newCalendar(t, "Fish")
	c.now = time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	did(t)(c.set("Fish", Reminder{Day: "2026-03-01", Time: "17:00", Zone: "Asia/Tokyo", Every: 1, Unit: "day"}))
	r := c.item("Fish").Reminder
	if at := r.at(r.Day); !at.Equal(time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("it's at %v", at)
	}
	// It's ticked on the day it is there.
	if got := r.ticked(time.Date(2026, 3, 1, 16, 0, 0, 0, time.UTC)); got != "2026-03-03" {
		t.Errorf("ticked, it's again on %s", got)
	}
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	f := formOf(r, time.UTC)
	if f.Day != "2026-03-01" || f.Time != "08:00" {
		t.Errorf("the form has %s %s", f.Day, f.Time)
	}
	if f = formOf(r, tokyo); f.Time != "17:00" {
		t.Errorf("the form there has %s %s", f.Day, f.Time)
	}
	did(t)(c.set("Fish", Reminder{Day: "2026-03-03", Zone: "Nowhere/Else"}))
	if z := c.item("Fish").Reminder.Zone; z != "" {
		t.Errorf("zone %q", z)
	}
}

func TestRemindRefuses(t *testing.T) {
	t.Parallel()
	c := newCalendar(t, "Fish")
	for name, tc := range map[string]struct {
		r     Reminder
		field string
	}{
		"nothing": {Reminder{}, "day"}, "a day there isn't": {Reminder{Day: "2026-02-30"}, "day"}, "ages off": {Reminder{Day: "2077-01-01"}, "day"},
		"now": {Reminder{Day: "2026-03-01", Time: "12:00"}, "day"}, "this morning": {Reminder{Day: "2026-03-01"}, "day"},
		"a time there isn't": {Reminder{Day: "2026-03-02", Time: "25:00"}, "time"}, "a short time": {Reminder{Day: "2026-03-02", Time: "9:00"}, "time"},
		"too many": {Reminder{Day: "2026-03-02", Every: 100, Unit: "day"}, "every"}, "backwards": {Reminder{Day: "2026-03-02", Every: -1, Unit: "day"}, "every"},
		"fortnights": {Reminder{Day: "2026-03-02", Every: 1, Unit: "fortnight"}, "unit"}, "no unit": {Reminder{Day: "2026-03-02", Every: 1}, "unit"},
		"a stranger": {Reminder{Day: "2026-03-02", User: 9}, "who"},
	} {
		_, err := c.set("Fish", tc.r)
		var v *house.ValidationError
		if !errors.As(err, &v) || v.Field != tc.field {
			t.Errorf("%s: %v", name, err)
		}
	}
	c.wantDay("Fish", "")
	did(t)(c.set("Fish", Reminder{Day: "2076-03-02", Every: 99, Unit: "year"}))
	did(t)(c.set("Fish", Reminder{Day: "2026-03-01", Time: "12:01"}))
	// One that's late can change in everything else.
	c.at("2026-03-05 12:00")
	did(t)(c.set("Fish", Reminder{Day: "2026-03-01", Time: "12:01", User: 2}))
	if _, err := c.set("Fish", Reminder{Day: "2026-03-01", Time: "12:02"}); err == nil {
		t.Error("another time in the past was taken")
	}
	// What a fixed one's days are counted from stays while it's as often.
	since := func(want string) {
		t.Helper()
		if got := c.item("Fish").Reminder.since; got != want {
			t.Errorf("since %s, want %s", got, want)
		}
	}
	monthly := Reminder{Day: "2026-03-31", Every: 1, Unit: "month", Fixed: true}
	did(t)(c.set("Fish", monthly))
	c.tick("Fish", true)
	c.tick("Fish", false)
	c.at("2026-04-01 12:00")
	c.tick("Fish", true)
	c.wantDue("2026-04-30 09:00", "0: Fish / House, every month")
	monthly.Day, monthly.User = "2026-04-30", 1
	did(t)(c.set("Fish", monthly))
	since("2026-03-31")
	monthly.Every = 2
	did(t)(c.set("Fish", monthly))
	since("2026-04-30")
	// Those of one that was counted from its ticks are counted from its next
	// day, not from the first it ever had.
	weekly := Reminder{Day: "2026-05-04", Every: 1, Unit: "week"} // a Monday
	did(t)(c.set("Fish", weekly))
	c.at("2026-05-06 12:00")
	c.tick("Fish", true)
	c.wantDay("Fish", "2026-05-13 ticked")
	weekly.Day, weekly.Fixed = "2026-05-13", true
	did(t)(c.set("Fish", weekly))
	since("2026-05-13")
}

// One that can't be told of doesn't keep the rest from it.
func TestDueFails(t *testing.T) {
	t.Parallel()
	c := newCalendar(t, "Bins", "Fish")
	for _, text := range []string{"Bins", "Fish"} {
		did(t)(c.set(text, Reminder{Day: "2026-03-02"}))
	}
	if _, err := c.House.DB.ExecContext(t.Context(), `CREATE TRIGGER fails BEFORE INSERT ON lists_told WHEN new.reminder_id = 1 BEGIN SELECT RAISE(ABORT, 'broken'); END`); err != nil {
		t.Fatal(err)
	}
	c.at("2026-03-02 09:00")
	if err := Due(t.Context(), c.House, c.tell); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("err %v", err)
	}
	if got := strings.Join(c.told, ", "); got != "0: Fish / House, from Alex" {
		t.Errorf("told %q", got)
	}
}

func TestSays(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		day, time   string
		every       int
		ticked      bool
		en, ca      string
		late, today bool
	}{
		{"2026-03-10", "18:00", 0, false, "Today at 18:00", "Avui, 18:00", false, true},
		{"2026-03-10", "12:00", 0, false, "Since 12:00 today", "Des d'avui, 12:00", true, false},
		{"2026-03-09", "18:00", 3, false, "Since yesterday, every 3 days", "Des d'ahir, cada 3 dies", true, false},
		{"2026-03-01", "18:00", 1, false, "Since 1 Mar, every day", "Des de l'1 de març, cada dia", true, false},
		{"2026-03-11", "18:00", 0, false, "Tomorrow", "Demà", false, false},
		{"2026-04-01", "18:00", 0, false, "1 Apr", "1 d'abr.", false, false},
		{"2027-01-04", "12:00", 0, false, "4 Jan 2027", "4 de gen. 2027", false, false},
		{"2027-02-01", "18:00", 0, false, "1 Feb 2027", "1 de febr. 2027", false, false},
		{"2026-03-10", "18:00", 1, true, "Again today at 18:00", "Torna avui, 18:00", false, false},
		{"2026-03-11", "18:00", 1, true, "Again tomorrow", "Torna demà", false, false},
		{"2026-03-24", "18:00", 1, true, "Again on 24 Mar", "Torna el 24 de març", false, false},
		{"2026-03-09", "18:00", 1, true, "Again soon", "Torna aviat", false, false},
	} {
		i := Item{Ticked: tc.ticked, Reminder: &Reminder{Day: tc.day, Time: tc.time, Zone: "UTC", Every: tc.every, Unit: "day"}}
		for lang, want := range map[string]string{"en": tc.en, "ca": tc.ca} {
			got, late, today := i.says(printer(lang), now)
			if got != want || late != tc.late || today != tc.today {
				t.Errorf("%+v: %q %t %t, want %q", tc, got, late, today, want)
			}
		}
	}
	for _, i := range []Item{{}, {Ticked: true, Reminder: &Reminder{}}} {
		if got, _, _ := i.says(printer("en"), now); got != "" {
			t.Errorf("with no day it says %q", got)
		}
	}
}

func TestReminderPages(t *testing.T) {
	t.Parallel()
	b := webtest.New(t, Section())
	b.Post("/lists/new", url.Values{"name": {"House"}})
	b.Post("/lists/1/items", url.Values{"text": {"Fish"}})
	b.Get("/lists/1/items/1").OK(200).Has(`name="day" value=""`, `name="time" value="09:00"`, `value="no" checked`, `name="was" value=""`).
		Has(`<input type="hidden" name="who" value="0">`).Lacks("/unremind", "data-push", `type="radio" name="who"`)
	b.As(webtest.Sam).Get("/lists")
	b.Get("/lists/1/items/1").Has("<span>Both</span>", `name="who" value="0" checked`)
	form := url.Values{"text": {"Fish"}, "list": {"1"}, "was": {""}, "day": {"2026-03-01"}, "time": {"18:00"}, "repeat": {"no"}, "every": {"1"}, "unit": {"week"}, "who": {"0"}}
	save := func(changes ...string) *webtest.Response {
		t.Helper()
		f := url.Values{}
		for k, v := range form {
			f[k] = v
		}
		for i := 0; i < len(changes); i += 2 {
			f.Set(changes[i], changes[i+1])
		}
		return b.Post("/lists/1/items/1", f)
	}
	save().To("/lists/1")
	b.Get("/lists/1").Has(`<li id="i1">`, `<span class="due today">`, "Today at 18:00", "Set a reminder for Fish")
	const was = "2026-03-01 18:00 no   0"
	b.Get("/lists/1/items/1").Has(`name="was" value="`+was+`"`, `<details class="card reminder" data-hook="reminder" open>`, `action="/lists/1/items/1/unremind"`)
	form.Set("was", was)
	b.Exec(`UPDATE lists_reminders SET user_id = NULL`)

	// As it was given, it stays as Sam has it by now.
	sams := b.As(webtest.Sam)
	f := url.Values{"text": {"Fish"}, "was": {was}, "day": {"2026-03-05"}, "time": {"10:00"}, "repeat": {"fixed"}, "every": {"2"}, "unit": {"month"}, "who": {"2"}}
	sams.Post("/lists/1/items/1", f).To("/lists/1")
	save("text", "Fish fingers").To("/lists/1")
	b.Get("/lists/1").Has("Fish fingers", "5 Mar, every 2 months")
	b.Get("/lists/1/items/1").Has(`value="2026-03-05"`, `value="fixed" checked`, `name="every" value="2"`, `value="month" selected`, `name="who" value="2" checked`, `value="2026-03-05 10:00 fixed 2 month 2"`)

	for _, bad := range [][]string{{"day", "2026-02-01", "in the past"}, {"day", "x", "Say which day."}, {"time", "x", "Say what time."}, {"who", "x", "Pick one of the options."}, {"unit", "x", "Pick one"}} {
		page := save(bad[0], bad[1], "repeat", "tick").OK(422).Has(bad[2], "<details class=\"card reminder\" data-hook=\"reminder\" open>")
		if bad[1] == "x" && bad[0] != "unit" && bad[0] != "who" {
			page.Has(`value="x"`)
		}
	}
	for _, every := range []string{"0", "x", "100", ""} {
		save("repeat", "tick", "every", every).OK(422).Has("Say how often: every 1 to 99.")
	}
	save("day", "", "text", "Fish fingers").To("/lists/1")
	b.Get("/lists/1").Lacks(`class="due`).Has("No reminder for Fish fingers")

	// Elsewhere, its time is as it is there.
	b.Cookies["tz"] = "Asia/Tokyo"
	save("was", "", "day", "2026-03-02", "time", "08:00").To("/lists/1")
	b.Get("/lists/1").Has("Tomorrow")
	delete(b.Cookies, "tz")
	b.Get("/lists/1").Has("Today at 23:00")
	b.Get("/lists/1/items/1").Has(`value="2026-03-01"`, `value="23:00"`)
	b.Post("/lists/1/items/1/unremind", nil).To("/lists/1")
	b.Post("/lists/1/items/9/unremind", nil).OK(404)
	b.Get("/lists/1").Lacks(`class="due`)

	// Another to tell changes nothing else of one that's late, and was set
	// in another time zone: the 31st stays.
	b.Cookies["tz"] = "Asia/Tokyo"
	save("was", "", "day", "2026-03-31", "repeat", "fixed", "unit", "month").To("/lists/1")
	did(t)(b.House.Do(t.Context(), house.By{}, "item.remind", "", func(a *house.Act) error {
		_, err := a.ExecContext(t.Context(), `UPDATE lists_reminders SET day = '2026-02-28', time = '09:00', zone = 'America/New_York', since = '2026-01-31'`)
		return err
	}))
	b.Get("/lists/1/items/1").Has(`name="was" value="2026-02-28 23:00 fixed 1 month 0"`)
	late := []string{"was", "2026-02-28 23:00 fixed 1 month 0", "day", "2026-02-28", "time", "23:00", "repeat", "fixed", "unit", "month"}
	save(append(late, "who", "9")...).OK(422).Has("Pick one of the options.")
	save(append(late, "who", "2")...).To("/lists/1")
	var is string
	if err := b.House.DB.QueryRow(`SELECT concat_ws(' ', day, time, zone, since, user_id) FROM lists_reminders`).Scan(&is); err != nil || is != "2026-02-28 09:00 America/New_York 2026-01-31 2" {
		t.Errorf("it's %s: %v", is, err)
	}
	save(append(late, "who", "0", "was", "2026-02-28 23:00 fixed 1 month 2")...).To("/lists/1")
	b.Get("/lists/1/items/1").Has(`name="who" value="0" checked`)
	save(append(late, "who", "2", "every", "2")...).OK(422).Has("in the past")
	b.Post("/lists/1/items/1/unremind", nil).To("/lists/1")
	delete(b.Cookies, "tz")

	// What's ticked and to do again isn't cleared, so nothing offers it.
	save("was", "", "repeat", "tick").To("/lists/1")
	b.Post("/lists/1/items/1/tick", url.Values{"on": {"yes"}})
	b.Get("/lists/1").Has("Again on 8 Mar").Lacks("/lists/1/clear")
	b.Post("/lists/1/items", url.Values{"text": {"Milk"}})
	b.Post("/lists/1/items/2/tick", url.Values{"on": {"yes"}})
	b.Get("/lists/1").Has("/lists/1/clear")
}

func TestReminderTools(t *testing.T) {
	t.Parallel()
	c := newCalendar(t, "Kettle")
	a := assistant{t, c.Store}
	a.says("update_lists", `{"add": [{"list": "House", "items": ["Fish"]}], "tick": [{"list": "House", "items": ["Kettle"]}],
		"remind": [{"list": "house", "items": ["fish"], "day": "2026-03-01", "time": "18:00", "for": "sam"}, {"list": "house", "items": ["kettle"], "day": "2026-06-01", "every": 3, "unit": "month"}]}`,
		"House: added Fish; ticked Kettle; a reminder for Fish (2026-03-01 18:00, for Sam), Kettle (to do again 2026-06-01 09:00, every 3 months after it's ticked). For Alex. Action 3: undo_action takes it back.")
	a.says("get_lists", `{"list": "House"}`, "House: Fish (2026-03-01 18:00, for Sam)\nTicked: Kettle (to do again 2026-06-01 09:00, every 3 months after it's ticked)\n")
	c.wantDue("2026-06-01 09:00", "0: Kettle / House, every 3 months")
	a.says("update_lists", `{"remind": [{"list": "House", "items": ["Kettle"], "day": "2026-06-08", "every": 1, "unit": "week", "fixed": true, "for": "me"}], "forget": [{"list": "House", "items": ["Fish", "Kettle"]}]}`,
		"House: a reminder for Kettle (2026-06-08 09:00, every week, for Alex); no reminder for Fish, Kettle. For Alex. Action 6: undo_action takes it back.")
	a.says("update_lists", `{"forget": [{"list": "House", "items": ["Fish"]}]}`, "Nothing changed. House: Fish already so.")
	a.refuses("update_lists", `{"remind": [{"list": "House", "items": ["Fish"], "day": "2026-06-08", "for": "Kim"}]}`, "who: lists.error.who")
	a.refuses("update_lists", `{"remind": [{"list": "House", "items": ["Fish"], "day": "2026-05-08"}]}`, "day: lists.error.past")
	a.refuses("update_lists", `{"remind": [{"list": "House", "items": ["Eels"], "day": "2026-07-08"}]}`, `nothing was changed: "Eels" isn't on House`)
	for _, who := range []string{"both", "Everyone", ""} {
		if id, err := called(t.Context(), c.House.DB, sam, who); err != nil || id != 0 {
			t.Errorf("%q is %d, %v", who, id, err)
		}
	}
}

// A reminder goes where its item does.
func TestReminderMoves(t *testing.T) {
	t.Parallel()
	c := newCalendar(t, "Fish")
	other := c.with(t, "Market")
	did(t)(c.set("Fish", Reminder{Day: "2026-03-02"}))
	id := c.find(t, c.list, "Fish")
	did(t)(c.EditItem(t.Context(), alex, c.list, id, "Fish", other))
	c.wantDue("2026-03-02 09:00", "0: Fish / Market, from Alex")
	did(t)(c.RemoveItem(t.Context(), alex, other, id))
	// Moved to where there's one already, that one gets it, unless it has
	// its own.
	for _, own := range []string{"", "2026-03-10"} {
		from := c.with(t, "From"+own, "Fish")
		to := c.with(t, "To"+own, "Fish")
		c.list = from
		did(t)(c.set("Fish", Reminder{Day: "2026-03-20"}))
		c.list = to
		if own != "" {
			did(t)(c.set("Fish", Reminder{Day: own}))
		}
		if _, _, err := c.Update(t.Context(), alex, Update{Move: []Move{{From: "From" + own, To: "To" + own, Items: []string{"Fish"}}}}); err != nil {
			t.Fatal(err)
		}
		c.wantDay("Fish", cmp.Or(own, "2026-03-20"))
		c.want(t, from, "|")
	}
	c.at("2026-03-02 09:01")
	c.list = other
	did(t)(c.AddItem(t.Context(), alex, other, "Fish"))
	c.wantDay("Fish", "")
	did(t)(c.set("Fish", Reminder{Day: "2026-03-03"}))
	c.undo(t, did(t)(c.Delete(t.Context(), alex, other)))
	c.wantDay("Fish", "2026-03-03")
}

// actions are what's in the history, the latest first: "kind subject user".
func actions(t *testing.T, h *house.House) []string {
	t.Helper()
	all, err := db.Collect(t.Context(), h.DB, func(r *sql.Rows, a *string) error { return r.Scan(a) },
		`SELECT kind || ' ' || subject || ' ' || coalesce(user_id, 0) FROM actions ORDER BY id DESC`)
	if err != nil {
		t.Fatal(err)
	}
	return all
}
