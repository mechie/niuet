package web

import (
	"net/http"
	"time"

	"github.com/mechie/niuet/internal/export"
)

// Exports are how sections write their data.
func Exports(sections []Section) []export.Section {
	var out []export.Section
	for _, s := range sections {
		if s.Export != nil {
			out = append(out, s.Export)
		}
	}
	return out
}

// export sends everything as a zip. It's written as it goes, so an error
// once it's under way can only cut it short, which leaves a zip that
// doesn't open.
func (a *App) export(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Minute)) // at worst it's cut short
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+export.Name(a.Today(r))+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := export.Write(r.Context(), w, a.House, a.Photos, Exports(a.Sections), a.Version); err != nil {
		a.Log.Error("export failed", "err", err)
		panic(http.ErrAbortHandler)
	}
}
