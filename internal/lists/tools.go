package lists

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mechie/butaca/kit/mcp"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
)

const instructions = `Lists: shared ones that either person ticks off, such as the shopping.
- "We need eggs" or "add bleach to the market list" is update_lists, everything they mention in one call, then a one-line answer.
- Make a list only when they ask for a new one. If they name one that isn't there, the answer has those there are: ask which they mean unless it's plain.
- Ticking something the kitchen has as out, by the same name, puts it back in the kitchen too: the answer says so, and update_kitchen isn't needed for it. Unticking it puts it out again, unless someone has said otherwise since. Adding it to a list again doesn't, and nothing else on a list changes the kitchen.
- "Remind us at six to take the fish out" is a thing on a list with a reminder: put it on the list that fits best, or on the one they name, and set the reminder in the same call. Chores that come back ("every 3 months") are the same with every and unit. Their phones tell them when it's time.
- "We descaled the kettle, remind us again in three months" is tick, and a reminder for the day it's to do again: it comes back on the list then.`

type tools struct {
	*Store
	c web.Caller
}

// Tools are what an assistant can do with the section.
func Tools(h *house.House, c web.Caller) []mcp.Tool {
	t := &tools{Store: &Store{House: h, Stock: c.Stock}, c: c}
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	list := func(d string, items map[string]any) map[string]any {
		return map[string]any{"type": "array", "items": items, "description": d}
	}
	texts := list("One thing each, as it should read on the list.", map[string]any{"type": "string"})
	on := mcp.Schema(map[string]any{"list": str("Its name."), "items": texts}, "list", "items")
	return []mcp.Tool{
		{
			Name: "get_lists", Title: "Read the lists",
			Description: "Every list with what's still to do on it, or one list in full, with what's ticked. One they have in shop order goes as they walk the shop.",
			InputSchema: mcp.Schema(map[string]any{"list": str("One list, by name.")}),
			Call:        t.get,
		},
		{
			Name: "update_lists", Title: "Update the lists",
			Description: "Add, tick, untick, move and remove items on any lists, set reminders for them, and make lists, all in one step. Everything goes by name. " +
				"What's on a list already isn't added twice.",
			InputSchema: mcp.Schema(map[string]any{
				"create": list("New lists to make first. Only when the user asks for one: a name that isn't there may be another list's.", map[string]any{"type": "string"}),
				"add":    list("", on),
				"tick":   list("Done, or bought.", on),
				"untick": list("To do after all.", on),
				"remind": list("When things that are on a list, or added here, are to do. It takes the place of the reminder they have. Ticked, they're on the list again when it comes.",
					mcp.Schema(map[string]any{
						"list": str("Its name."), "items": texts, "day": str("YYYY-MM-DD, the next."), "time": str("HH:MM. Without one, 09:00."),
						"every": map[string]any{"type": "integer", "description": "For what comes back: after how many units. Leave out for once."},
						"unit":  map[string]any{"type": "string", "enum": units},
						"fixed": map[string]any{"type": "boolean", "description": "It comes back on its days (\"every Monday\"), and not so long after it was last ticked (\"every 3 days\")."},
						"for":   str("Who's told, by name. Leave out for everyone."),
					}, "list", "items", "day")),
				"forget": list("Reminders to take off things that stay on the list.", on),
				"move":   list("", mcp.Schema(map[string]any{"from": str("The list they're on."), "to": str("The list they go to."), "items": texts}, "from", "to", "items")),
				"remove": list("Taken off, not done.", on),
			}),
			Annotations: mcp.Writes(true, true, false),
			Call:        t.update,
		},
	}
}

func (t *tools) get(ctx context.Context, raw json.RawMessage) (string, error) {
	var in struct{ List string }
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	// In one go, or something moved between two lists meanwhile would be on
	// both or neither.
	return house.Read(ctx, t.House, func(tx *sql.Tx) (string, error) { return read(ctx, tx, in.List, t.House.Today) })
}

