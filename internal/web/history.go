package web

import (
	"net/http"
	"net/url"
	pathpkg "path"
	"strconv"
	"time"

	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
)

// historyBatch is how many actions the history shows at a time.
const historyBatch = 50

// historyData is what everyone did, newest first, a day at a time.
type historyData struct {
	Days  []historyDay
	Older int64 // the last action shown, when there are more after it
	Undo  int   // for how many days one can be undone; 0: always
}

type historyDay struct {
	Label   string
	Actions []historyAction
}

type historyAction struct {
	ID      int64
	Who     string // "": the app itself
	Through string // the assistant's name
	Text    string
	Time    string
	At      string // RFC 3339, for <time datetime>
	Undone  bool
	Undo    bool // it can be
}

func (a *App) history(w http.ResponseWriter, r *http.Request) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	acts, err := a.House.History(r.Context(), max(before, 0), historyBatch+1, a.quiet...)
	if err != nil {
		a.Fail(w, r, err)
		return
	}
	d := historyData{Undo: a.UndoDays}
	if len(acts) > historyBatch {
		acts = acts[:historyBatch]
		d.Older = acts[historyBatch-1].ID
	}
	p := a.Printer(r)
	d.Days = a.historyDays(p, a.Today(r), acts)
	a.Render(w, r, http.StatusOK, "history", &Page{
		Title: p.T("history.title"), Back: &Link{URL: "/settings", Label: p.T("settings.title")}, Data: d,
	})
}

func (a *App) historyDays(p *i18n.Printer, now time.Time, acts []house.Action) []historyDay {
	var days []historyDay
	var last fuzzy.Date
	for _, act := range acts {
		at := act.At.In(now.Location())
		if day := fuzzy.DayOf(at); len(days) == 0 || day != last {
			days, last = append(days, historyDay{Label: dayLabel(p, now, day)}), day
		}
		text := a.describe(p, act.Kind, act.Subject)
		if text == "" { // a kind from another version
			text = act.Subject
		}
		d := &days[len(days)-1]
		d.Actions = append(d.Actions, historyAction{
			ID: act.ID, Who: act.Who, Through: act.Through, Text: text,
			Time: at.Format("15:04"), At: act.At.Format(time.RFC3339), Undone: act.UndoneBy != 0,
			Undo: act.UndoneBy == 0 && !act.Forgotten,
		})
	}
	return days
}

// dayLabel is Today, Yesterday or the date.
func dayLabel(p *i18n.Printer, now time.Time, day fuzzy.Date) string {
	switch day {
	case fuzzy.DayOf(now):
		return p.T("date.today")
	case fuzzy.DayOf(now.AddDate(0, 0, -1)):
		return p.T("date.yesterday")
	}
	return p.Date(day)
}

// undo undoes an action, from its toast or the history.
func (a *App) undo(w http.ResponseWriter, r *http.Request) {
	id, ok := PathID(r, "id")
	if !ok {
		a.NotFound(w, r)
		return
	}
	done, err := a.House.Undo(r.Context(), a.By(r), id)
	if err != nil {
		a.Fail(w, r, err)
		return
	}
	a.Did(w, r, done)
	SeeOther(w, r, a.standing(r, r.PostFormValue("back")))
}

// standing is the page at path, or when what it showed is gone, as after
// undoing its adding, the nearest one above it that's still there. With
// none, it's the history.
func (a *App) standing(r *http.Request, path string) string {
	if !localPath(path) {
		return "/history"
	}
	to, err := url.Parse(path)
	if err != nil {
		return "/history"
	}
	for to.Path != "/" {
		get := r.Clone(r.Context())
		get.Method, get.URL, get.Body = http.MethodGet, to, http.NoBody
		get.Form, get.PostForm = nil, nil
		w := statusOnly{header: http.Header{}, code: http.StatusOK}
		if a.mux.ServeHTTP(&w, get); w.code != http.StatusNotFound {
			return to.String()
		}
		to = &url.URL{Path: pathpkg.Dir(to.Path)}
	}
	return "/history"
}

// statusOnly is a response nobody reads but for its status.
type statusOnly struct {
	header http.Header
	code   int
}

func (w *statusOnly) Header() http.Header         { return w.header }
func (w *statusOnly) Write(b []byte) (int, error) { return len(b), nil }
func (w *statusOnly) WriteHeader(code int)        { w.code = code }
