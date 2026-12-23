package demosite

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type built struct {
	house  []byte
	photos string
}

var (
	shipped = sync.OnceValues(func() (built, error) {
		dir, err := os.MkdirTemp("", "demosite")
		if err != nil {
			return built{}, err
		}
		b := built{photos: filepath.Join(dir, "photos")}
		path := filepath.Join(dir, "demo.db")
		if _, err := Build(context.Background(), path, b.photos, time.Now()); err != nil {
			return built{}, err
		}
		b.house, err = os.ReadFile(path)
		return b, err
	})
	quiet = slog.New(slog.DiscardHandler)
)

func TestMain(m *testing.M) {
	code := m.Run()
	if b, err := shipped(); err == nil {
		os.RemoveAll(filepath.Dir(b.photos))
	}
	os.Exit(code)
}

func open(t *testing.T) *Server {
	t.Helper()
	b, err := shipped()
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), b.house, Config{Version: "test", Log: quiet, Photos: b.photos})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func do(t *testing.T, s *Server, method, target, form, mode string) (*http.Response, string) {
	t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(form))
	if form != "" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res := s.Do(r, mode, "")
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// add puts something on the first list.
func add(t *testing.T, s *Server, text string) {
	t.Helper()
	if res, body := do(t, s, "POST", "/lists/1/items", url.Values{"text": {text}}.Encode(), "navigate"); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("add: %d %s", res.StatusCode, body)
	}
}

func TestBuild(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path, photos := filepath.Join(dir, "demo.db"), filepath.Join(dir, "photos")
	v, err := Build(t.Context(), path, photos, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if v == 0 {
		t.Error("schema version 0")
	}
	if _, err := os.Stat(path + "-wal"); err == nil {
		t.Error("a -wal file is left beside the house")
	}
	if files, _ := os.ReadDir(photos); len(files) == 0 {
		t.Error("no photos written")
	}
}

// Every tab opens, and the photos are there.
func TestPages(t *testing.T) {
	t.Parallel()
	s := open(t)
	for _, path := range []string{"/cooking", "/cooking/kitchen", "/lists/1", "/notes", "/settings", "/history", "/healthz"} {
		if res, body := do(t, s, "GET", path, "", "navigate"); res.StatusCode != http.StatusOK {
			t.Errorf("%s: %d %.200s", path, res.StatusCode, body)
		}
	}
	b, err := shipped()
	if err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(b.photos)
	if err != nil {
		t.Fatal(err)
	}
	if res, _ := do(t, s, "GET", "/photos/"+files[0].Name(), "", "no-cors"); res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("a photo: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
}

// The worker passes the page's whole URL, so a form posted from the site
// itself passes the app's cross-origin protection and one from elsewhere
// doesn't.
func TestCrossOrigin(t *testing.T) {
	t.Parallel()
	s := open(t)
	for origin, want := range map[string]int{"https://demo.example": http.StatusSeeOther, "https://elsewhere.example": http.StatusForbidden} {
		r := httptest.NewRequest("POST", "https://demo.example/lists/1/items", strings.NewReader("text=Figs"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
		if got := s.Do(r, "navigate", "").StatusCode; got != want {
			t.Errorf("POST from %s: %d, want %d", origin, got, want)
		}
	}
}

// The toast travels in a cookie the worker can't keep, so Do keeps it:
// the next page shows it, once.
func TestToastCrossesRequests(t *testing.T) {
	t.Parallel()
	s := open(t)
	add(t, s, "Figs")
	do(t, s, "POST", "/lists/1/items", "text=Dates", "navigate")
	res, _ := do(t, s, "POST", "/lists/1/clear", "", "navigate")
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Set-Cookie") != "" {
		t.Fatalf("clear: %d, Set-Cookie %q", res.StatusCode, res.Header.Get("Set-Cookie"))
	}
	const shown = `data-hook="toast"`
	if _, body := do(t, s, "GET", "/lists/1", "", "navigate"); !strings.Contains(body, shown) {
		t.Error("the page after has no toast")
	}
	if _, body := do(t, s, "GET", "/lists/1", "", "navigate"); strings.Contains(body, shown) {
		t.Error("the toast showed twice")
	}
}

func TestDoPassesCookiesAndMode(t *testing.T) {
	t.Parallel()
	var got []string
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Cookie")+"|"+r.Header.Get("Sec-Fetch-Mode")+"|"+r.Header.Get("Tailscale-User-Login")+"|"+r.Header.Get("Accept-Encoding"))
		if r.URL.Path == "/set" {
			http.SetCookie(w, &http.Cookie{Name: "kept", Value: "1", Path: "/", Secure: true, HttpOnly: true})
		}
	})
	s := newServer(nil, "", app)
	s.Do(httptest.NewRequest("GET", "/set", nil), "navigate", "")
	r := httptest.NewRequest("GET", "/next", nil)
	r.Header.Set("Cookie", "forged=1; tab=/notes; at=%2Fnotes%2F2")
	r.Header.Set("Accept-Encoding", "gzip") // a Response a worker makes isn't decoded
	r.Header.Set("Sec-Fetch-Mode", "no-cors")
	s.Do(r, "cors", "Europe/Madrid")
	r = httptest.NewRequest("GET", "/next", nil)
	r.Header.Set("Sec-Fetch-Mode", "no-cors")
	s.Do(r, "", "")
	want := []string{"|navigate|" + Login + "|", "at=%2Fnotes%2F2; tab=/notes; kept=1; tz=Europe%2FMadrid|cors|" + Login + "|", "kept=1|no-cors|" + Login + "|"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// What a visitor changes is in the copy the worker keeps, and the house it
// was opened from stays as it was.
func TestSave(t *testing.T) {
	t.Parallel()
	b, err := shipped()
	if err != nil {
		t.Fatal(err)
	}
	before := bytes.Clone(b.house)
	s := open(t)
	add(t, s, "Kept in the browser")
	var kept []byte
	if err := s.Save(t.Context(), func(house []byte) { kept = house }); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.house, before) {
		t.Error("a change wrote into the house it was opened from")
	}
	again, err := Open(t.Context(), kept, Config{Version: "test", Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if _, body := do(t, again, "GET", "/lists/1", "", "navigate"); !strings.Contains(body, "Kept in the browser") {
		t.Error("what was added is gone from the copy")
	}
}

func TestOpenRefuses(t *testing.T) {
	t.Parallel()
	if s, err := Open(t.Context(), []byte("not a house"), Config{Log: quiet}); err == nil {
		s.Close()
		t.Error("opened something that isn't a house")
	}
}
