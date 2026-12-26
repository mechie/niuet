package cooking

import (
	"fmt"
	"net/http"
	"net/url"
	"sync"
)

// sentForms remembers the forms that saved something new, so that one sent
// again, because its answer was lost or it was tapped twice, doesn't save
// it twice. They're kept in memory: a form lives minutes.
type sentForms struct {
	mu    sync.Mutex
	saved map[string]*sentForm
	order []string // the oldest first
}

type sentForm struct {
	sync.Mutex
	saved  bool
	action int64 // what it did
}

// sentKept is how many forms are remembered.
const sentKept = 500

// of is the form a request sends, by the key it was drawn with (rand.Text)
// and what it says: changed since, it's another one. Two of the same wait
// for each other with its lock.
func (f *sentForms) of(r *http.Request) *sentForm {
	key := r.PostForm.Get("key")
	if key == "" {
		return &sentForm{}
	}
	says := url.Values{}
	if r.MultipartForm != nil {
		for name, files := range r.MultipartForm.File {
			for _, file := range files {
				says.Add(name, fmt.Sprint(file.Filename, file.Size))
			}
		}
	}
	key = r.URL.Path + " " + r.PostForm.Encode() + " " + says.Encode()
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.saved[key]; s != nil {
		return s
	}
	if f.saved == nil {
		f.saved = map[string]*sentForm{}
	}
	if len(f.order) == sentKept {
		delete(f.saved, f.order[0])
		f.order = f.order[1:]
	}
	s := &sentForm{}
	f.saved[key] = s
	f.order = append(f.order, key)
	return s
}
