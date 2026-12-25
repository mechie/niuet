package web

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"sync"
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
}

// sentKept is how many forms are remembered.
const sentKept = 500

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
				says.Add(name, fmt.Sprint(file.Filename, file.Size))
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
	if len(f.order) == sentKept {
		delete(f.saved, f.order[0])
		f.order = f.order[1:]
	}
	s := &SentForm{}
	f.saved[key] = s
	f.order = append(f.order, key)
	return s
}
