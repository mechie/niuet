package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mechie/butaca/kit/oauth"

	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/house"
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
	app, err := web.New(web.Config{House: h, OAuth: auth, Sections: sections(), AllowedLogins: cfg.AllowedLogins, Log: log})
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
