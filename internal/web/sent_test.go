package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestSentForms(t *testing.T) {
	t.Parallel()
	var f SentForms
	sent := func(key string) *SentForm {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.PostForm = url.Values{"key": {key}}
		return f.Of(r)
	}
	first, none := sent("0"), sent("")
	if sent("0") != first || sent("") == none {
		t.Error("a form isn't itself, or one without a key is another")
	}
	first.Saved = true
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.PostForm = url.Values{"key": {"0"}, "ago": {"60"}}
	if f.Of(r) != first || r.PostForm.Get("ago") != "60" {
		t.Error("one sent again later is another")
	}
	for i := range sentKept {
		sent(fmt.Sprint(i + 1))
	}
	if len(f.saved) != sentKept || len(f.order) != sentKept || sent(fmt.Sprint(sentKept)) == first || sent("0") == first {
		t.Errorf("%d forms remembered", len(f.saved))
	}
}
