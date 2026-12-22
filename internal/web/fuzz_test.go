package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// localPath guards every redirect and back link (SeeOther, Redirect). Whatever it accepts must stay on the site as a browser
// reads it once http.Redirect has cleaned it: browsers drop tabs and
// newlines and take a backslash for a slash.
func FuzzLocalPath(f *testing.F) {
	for _, s := range []string{
		"/", "/cooking/r/1-stew", "/cooking?status=keeper&q=pie#x", "//evil.example", `/\evil.example`,
		"/\t/evil.example", "/\n/evil.example", "https://evil.example/", "javascript:alert(1)", "/%2F%2Fevil.example",
		" /x", "", `\\evil.example`, "/./", "/..//evil.example", `/a/../\evil.example`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, p string) {
		if !localPath(p) {
			return
		}
		rec := httptest.NewRecorder()
		http.Redirect(rec, httptest.NewRequest(http.MethodGet, "/", nil), p, http.StatusSeeOther)
		browser := strings.NewReplacer("\t", "", "\n", "", "\r", "", `\`, "/").Replace(rec.Header().Get("Location"))
		if !strings.HasPrefix(browser, "/") || strings.HasPrefix(browser, "//") {
			t.Fatalf("localPath(%q) is true, but a browser goes to %q", p, browser)
		}
		u, err := url.Parse(browser)
		if err != nil || u.Host != "" || u.Scheme != "" || u.User != nil {
			t.Fatalf("localPath(%q) is true, but it reads as %#v (%v)", p, u, err)
		}
	})
}
