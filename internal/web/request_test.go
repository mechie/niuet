package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSeeOtherStaysOnSite(t *testing.T) {
	t.Parallel()
	for to, want := range map[string]string{
		"/a?b=c#d": "/a?b=c#d", "/": "/",
		"": "/", "a": "/", "//evil.example": "/", "https://evil.example": "/", `/\evil.example`: "/", "/\t/evil.example": "/",
		`/a/../\evil.example`: "/", "/#\t/../\t/evil.example": "/", "/%zz": "/",
	} {
		w := httptest.NewRecorder()
		SeeOther(w, httptest.NewRequest(http.MethodGet, "/x", nil), to)
		if got := w.Header().Get("Location"); w.Code != http.StatusSeeOther || got != want {
			t.Errorf("%q: %d to %q, want %q", to, w.Code, got, want)
		}
	}
}

func TestDictAndIcon(t *testing.T) {
	t.Parallel()
	if m, err := dict("a", 1, "b", 2); err != nil || m["a"] != 1 || m["b"] != 2 {
		t.Errorf("%v %v", m, err)
	}
	if _, err := dict("a"); err == nil {
		t.Error("an odd number of arguments passed")
	}
	if _, err := dict(1, 2); err == nil {
		t.Error("a number passed as a key")
	}
	if _, err := icon("nope"); err == nil {
		t.Error("an unknown icon passed")
	}
}
