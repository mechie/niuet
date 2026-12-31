package web

import (
	"net/http"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
)

type settingsData struct {
	Locales []string
}

func (a *App) settings(w http.ResponseWriter, r *http.Request) {
	a.Render(w, r, http.StatusOK, "settings", a.settingsPage(r))
}

func (a *App) settingsPage(r *http.Request) *Page {
	p := a.Printer(r)
	back := &Link{URL: "/", Label: "Niuet"}
	if len(a.tabs) > 0 {
		back = &Link{URL: a.tabs[0].Path, Label: p.T(a.tabs[0].Label)}
	}
	return &Page{Title: p.T("settings.title"), Back: back, Data: settingsData{Locales: i18n.Locales()}}
}

// settingsSave saves the settings the form has: the theme, the language.
func (a *App) settingsSave(w http.ResponseWriter, r *http.Request) {
	u, f := a.User(r).ID, r.PostForm
	locale, theme := f.Get("locale"), f.Get("theme")
	if locale != "" && !i18n.Supported(locale) {
		a.FormError(w, r, &house.ValidationError{Field: "locale", Msg: "error.choice"}, "settings", a.settingsPage(r))
		return
	}
	if f.Has("theme") {
		if err := a.House.SetTheme(r.Context(), u, theme); err != nil {
			a.FormError(w, r, err, "settings", a.settingsPage(r))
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
