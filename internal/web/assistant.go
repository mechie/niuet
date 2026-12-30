package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/mechie/butaca/kit/mcp"
	"github.com/ncruces/go-sqlite3"

	"github.com/mechie/niuet/internal/house"
)

// A Caller is who an assistant's tools act for.
type Caller struct {
	By   house.By // the person, and the connection
	Name string   // the person's
	// URL is the app's address, for the links an answer gives:
	// https://niuet.example.ts.net.
	URL   string
	Stock Stock // the app's, filled in by Assistant
}

// Assistant is the MCP server an assistant talks to: every section's
// tools, acting for c, and the one that undoes what they did. Without
// write it has only those that read.
func (a *App) Assistant(c Caller, write bool) *mcp.Server {
	c.Stock = a.stock
	s := &mcp.Server{Name: "niuet", Title: "Niuet", Version: a.Version, Log: a.Log}
	about := []string{
		"Niuet is a household's shared app. Everyone in it, and their assistants, see and change the same things. " +
			"This connection is " + c.Name + "'s: \"I\" and \"me\" are " + c.Name + ".",
	}
	if write {
		about = append(about, "Change things only when asked to. Each change is one step, which its answer names with an action number: undo_action takes it back. "+
			"When a tool can't tell what's meant it says what's close: ask, rather than guess.")
	} else {
		about = append(about, "This connection can only read: it has none of the tools below that change things. To change something, "+c.Name+" can connect again and allow it.")
	}
	for _, sec := range a.Sections {
		if sec.Instructions != "" {
			about = append(about, sec.Instructions)
		}
		if sec.Tools != nil {
			s.Tools = append(s.Tools, sec.Tools(a.House, c)...)
		}
	}
	s.Instructions = strings.Join(about, "\n\n")
	s.Tools = append(s.Tools, a.undoTool(c))
	if !write {
		var read []mcp.Tool
		for _, t := range s.Tools {
			if t.Annotations == nil {
				read = append(read, t)
			}
		}
		s.Tools = read
	}
	for i, t := range s.Tools {
		s.Tools[i].Call = func(ctx context.Context, args json.RawMessage) (string, error) {
			out, err := t.Call(ctx, args)
			if broken := (*sqlite3.Error)(nil); errors.As(err, &broken) {
				a.Log.Error("assistant's tool", "tool", t.Name, "err", err)
				return "", errors.New("something broke in Niuet, and nothing was changed. Its log says what")
			}
			return out, a.Explain(err)
		}
	}
	return s
}

// Explain puts a refusal in words, in English, that an assistant or
// whoever is at the server can act on.
func (a *App) Explain(err error) error {
	var v *house.ValidationError
	switch {
	case errors.As(err, &v):
		msg := a.English().T(v.Msg, v.Args...)
		if v.Field != "" {
			msg += " (" + v.Field + ")"
		}
		return errors.New(msg)
	case errors.Is(err, house.ErrNotFound):
		return errors.New("there's no such thing: it may have been deleted")
	case errors.Is(err, house.ErrChanged):
		return errors.New("refused: it has changed since. Read it again first")
	case errors.Is(err, house.ErrUndone):
		return errors.New("that was already undone")
	case errors.Is(err, house.ErrForgotten):
		return errors.New("that was too long ago to undo: the details that takes are no longer kept")
	}
	return err
}

// Saved is a tool's answer once its change is saved: say's, which reads
// back what to say even if the call is cancelled by now, or the action's
// number alone if it can't. An error would have the change made again.
func Saved(ctx context.Context, action int64, say func(context.Context) (string, error)) string {
	out, err := say(context.WithoutCancel(ctx))
	if err != nil {
		slog.Error("reading back an assistant's change", "action", action, "err", err)
		return fmt.Sprintf("Saved, but it couldn't be read back to say more. Action %d: undo_action takes it back.", action)
	}
	return out
}

func (a *App) undoTool(c Caller) mcp.Tool {
	return mcp.Tool{
		Name: "undo_action", Title: "Undo a change",
		Description: "Undo one change made through this connection, by the action number its answer gave. " +
			"It's undone whole, or refused if something it touched has changed since, or if it was too long ago. Undoing the undo brings the change back.",
		InputSchema: mcp.Schema(map[string]any{"action": map[string]any{"type": "integer"}}, "action"),
		Annotations: mcp.Writes(true, false, false),
		Call: func(ctx context.Context, raw json.RawMessage) (string, error) {
			var in struct{ Action int64 }
			if err := mcp.DecodeArgs(raw, &in); err != nil {
				return "", err
			}
			id, err := a.House.Undo(ctx, c.By, in.Action)
			if err != nil {
				return "", err
			}
			return Saved(ctx, id, func(ctx context.Context) (string, error) {
				act, err := a.House.Action(ctx, id)
				return fmt.Sprintf("%s. Action %d.", a.describe(a.English(), act.Kind, act.Subject), id), err
			}), nil
		},
	}
}
