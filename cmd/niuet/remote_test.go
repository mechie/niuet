package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mechie/butaca/kit/oauth"

	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/sections"
	"github.com/mechie/niuet/internal/web"
)

// What an assistant does is done by whoever allowed it, through it, and
// it's offered changes only if they allowed those. The protocol and its
// limits are tested in Butaca's kit.
func TestPublicServer(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	h := &house.House{DB: dbtest.Migrated(t)}
	cfg := config{
		MCPAddr: "unix:/x", MCPURL: "https://niuet-mcp.example.ts.net", AppURL: "https://niuet.example.ts.net",
		MCPRedirectURIs: []string{"https://claude.ai/api/mcp/auth_callback"}, AllowedLogins: []string{"alex@example.com"},
	}
	auth, err := signIn(cfg, h, log)
	if err != nil {
		t.Fatal(err)
	}
	app, err := web.New(web.Config{House: h, Photos: &photos.Files{}, OAuth: auth, Sections: sections.All(), AllowedLogins: cfg.AllowedLogins, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	alex, err := h.EnsureUser(t.Context(), "alex@example.com", "Alex")
	if err != nil {
		t.Fatal(err)
	}
	public := publicServer(app, cfg, log).Handler
	call := func(token, body string) (int, string) {
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		// The public side trusts nobody's word for who they are.
		r.Header.Set("Tailscale-User-Login", "alex@example.com")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		public.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if code, body := call("", list); code != http.StatusUnauthorized {
		t.Errorf("without a token: %d %s", code, body)
	}
	for _, path := range []string{"/", "/settings", "/cooking", "/healthz", "/oauth/authorize"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Tailscale-User-Login", "alex@example.com")
		if public.ServeHTTP(w, r); w.Code != http.StatusNotFound {
			t.Errorf("the internet gets %d for %s", w.Code, path)
		}
	}
	for _, write := range []bool{false, true} {
		token, grant, err := auth.NewToken(t.Context(), alex.ID, "Claude", oauth.Forever, write)
		if err != nil {
			t.Fatal(err)
		}
		_, body := call(token, list)
		var got struct {
			Result struct{ Tools []struct{ Name string } }
		}
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		var names []string
		for _, tool := range got.Result.Tools {
			names = append(names, tool.Name)
		}
		if !slices.Contains(names, "search_recipes") || slices.Contains(names, "add_recipe") != write {
			t.Errorf("write %v: %v", write, names)
		}
		_, body = call(token, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"add_recipe","arguments":{"title":"Toast"}}}`)
		if strings.Contains(body, "for Alex") != write || strings.Contains(body, "https://niuet.example.ts.net/cooking/r/1-toast") != write {
			t.Errorf("write %v: %s", write, body)
		}
		acts, err := h.History(t.Context(), 0, 1)
		if err != nil || len(acts) == 1 != write || write && (acts[0].By != house.By{User: alex.ID, Grant: grant}) {
			t.Errorf("write %v: %+v %v", write, acts, err)
		}
	}
}

// Stopping stops every server at once: a slow request on one doesn't
// keep another taking new ones.
func TestServeAllStops(t *testing.T) {
	started, finish := make(chan struct{}), make(chan struct{})
	listen := func(h http.HandlerFunc) listening {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return listening{&http.Server{Handler: h, ReadHeaderTimeout: time.Second}, ln}
	}
	slow := listen(func(http.ResponseWriter, *http.Request) {
		close(started)
		<-finish
	})
	other := listen(func(http.ResponseWriter, *http.Request) {})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan []error, 1)
	go func() { done <- serveAll(ctx, slog.New(slog.DiscardHandler), slow, other) }()
	answered := make(chan error, 1)
	go func() {
		res, err := http.Get("http://" + slow.ln.Addr().String())
		if err == nil {
			err = res.Body.Close()
		}
		answered <- err
	}()
	<-started
	stop()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		c, err := net.Dial("tcp", other.ln.Addr().String())
		if err != nil {
			break
		}
		_ = c.Close()
		if time.Now().After(end) {
			t.Error("the other server still listens")
			break
		}
	}
	close(finish)
	if err := <-answered; err != nil {
		t.Errorf("the request under way: %v", err)
	}
	if errs := <-done; slices.ContainsFunc(errs, func(err error) bool { return err != nil }) {
		t.Errorf("stopping: %v", errs)
	}
}
