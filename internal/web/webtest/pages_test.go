package webtest

import (
	"html/template"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web"
)

// CheckPages would pass on anything if the walk stopped short: these are
// the places a wrong field can hide.
func TestPageErrors(t *testing.T) {
	t.Parallel()
	type row struct{ Name string }
	type data struct {
		Rows []row
		By   map[string]row
		One  *row
		Next chan row
		Big  int64
	}
	has := func(id string) bool {
		return slices.Contains([]string{"yes", "eggs.one", "eggs.other", "ducks.other"}, id)
	}
	funcs := template.FuncMap{"t": func(string) string { return "" }, "tn": func(string, int) string { return "" }, "first": func(rs []row) row { return rs[0] }}
	for body, bad := range map[string]string{
		`{{.Data.One.Name}}{{range .Data.Rows}}{{.Name}}{{end}}{{$.Title}}`: "",
		`{{.Data.Nope}}`:                                                                    "Nope",
		`{{range .Data.Rows}}{{.Nope}}{{end}}`:                                              "Nope",
		`{{range $i, $r := .Data.Rows}}{{$r.Nope}}{{end}}`:                                  "Nope",
		`{{range .Data.By}}{{.Nope}}{{end}}`:                                                "Nope",
		`{{with .Data.One}}{{.Nope}}{{end}}`:                                                "Nope",
		`{{with .Data.One}}{{else}}{{.Nope}}{{end}}`:                                        "Nope",
		`{{if .Data.One}}{{else}}{{.Nope}}{{end}}`:                                          "Nope",
		`{{(index .Data.Rows 0).Nope}}`:                                                     "Nope",
		`{{(0 | index .Data.Rows).Name}}`:                                                   "",
		`{{(0 | index .Data.Rows).Nope}}`:                                                   "Nope",
		`{{(.Data.Rows | index).Name}}`:                                                     "no field Name in []",
		`{{range .Data.Next}}{{.Name}}{{end}}`:                                              "",
		`{{range .Data.Next}}{{.Nope}}{{end}}`:                                              "Nope",
		`{{range .Data.Big}}{{.Nope}}{{end}}`:                                               "Nope",
		`{{(first .Data.Rows).Nope}}`:                                                       "Nope",
		`{{$x := .Data.One}}{{$x.Nope}}`:                                                    "Nope",
		`{{define "part"}}{{.Nope}}{{end}}{{template "part" .Data.One}}`:                    "Nope",
		`{{define "loop"}}{{template "loop" .}}{{end}}{{template "loop" .}}`:                "",
		`{{t "yes"}}{{tn "eggs" 1}}`:                                                        "",
		`{{if .Data.One}}{{t "nope"}}{{end}}`:                                               "no message nope",
		`{{$x := t "nope"}}`:                                                                "no message nope",
		`{{tn "yes" 2}}`:                                                                    "no plural message yes",
		`{{tn "ducks" 1}}`:                                                                  "no plural message ducks",
		`{{t ("nope")}}`:                                                                    "no message nope",
		`{{"nope" | t}}`:                                                                    "no message nope",
		`{{("nope") | t}}{{1 | t}}`:                                                         "no message nope",
		`{{tn ("ducks") 1}}`:                                                                "no plural message ducks",
		`{{t (print "no" "pe")}}{{"yes" | print "no" | t}}{{t (.Title | print)}}`:           "",
		`{{$x := .Data.One}}{{with $x = .Data.Rows}}{{end}}`:                                "$x is set again",
		`{{$x := .Data.One}}{{range $x = .Data.Rows}}{{end}}`:                               "$x is set again",
		`{{$x := .Data.One}}{{if true}}{{$x := .Data.Rows}}{{end}}{{$x.Name}}`:              "",
		`{{$x := .Data.One}}{{with $x := .Data.Rows}}{{end}}{{$x.Name}}`:                    "",
		`{{range $x := .Data.Rows}}{{$x.Name}}{{else}}{{$x.Name}}{{end}}`:                   "no field Name in []",
		`{{range $i, $x := .Data.Rows}}{{$x.Name}}{{else}}{{index $i 0}}{{$x.Name}}{{end}}`: "no field Name in []",
		`{{range $x := .Data.Rows}}{{$x.Name}}{{else}}{{(index $x 0).Name}}{{end}}`:         "",
		`{{define "part"}}{{t "nope"}}{{.Any}}{{end}}{{template "part"}}`:                   "no message nope",
	} {
		set := template.Must(template.New("layout").Funcs(funcs).Parse(body))
		errs := strings.Join(pageErrors(set, funcs, reflect.TypeFor[data](), has), "; ")
		if (errs == "") != (bad == "") || !strings.Contains(errs, bad) {
			t.Errorf("%s: %q, want %q", body, errs, bad)
		}
	}
	set := template.Must(template.New("layout").Parse(`{{.Data}}`))
	if errs := pageErrors(set, nil, nil, has); len(errs) != 1 {
		t.Errorf("Data on a page with none: %q", errs)
	}
}

func TestCheckPagesShell(t *testing.T) {
	t.Parallel()
	c := New(t)
	if len(c.App.Pages()) == 0 {
		t.Fatal("no pages")
	}
	CheckPages(t, c.App)
}

// Two sections can each have a function of the same name.
func TestCheckPagesOwnFuncs(t *testing.T) {
	t.Parallel()
	section := func(name, page string, sum any) web.Section {
		return web.Section{
			Name: name, Pages: map[string]reflect.Type{"page": nil},
			Templates: fstest.MapFS{"page.html": {Data: []byte(`{{define "content"}}` + page + `{{end}}`)}},
			Funcs:     func(*i18n.Printer) template.FuncMap { return template.FuncMap{"sum": sum} },
		}
	}
	CheckPages(t, New(t,
		section("a", `{{(sum).Name}}`, func() struct{ Name string } { return struct{ Name string }{} }),
		section("b", `{{(sum).Count}}`, func() struct{ Count int } { return struct{ Count int }{} }),
	).App)
}
