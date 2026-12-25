package web

import (
	"bytes"
	"errors"
	"fmt"
	"mime/multipart"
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
	if len(f.saved) != sentKept+1 || sent("0") != first {
		t.Errorf("%d forms of just now remembered", len(f.saved))
	}
	first.at, sent("1").at = first.at.Add(-2*sentFor), first.at.Add(-2*sentFor)
	last := sent(fmt.Sprint(sentKept))
	if sent("new"); len(f.saved) != sentKept || len(f.order) != sentKept || sent(fmt.Sprint(sentKept)) != last || sent("0") == first {
		t.Errorf("%d forms remembered", len(f.saved))
	}
}

// Another photo is another form, though its name and size are the same.
func TestSentFormsFiles(t *testing.T) {
	t.Parallel()
	var f SentForms
	sent := func(photo string) *SentForm {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		part, err := w.CreateFormFile("photos", "photo")
		if err == nil {
			_, err = part.Write([]byte(photo))
		}
		if err := errors.Join(err, w.WriteField("key", "k"), w.Close()); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/", &body)
		r.Header.Set("Content-Type", w.FormDataContentType())
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		return f.Of(r)
	}
	one := sent("one")
	if sent("one") != one || sent("two") == one {
		t.Error("a form isn't itself, or is one with another photo")
	}
	lost := httptest.NewRequest(http.MethodPost, "/", nil)
	lost.PostForm = url.Values{"key": {"k"}}
	lost.MultipartForm = &multipart.Form{File: map[string][]*multipart.FileHeader{"photos": {{}}}}
	if first, again := f.Of(lost), f.Of(lost); first == again {
		t.Error("a photo that can't be read is taken for one that was saved")
	}
}
