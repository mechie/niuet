package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/mechie/butaca/kit/mcp"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/web"
)

func TestAssistant(t *testing.T) {
	t.Parallel()
	c := newShelves(t)
	c.Get("/settings").OK(200) // Alex is the first there
	if _, err := c.House.DB.Exec(`INSERT INTO oauth_grants (id, user_id, name, token_tail, scope, resource, created_at, expires_at) VALUES
		(1, 1, 'Laptop', 'abcd', 's', 'r', '2026-01-01T00:00:00Z', '9999-12-31T23:59:59Z'),
		(2, 1, 'Phone', 'abcd', 's', 'r', '2026-01-01T00:00:00Z', '9999-12-31T23:59:59Z')`); err != nil {
		t.Fatal(err)
	}

	section := shelves()
	section.Instructions = "Shelves hold jars."
	section.Tools = func(h *house.House, caller web.Caller) []mcp.Tool {
		fails := func(err error) func(context.Context, json.RawMessage) (string, error) {
			return func(context.Context, json.RawMessage) (string, error) { return "", err }
		}
		return []mcp.Tool{
			{Name: "look", Call: func(context.Context, json.RawMessage) (string, error) { return "at " + caller.URL, nil }},
			{Name: "add_shelf", Annotations: mcp.Writes(false, false, false), Call: func(ctx context.Context, _ json.RawMessage) (string, error) {
				_, err := h.Do(ctx, caller.By, "shelf.add", "Oils", func(a *house.Act) error {
					_, err := a.Exec(`INSERT INTO shelves (name) VALUES ('Oils')`)
					return err
				})
				return "done", err
			}},
			{Name: "taken", Call: fails(&house.ValidationError{Field: "name", Msg: "store.taken", Args: []any{"Oils"}})},
			{Name: "bare", Call: fails(&house.ValidationError{Msg: "error.choice"})},
			{Name: "gone", Call: fails(house.ErrNotFound)},
			{Name: "changed", Call: fails(house.ErrChanged)},
			{Name: "undone", Call: fails(house.ErrUndone)},
			{Name: "forgotten", Call: fails(house.ErrForgotten)},
			{Name: "other", Call: fails(errors.New("say more"))},
			{Name: "broken", Call: func(ctx context.Context, _ json.RawMessage) (string, error) {
				_, err := h.DB.ExecContext(ctx, `DELETE FROM secrets`)
				return "", err
			}},
		}
	}
	var log bytes.Buffer
	app, err := web.New(web.Config{Photos: &photos.Files{}, House: c.House, Sections: []web.Section{section, {Name: "empty"}}, Log: slog.New(slog.NewTextHandler(&log, nil)), Version: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	caller := web.Caller{By: house.By{User: 1, Grant: 1}, Name: "Alex", URL: "https://niuet.example.ts.net"}
	s := app.Assistant(caller, true)
	if s.Version != "v1" || !strings.Contains(s.Instructions, "This connection is Alex's") || !strings.Contains(s.Instructions, "undo_action") || !strings.HasSuffix(s.Instructions, "\n\nShelves hold jars.") {
		t.Errorf("%+v", s)
	}

	call := func(s *mcp.Server, name, args string) string {
		t.Helper()
		i := slices.IndexFunc(s.Tools, func(t mcp.Tool) bool { return t.Name == name })
		if i < 0 {
			t.Fatalf("no tool %s", name)
		}
		out, err := s.Tools[i].Call(t.Context(), json.RawMessage(args))
		if err != nil {
			return "error: " + err.Error()
		}
		return out
	}
	for _, tc := range [][3]string{
		{"look", `{}`, "at https://niuet.example.ts.net"},
		{"taken", `{}`, "error: Oils is taken (name)"},
		{"bare", `{}`, "error: Pick one of the options."},
		{"gone", `{}`, "error: there's no such thing: it may have been deleted"},
		{"changed", `{}`, "error: refused: it has changed since. Read it again first"},
		{"undone", `{}`, "error: that was already undone"},
		{"forgotten", `{}`, "error: that was too long ago to undo: the details that takes are no longer kept"},
		{"other", `{}`, "error: say more"},
		{"broken", `{}`, "error: something broke in Niuet, and nothing was changed. Its log says what"},
		{"add_shelf", `{}`, "done"},
		{"undo_action", `{"action": 1}`, "Undone: Added Oils. Action 2."},
		{"undo_action", `{"action": 1}`, "error: that was already undone"},
		{"undo_action", `{"action": 2}`, "Brought back: Added Oils. Action 3."},
		{"undo_action", `{"action": 9}`, "error: there's no such thing: it may have been deleted"},
	} {
		if got := call(s, tc[0], tc[1]); got != tc[2] {
			t.Errorf("%s %s: %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
	if got := log.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "tool=broken") || !strings.Contains(got, "no such table") {
		t.Errorf("logged %q", got)
	}
	if got := call(s, "undo_action", `{"id": 1}`); !strings.HasPrefix(got, "error: invalid arguments") {
		t.Error(got)
	}
	// Another connection's changes aren't this one's to undo.
	other := caller
	other.By.Grant = 2
	if got := call(app.Assistant(other, true), "undo_action", `{"action": 3}`); !strings.HasPrefix(got, "error: there's no such thing") {
		t.Error(got)
	}

	read := app.Assistant(caller, false)
	names := make([]string, len(read.Tools))
	for i, tool := range read.Tools {
		names[i] = tool.Name
	}
	if !slices.Contains(names, "look") || slices.Contains(names, "add_shelf") || slices.Contains(names, "undo_action") || !strings.Contains(read.Instructions, "can only read") {
		t.Errorf("without writing: %q\n%s", names, read.Instructions)
	}

	// It speaks the protocol.
	var out bytes.Buffer
	if err := s.Serve(t.Context(), strings.NewReader(`{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}`+"\n"), &out); err != nil || !strings.Contains(out.String(), `"undo_action"`) {
		t.Errorf("%v: %s", err, &out)
	}
}

// A change that's saved is never answered with an error.
func TestSaved(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := web.Saved(ctx, 7, func(ctx context.Context) (string, error) { return "Added", ctx.Err() }); got != "Added" {
		t.Errorf("cancelled since: %q", got)
	}
	if got := web.Saved(ctx, 7, func(context.Context) (string, error) { return "x", errors.New("locked") }); !strings.HasPrefix(got, "Saved, ") || !strings.HasSuffix(got, " Action 7: undo_action takes it back.") {
		t.Errorf("unread: %q", got)
	}
}
