package web

import (
	"crypto/sha256"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// SentForms remembers the forms that saved something new, so that one sent
// again, because its answer was lost or it was tapped twice, doesn't save
// it twice. They're kept in memory: a form lives minutes.
type SentForms struct {
	mu    sync.Mutex
	saved map[string]*SentForm
	order []string // the oldest first
}

// A SentForm is locked while it's being saved.
type SentForm struct {
	sync.Mutex
	Saved  bool
	Action int64  // what it did
	To     string // where that led, if it takes knowing
	at     time.Time
}

// sentKept is how many forms are remembered, or more if they're of the last
// sentFor.
const (
	sentKept = 500
	sentFor  = time.Hour
)

// Of is the form a request sends, by the key it was drawn with (rand.Text)
// and what it says, but for how long ago (what waited for signal says):
// changed since, it's another one. Two of the same wait
// for each other with its lock.
func (f *SentForms) Of(r *http.Request) *SentForm {
	key := r.PostForm.Get("key")
	if key == "" {
		return &SentForm{}
	}
	says := url.Values{}
	if r.MultipartForm != nil {
		for name, files := range r.MultipartForm.File {
			for _, file := range files {
				is, err := sum(file)
				if err != nil {
					return &SentForm{} // what saves it will say what's wrong
				}
				says.Add(name, is)
			}
		}
	}
	form := maps.Clone(r.PostForm)
	form.Del("ago")
	key = r.URL.Path + " " + form.Encode() + " " + says.Encode()
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.saved[key]; s != nil {
		return s
	}
	if f.saved == nil {
		f.saved = map[string]*SentForm{}
	}
	for len(f.order) >= sentKept && time.Since(f.saved[f.order[0]].at) > sentFor {
		delete(f.saved, f.order[0])
		f.order = f.order[1:]
	}
	s := &SentForm{at: time.Now()}
	f.saved[key] = s
	f.order = append(f.order, key)
	return s
}

// sum tells a file from any other: the app's scripts call every photo the
// same, and two can be of one size.
func sum(file *multipart.FileHeader) (string, error) {
	f, err := file.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return string(h.Sum(nil)), err
}
