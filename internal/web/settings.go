package web

import (
	"net/http"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
)

type settingsData struct {
	Locales []string
	Claude  *connections // nil: nothing to connect to, nor connected
	Devices []device     // that get notifications
}

func (a *App) settings(w http.ResponseWriter, r *http.Request) {
	a.showSettings(w, r, nil)
}

// showSettings shows Settings, with why a change was refused if it was.
func (a *App) showSettings(w http.ResponseWriter, r *http.Request, refused error) {
	claude, err := a.connections(r)
	if err != nil {
		a.Fail(w, r, err)
		return
	}
	devices, err := a.devices(r)
	if err != nil {
		a.Fail(w, r, err)
		return
	}

	p := a.Printer(r)
	back := &Link{URL: "/", Label: "Niuet"}
	if len(a.tabs) > 0 {
		back = &Link{URL: a.tabs[0].Path, Label: p.T(a.tabs[0].Label)}
	}
	page := &Page{Title: p.T("settings.title"), Back: back, Data: settingsData{Locales: i18n.Locales(), Claude: claude, Devices: devices}}
	if refused != nil {
		a.FormError(w, r, refused, "settings", page)
		return
	}
	a.Render(w, r, http.StatusOK, "settings", page)
}

// settingsSave saves the settings the form has: the theme, the language.
func (a *App) settingsSave(w http.ResponseWriter, r *http.Request) {
	u, f := a.User(r).ID, r.PostForm
	locale, theme := f.Get("locale"), f.Get("theme")
	if locale != "" && !i18n.Supported(locale) {
		a.showSettings(w, r, &house.ValidationError{Field: "locale", Msg: "error.choice"})
		return
	}
	if f.Has("theme") {
		if err := a.House.SetTheme(r.Context(), u, theme); err != nil {
			a.showSettings(w, r, err)
			return
		}
	}
	if f.Has("locale") {
		if err := a.House.SetLocale(r.Context(), u, locale); err != nil {
			a.Fail(w, r, err)
			return
		}
	}
	SeeOther(w, r, "/settings")
}
