package web

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"maps"
	"path"
	"reflect"
	"strings"

	"github.com/mechie/niuet/internal/i18n"
)

// assetVersion changes whenever a static file does, so browsers that
// cached the old one (for a day; see cacheStatic) fetch the new one.
var assetVersion = hashStatic()

func hashStatic() string {
	h := sha256.New()
	fs.WalkDir(staticFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := fs.ReadFile(staticFS, p)
			h.Write([]byte(p))
			h.Write(b)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// shell is the app's own pages, as a section of no name.
func shell() Section {
	sub, _ := fs.Sub(templateFS, "templates")
	return Section{Templates: sub, Pages: map[string]reflect.Type{
		"error":    reflect.TypeFor[errorPage](),
		"history":  reflect.TypeFor[historyData](),
		"consent":  reflect.TypeFor[consentData](),
		"home":     nil,
		"message":  reflect.TypeFor[messageData](),
		"settings": reflect.TypeFor[settingsData](),
	}}
}

// pageTypes is the type of every page's Data, by the page's full name.
func pageTypes(sections []Section) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for _, s := range append([]Section{shell()}, sections...) {
		for name, t := range s.Pages {
			out[path.Join(s.Name, name)] = t
		}
	}
	return out
}

// PageTypes is the type of every page's Data, by the page's full name.
func (a *App) PageTypes() map[string]reflect.Type { return a.types }

// Pages are the parsed pages in the default locale, by full name.
func (a *App) Pages() map[string]*template.Template { return a.pages[i18n.Default] }

// Funcs are the template functions a section's pages may call; the
// shell's own with a nil section.
func Funcs(p *i18n.Printer, s *Section) template.FuncMap {
	fm := template.FuncMap{
		"dict": dict,
		"icon": icon,
		"list": func(v ...string) []string { return v },
		"initial": func(name string) string {
			for _, r := range name {
				return strings.ToUpper(string(r))
			}
			return "?"
		},
		"t":    p.T,
		"tn":   p.N,
		"date": p.Date,
		"num":  p.Number,
		"int":  p.Int,
	}
	if s != nil && s.Funcs != nil {
		maps.Copy(fm, s.Funcs(p))
	}
	return fm
}

// parsePages parses each page together with the layout, the shell's
// shared templates and its section's, once per locale, so that a request
// only has to run it.
func parsePages(b *i18n.Bundle, sections []Section) (map[string]map[string]*template.Template, error) {
	out := map[string]map[string]*template.Template{}
	own := shell()
	for _, lang := range i18n.Locales() {
		p := b.For(lang)
		out[lang] = map[string]*template.Template{}
		for _, s := range append([]Section{own}, sections...) {
			t, err := template.New("").Funcs(Funcs(p, &s)).ParseFS(own.Templates, "_*.html")
			if err != nil {
				return nil, err
			}
			for name := range s.Pages {
				full := path.Join(s.Name, name)
				if out[lang][full] != nil {
					return nil, fmt.Errorf("web: two sections have a page %s", full)
				}
				page, err := t.Clone()
				if err != nil {
					return nil, err
				}
				if s.Name != "" {
					if shared, _ := fs.Glob(s.Templates, "_*.html"); len(shared) > 0 {
						if page, err = page.ParseFS(s.Templates, shared...); err != nil {
							return nil, fmt.Errorf("web: %s: %w", s.Name, err)
						}
					}
				}
				if page, err = page.ParseFS(s.Templates, name+".html"); err != nil {
					return nil, fmt.Errorf("web: page %s: %w", full, err)
				}
				out[lang][full] = page
			}
		}
	}
	return out, nil
}

func dict(kv ...any) (map[string]any, error) {
	if len(kv)%2 != 0 {
		return nil, errors.New("dict: odd number of arguments")
	}
	m := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			return nil, errors.New("dict: key is not a string")
		}
		m[k] = kv[i+1]
	}
	return m, nil
}
