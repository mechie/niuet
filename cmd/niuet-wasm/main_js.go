//go:build js

// Command niuet-wasm is the app for the demo site, run by its service
// worker (site/sw.js). The worker sets globalThis.niuet to
// {snapshot, ready, save} before running it; once the house is open, it
// adds niuet.serve(request) and calls ready(error).
//
//	request:  {method, url, headers: [[name, value]…], body, mode, tz}
//	response: {status, headers: [[name, value]…], body, saved}
//
// url is the whole URL, so the app's cross-origin protection compares the
// page's Origin with its real host. body is a Uint8Array. After a request
// that may have changed the house, the app copies it out and passes it to
// save(house) at once, so the worker gets them in order; saved is that
// call's promise. Photos are files in /photos, which the worker's fs
// provides (site/fs.js).
package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"syscall/js"
	_ "time/tzdata" // a browser has no zoneinfo for the visitor's time zone

	"github.com/mechie/niuet/internal/demosite"
)

var version = "dev"

func main() {
	ctx := context.Background()
	n := js.Global().Get("niuet")
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	s, err := demosite.Open(ctx, bytesFromJS(n.Get("snapshot")), demosite.Config{Version: version, Log: log, Photos: "/photos"})
	if err != nil {
		n.Call("ready", err.Error())
		return
	}
	n.Delete("snapshot")
	n.Set("serve", js.FuncOf(func(_ js.Value, args []js.Value) any {
		req := args[0]
		return promise(func() (js.Value, error) { return serve(ctx, s, req) })
	}))
	n.Call("ready", js.Null())
	select {}
}

func serve(ctx context.Context, s *demosite.Server, req js.Value) (js.Value, error) {
	method := req.Get("method").String()
	var body []byte
	if v := req.Get("body"); v.Truthy() {
		body = bytesFromJS(v)
	}
	at := req.Get("url").String()
	if _, err := url.ParseRequestURI(at); err != nil { // "/100%", which NewRequest panics on
		o := js.Global().Get("Object").New()
		o.Set("status", http.StatusBadRequest)
		o.Set("headers", js.Global().Get("Array").New())
		o.Set("body", bytesToJS([]byte("400 Bad Request")))
		return o, nil
	}
	r := httptest.NewRequest(method, at, bytes.NewReader(body))
	hs := req.Get("headers")
	for i := range hs.Length() {
		r.Header.Add(hs.Index(i).Index(0).String(), hs.Index(i).Index(1).String())
	}
	res := s.Do(r, req.Get("mode").String(), req.Get("tz").String())
	var out bytes.Buffer
	out.ReadFrom(res.Body)

	o := js.Global().Get("Object").New()
	o.Set("status", res.StatusCode)
	headers := js.Global().Get("Array").New()
	for name, values := range res.Header {
		for _, v := range values {
			headers.Call("push", js.ValueOf([]any{name, v}))
		}
	}
	o.Set("headers", headers)
	o.Set("body", bytesToJS(out.Bytes()))
	if method != http.MethodGet && method != http.MethodHead {
		err := s.Save(ctx, func(house []byte) { o.Set("saved", js.Global().Get("niuet").Call("save", bytesToJS(house))) })
		if err != nil {
			return js.Undefined(), err
		}
	}
	return o, nil
}

// promise runs f off the JavaScript event loop, as js.FuncOf requires of
// anything that blocks. The Promise calls its executor before New
// returns, so the executor is released then.
func promise(f func() (js.Value, error)) js.Value {
	executor := js.FuncOf(func(_ js.Value, a []js.Value) any {
		resolve, reject := a[0], a[1]
		go func() {
			v, err := f()
			if err != nil {
				reject.Invoke(js.Global().Get("Error").New(err.Error()))
				return
			}
			resolve.Invoke(v)
		}()
		return nil
	})
	defer executor.Release()
	return js.Global().Get("Promise").New(executor)
}

func bytesFromJS(v js.Value) []byte {
	b := make([]byte, v.Get("length").Int())
	js.CopyBytesToGo(b, v)
	return b
}

func bytesToJS(b []byte) js.Value {
	a := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(a, b)
	return a
}
