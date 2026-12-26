package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/i18n/i18ntest"
)

func TestMessages(t *testing.T) { i18ntest.Check(t, messages) }

// Every file the landing pages and the worker name is in the site.
func TestBuildSite(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := buildSite(t.Context(), dir, "../../site"); err == nil {
		t.Error("built a site without the app")
	}
	if err := os.WriteFile(filepath.Join(dir, "demo", "niuet.wasm"), []byte("the app"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := buildSite(t.Context(), dir, "../../site"); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	files := regexp.MustCompile(`(?:href|src|srcset)="(/[^"]+)"`)
	for name, lang := range map[string]string{"index.html": "en", "404.html": "en", "ca.html": "ca"} {
		page := read(name)
		if !strings.Contains(page, `<html lang="`+lang+`">`) || strings.Contains(page, "[site.") {
			t.Errorf("%s isn't in %s, or lacks a text", name, lang)
		}
		if turns := strings.Contains(page, "language.js"); turns != (lang == "en") {
			t.Errorf("%s turns to the browser's language: %t", name, turns)
		}
		found := files.FindAllStringSubmatch(page, -1)
		if len(found) < 10 {
			t.Errorf("%s names %d files", name, len(found))
		}
		for _, f := range found {
			if _, err := os.Stat(filepath.Join(dir, f[1])); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	var meta struct {
		Schema, Bytes int
		App           string
		Photos        []string
	}
	if err := json.Unmarshal([]byte(read("demo/meta.json")), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Schema == 0 || meta.Bytes != len("the app") || len(meta.Photos) == 0 {
		t.Errorf("%+v", meta)
	}
	for _, photo := range meta.Photos {
		read("demo/photos/" + photo)
	}
	if !strings.HasSuffix(read("sw.js"), "const APP = \""+meta.App+"\";\n") {
		t.Error("the worker doesn't end with the app's hash")
	}
	if err := buildSite(t.Context(), dir, "../../site"); err == nil {
		t.Error("built over a site that was there")
	}
}