// read is one list in full, or with no name what's to do on every one.
func read(ctx context.Context, tx *sql.Tx, name string, now func() time.Time) (string, error) {
	if name != "" {
		l, err := known(ctx, tx, name)
		if err != nil {
			return "", explain(err)
		}
		all, err := shown(ctx, tx, l, now)
		if err != nil {
			return "", err
		}
		open, ticked := split(all)
		out := line(l, open) + "\n"
		if len(ticked) > 0 {
			out += "Ticked: " + join(ticked) + "\n"
		}
		return out, nil
	}
	all, err := lists(ctx, tx, inUse)
	if err != nil {
		return "", err
	}
	if len(all) == 0 {
		return "There are no lists in use.", nil
	}
	var b strings.Builder
	for _, l := range all {
		is, err := shown(ctx, tx, l, now)
		if err != nil {
			return "", err
		}
		open, _ := split(is)
		b.WriteString(line(l, open) + "\n")
	}
	return b.String(), nil
}

func line(l List, open []Item) string {
	if len(open) == 0 {
		return l.Name + ": nothing to do"
	}
	return l.Name + ": " + join(open)
}

func join(all []Item) string {
	texts := make([]string, len(all))
	for i, it := range all {
		texts[i] = it.plain()
	}
	return strings.Join(texts, "; ")
}

func (t *tools) update(ctx context.Context, raw json.RawMessage) (string, error) {
	var in Update
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	did, action, err := t.Update(ctx, t.c.By, in)
	if err != nil {
		return "", explain(err)
	}
	if len(did) == 0 {
		return "", errors.New("nothing to change: give create, add, tick, untick, remind, forget, move or remove")
	}
	out := didText(did)
	if action == 0 {
		return "Nothing changed. " + out + ".", nil
	}
	return fmt.Sprintf("%s. For %s. Action %d: undo_action takes it back.", out, t.c.Name, action), nil
}

// didText is what was done, list by list: "Market: added Eggs, Bleach".
func didText(did []Done) string {
	verbs := map[string]string{
		"": "already so", "item.add": "added", "item.tick": "ticked", "item.untick": "back on the list", "item.remove": "removed", "item.remind": "a reminder for", "item.unremind": "no reminder for",
		"list.add": "a new list", "list.unarchive": "out of the archive",
	}
	var out []string
	last := ""
	for i, d := range did {
		if d.When != "" {
			d.Item += " (" + d.When + ")"
		}
		what := verbs[d.Kind]
		if d.Kind == "item.move" {
			what = "moved from " + d.From
		}
		if d.Item == "" && d.Kind == "" {
			what = "there already"
		}
		if d.Item != "" {
			what += " " + d.Item
			if d.Kind == "" {
				what = d.Item + " already so"
			}
		}
		if len(d.Like) > 0 {
			what += " (there's also " + strings.Join(d.Like, " and ") + ")"
		}
		switch {
		case d.List != last:
			out = append(out, d.List+": "+what)
		case d.Item != "" && d.Kind != "" && d.Kind == did[i-1].Kind && d.From == did[i-1].From:
			out[len(out)-1] += ", " + d.Item
		default:
			out[len(out)-1] += "; " + what
		}
		last = d.List
	}
	for _, k := range []struct{ kind, says string }{{"item.tick", "There again in the kitchen"}, {"item.untick", "Out again in the kitchen"}} {
		var things []string
		for _, d := range did {
			if d.Kind == k.kind && d.Thing != "" {
				things = append(things, d.Thing)
			}
		}
		if len(things) > 0 {
			out = append(out, k.says+": "+strings.Join(things, ", "))
		}
	}
	return strings.Join(out, ". ")
}

// explain puts an unknown name in words an assistant can act on.
func explain(err error) error {
	var u *UnknownError
	switch {
	case !errors.As(err, &u):
		return err
	case u.List != "" && len(u.Has) > 0:
		return fmt.Errorf("nothing was changed: %q isn't on %s. Did they mean %s?", u.Name, u.List, strings.Join(u.Has, " or "))
	case u.List != "":
		return fmt.Errorf("nothing was changed: %q isn't on %s", u.Name, u.List)
	case len(u.Has) > 0:
		return fmt.Errorf("there's no list called %q. There's %s. Use one of those if it's plainly the one meant, or put it in create if they asked for a new list", u.Name, strings.Join(u.Has, ", "))
	}
	return fmt.Errorf("there's no list called %q, nor any other in use. Put it in create if they asked for a new list", u.Name)
}
