package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/mechie/niuet/internal/demosite"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web"
)

// buildSite writes the demo site to dir, beside the app already built
// into dir/demo/niuet.wasm: the house and its photos, the app's static
// files, the service worker and the landing page (also the 404 page, so a
// deep link starts the demo and then goes there), from the sources in src.
// The worker reads demo/meta.json to tell a saved house of an older
// schema, and the app's size to count its download (the host may send it
// compressed). The worker ends with the app's hash (APP), as meta.json has
// it: a browser updates a worker only when its scripts change, and a
// release may change only the app.
func buildSite(ctx context.Context, dir, src string) error {
	demo := filepath.Join(dir, "demo")
	app, err := os.ReadFile(filepath.Join(demo, "niuet.wasm"))
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(demo, "demo.db")); err == nil {
		return fmt.Errorf("%s already has a site: start from one with only the app in demo/, as make site does", dir)
	}
	schema, err := demosite.Build(ctx, filepath.Join(demo, "demo.db"), filepath.Join(demo, "photos"), time.Now())
	if err != nil {
		return err
	}
	photos, err := publish(filepath.Join(demo, "photos"))
	if err != nil {
		return err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(app))
	meta, err := json.Marshal(map[string]any{"schema": schema, "bytes": len(app), "app": hash, "photos": photos})
	if err != nil {
		return err
	}
	worker, err := os.ReadFile(filepath.Join(src, "sw.js"))
	if err != nil {
		return err
	}
	files, err := os.ReadFile(filepath.Join(src, "fs.js"))
	if err != nil {
		return err
	}
	return errors.Join(
		writeFile(filepath.Join(demo, "meta.json"), meta),
		writeFile(filepath.Join(demo, "fs.js"), files),
		writeFile(filepath.Join(dir, "sw.js"), fmt.Appendf(worker, "const APP = %q;\n", hash)),
		os.CopyFS(filepath.Join(dir, "static"), web.StaticFS()),
		os.CopyFS(filepath.Join(dir, "landing"), os.DirFS(filepath.Join(src, "landing"))),
		writeLanding(dir, src, app),
	)
}

// publish lets a web server read the photos, which the app keeps to
// itself, and gives their names.
func publish(dir string) ([]string, error) {
	if err := os.Chmod(dir, 0o755); err != nil { // #nosec G302 -- a public website's folder
		return nil, err
	}
	names, err := fs.Glob(os.DirFS(dir), "*.jpg")
	for _, name := range names {
		err = errors.Join(err, os.Chmod(filepath.Join(dir, name), 0o644)) // #nosec G302 -- a public website's file
	}
	return names, err
}

// landingPages names each language's landing page; English's is the
// site's index, and its 404 page too.
var landingPages = map[string][]string{"en": {"index.html", "404.html"}, "ca": {"ca.html"}}

// shots are the landing page's pictures, each a screenshot of the demo
// house in site/landing/ in both languages, light and dark.
var shots = []string{"recipe", "cooking", "list"}

// writeLanding writes the landing page in each language. app is what its
// button downloads, which it says the size of.
func writeLanding(dir, src string, app []byte) error {
	var small bytes.Buffer
	z := gzip.NewWriter(&small)
	z.Write(app)
	if err := z.Close(); err != nil {
		return err
	}
	texts, err := i18n.Merge(messages)
	if err != nil {
		return err
	}
	type page struct{ Lang, Page string }
	other := map[string]page{"en": {"ca", "/ca.html"}, "ca": {"en", "/"}}
	for lang, names := range landingPages {
		tpl, err := template.New("index.html").Funcs(template.FuncMap{"t": texts.For(lang).T}).ParseFiles(filepath.Join(src, "index.html"))
		if err != nil {
			return err
		}
		var b bytes.Buffer
		err = tpl.Execute(&b, struct {
			Lang      string
			Default   bool
			Other     page
			Megabytes int
			Shots     []string
		}{lang, lang == i18n.Default, other[lang], (small.Len() + 999_999) / 1_000_000, shots})
		for _, name := range names {
			err = errors.Join(err, writeFile(filepath.Join(dir, name), b.Bytes()))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func writeFile(path string, b []byte) error {
	return os.WriteFile(path, b, 0o644) // #nosec G306 G703 -- a public website's file, in the folder the caller chose
}
