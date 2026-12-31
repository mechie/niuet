package cooking

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web"
)

// Sending a recipe to someone who doesn't use the app: the recipe alone,
// as a picture or as text, through the phone's own share menu.

func (s *pages) sendRoutes(mux web.Router) {
	mux.HandleFunc("GET /cooking/r/{recipe}/send", s.send)
	mux.HandleFunc("GET /cooking/r/{recipe}/dish.svg", s.dishImage)
}

// sendPage is a recipe to send, which holds nothing but the recipe: what
// it's called, makes, takes and says to do.
type sendPage struct {
	AsText   bool
	To       string // the other way to send it
	Recipe   Named
	File     string // the picture's name
	Facts    string // "Serves 4, 35 min"
	Image    string
	Groups   []ingredientGroup
	Steps    []sentStep
	Tips     string
	Written  string
	optional string // "optional", as its reader has it
}

// A sentStep is numbered in words that can be drawn.
type sentStep struct{ Number, Text string }

func (s *pages) send(w http.ResponseWriter, r *http.Request) {
	p, v := s.Printer(r), r.URL.Query()
	version, _ := strconv.Atoi(v.Get("version"))
	rec, err := s.Recipe(r.Context(), recipeID(r), max(version, 0))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	want, _ := strconv.Atoi(v.Get("for"))
	at := Path(rec.ID, rec.Title)
	how := scale(p, rec.Version.Yield, want, at, url.Values{"version": {strconv.Itoa(rec.Version.Number)}})
	d, keep := sent(p, rec, how), how.keep
	back := address(at, keep)
	if d.AsText = v.Get("as") == "text"; !d.AsText {
		keep.Set("as", "text")
	}
	d.To = address(at+"/send", keep)
	s.Render(w, r, http.StatusOK, "cooking/send", &web.Page{
		Title: p.T("cooking.send_this"), Tab: home, Back: &web.Link{URL: back, Label: rec.Title}, Data: d,
	})
}

// sent is what of a recipe goes to someone else, made for as many as how says.
func sent(p *i18n.Printer, rec Recipe, how scaling) sendPage {
	v := rec.Version
	d := sendPage{
		Recipe: Named{ID: rec.ID, Title: rec.Title}, File: strings.TrimPrefix(Path(rec.ID, rec.Title), "/cooking/r/") + ".png",
		Image: Path(rec.ID, rec.Title) + "/dish.svg", Groups: grouped(p, v.Ingredients, how.factor), Tips: v.Tips,
		optional: p.T("cooking.optional"),
	}
	for i, step := range v.Steps {
		d.Steps = append(d.Steps, sentStep{strconv.Itoa(i+1) + ".", step})
	}
	if rec.Cover.Name != "" {
		d.Image = rec.Cover.Thumb()
	}
	var facts []string
	if v.Yield.Low > 0 { // else how many times over it is means nothing to who gets it
		facts = append(facts, how.Makes)
	}
	if t := max(v.Total, v.Active); t > 0 {
		facts = append(facts, minutes(p, t))
	}
	d.Facts = strings.Join(facts, ", ")
	d.Written = d.write()
	return d
}

// write is it as text, as someone would type it into a message.
func (d sendPage) write() string {
	var b strings.Builder
	b.WriteString(d.Recipe.Title + "\n")
	if d.Facts != "" {
		b.WriteString(d.Facts + "\n")
	}
	for _, g := range d.Groups {
		b.WriteString("\n")
		if g.Name != "" {
			b.WriteString(g.Name + ":\n")
		}
		for _, i := range g.Items {
			switch b.WriteString("- "); {
			case i.Counted():
				b.WriteString(i.Amount + " " + i.Name)
			case i.Amount != "":
				b.WriteString(i.Name + ", " + i.Amount)
			default:
				b.WriteString(i.Name)
			}
			if i.Note != "" {
				b.WriteString(", " + i.Note)
			}
			if i.Optional {
				b.WriteString(" (" + d.optional + ")")
			}
			b.WriteString("\n")
		}
	}
	for i, step := range d.Steps {
		if i == 0 {
			b.WriteString("\n")
		}
		b.WriteString(step.Number + " " + step.Text + "\n")
	}
	if d.Tips != "" {
		b.WriteString("\n" + d.Tips + "\n")
	}
	return b.String()
}

// dishImage is a recipe's drawn dish as a file, which a script can put in
// a picture: it can't an <svg> of the page's.
func (s *pages) dishImage(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Recipe(r.Context(), recipeID(r), 0)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-cache")
	svg := strings.Replace(string(rec.Dish.Draw("dish")), "<svg ", `<svg xmlns="http://www.w3.org/2000/svg" width="288" height="288" `, 1)
	_, _ = io.WriteString(w, svg)
}
