package notes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mechie/butaca/kit/mcp"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/words"
)

const instructions = `Notes: what the household wants to remember that isn't about food or a list to tick off: the paint in the hallway, how often to water the fern, plans for a trip.
- Look for a note about the subject with search_notes before you save a new one, and add to it if there is.
- How this house cooks goes in update_kitchen's house notes instead, and a comment on a recipe in add_note.`

type tools struct {
	*Store
	c web.Caller
}

// Tools are what an assistant can do with the section.
func Tools(h *house.House, c web.Caller) []mcp.Tool {
	t := &tools{Store: &Store{House: h}, c: c}
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	num := func(d string) map[string]any { return map[string]any{"type": "integer", "description": d} }
	yes := func(d string) map[string]any { return map[string]any{"type": "boolean", "description": d} }
	return []mcp.Tool{
		{
			Name: "search_notes", Title: "Search the notes",
			Description: "Find the household's notes by words, or read one in full. One that's the only match comes in full. With nothing given, every note but the archived ones, a line each.",
			InputSchema: mcp.Schema(map[string]any{
				"text":     str("Words in it."),
				"note":     num("The number of the one to read."),
				"archived": yes("true: look in the archive instead. Only when the user asks for it."),
			}),
			Call: t.search,
		},
		{
			Name: "save_note", Title: "Save a note",
			Description: "Write a new note, or change one: its text, whether it's pinned, whether it's archived. Give only what changes. A change to the text keeps the version before.",
			InputSchema: mcp.Schema(map[string]any{
				"note":     num("The number of the one to change. A new note, if not given."),
				"version":  num("The version you read and are changing. Needed for a change to the title or text; refused if someone has saved another since."),
				"title":    str("A few words."),
				"text":     str("The whole text: it replaces what was there. Plain paragraphs, \"- \" or \"1. \" lists, **bold**, *italics* and links; no headings or tables."),
				"pinned":   yes("Pinned notes come first."),
				"archived": yes("Out of the way, but kept."),
				"again":    yes("Save it though there's a note with this title, once the user says so."),
			}),
			Annotations: mcp.Writes(false, true, false),
			Call:        t.save,
		},
	}
}

func (t *tools) search(ctx context.Context, raw json.RawMessage) (string, error) {
	var in struct {
		Text     string
		Note     int64
		Archived bool
	}
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	if in.Note != 0 {
		n, err := t.Note(ctx, in.Note, 0)
		if err != nil {
			return "", err
		}
		return t.full(n), nil
	}
	found, err := t.Find(ctx, in.Text, in.Archived)
	if err != nil {
		return "", err
	}
	switch {
	case len(found) == 0 && in.Archived:
		return "No archived notes match.", nil
	case len(found) == 0:
		archived, err := t.Find(ctx, in.Text, true)
		if err != nil {
			return "", err
		}
		if len(archived) > 0 {
			return fmt.Sprintf("No notes match, but for %d in the archive.", len(archived)), nil
		}
		return "No notes match.", nil
	case len(found) == 1 && in.Text != "":
		return t.full(found[0]), nil
	}
	var b strings.Builder
	for _, n := range found {
		fmt.Fprintf(&b, "Note %d: %s", n.ID, n.Title)
		if n.Pinned {
			b.WriteString(" (pinned)")
		}
		if text := excerpt(n.Text, 100); text != "" {
			b.WriteString(" | " + words.Line(text))
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// full is all of a note, with the version to change it from.
func (t *tools) full(n Note) string {
	about := []string{fmt.Sprintf("Note %d, version %d", n.ID, n.Number)}
	if n.By != "" {
		about = append(about, "last written by "+n.By+" on "+n.At.Format("2006-01-02"))
	}
	if n.Pinned {
		about = append(about, "pinned")
	}
	if n.Archived {
		about = append(about, "archived")
	}
	return n.Title + "\n" + strings.Join(about, ", ") + "\n" + t.link(n) + "\n\n" + n.Text
}

func (t *tools) link(n Note) string { return t.c.URL + noteURL(n.ID) }

func (t *tools) save(ctx context.Context, raw json.RawMessage) (string, error) {
	var in struct {
		Note             int64
		Version          int
		Title, Text      *string
		Pinned, Archived *bool
		Again            bool
	}
	if err := mcp.DecodeArgs(raw, &in); err != nil {
		return "", err
	}
	onto := func(d *Details, c *Content) {
		if in.Title != nil {
			c.Title = *in.Title
		}
		if in.Text != nil {
			c.Text = *in.Text
		}
		if in.Pinned != nil {
			d.Pinned = *in.Pinned
		}
		if in.Archived != nil {
			d.Archived = *in.Archived
		}
	}
	verb := "Changed"
	var action int64
	var err error
	if in.Note == 0 {
		var d Details
		var c Content
		onto(&d, &c)
		if !in.Again {
			if err := t.unlike(ctx, c.Title); err != nil {
				return "", err
			}
		}
		verb = "Saved"
		in.Note, action, err = t.Add(ctx, t.c.By, d, c)
	} else {
		if in.Version == 0 && (in.Title != nil || in.Text != nil) {
			return "", errors.New("say which version you're changing: read the note with search_notes first")
		}
		action, err = t.Edit(ctx, t.c.By, in.Note, in.Version, onto)
	}
	if errors.Is(err, house.ErrChanged) {
		return "", errors.New("refused: someone has changed the note since. Read it again with search_notes, and make the change on that")
	}
	if err != nil {
		return "", err
	}
	if action == 0 {
		return "Nothing changed: it was already so.", nil
	}
	return web.Saved(ctx, action, func(ctx context.Context) (string, error) {
		n, err := t.Note(ctx, in.Note, 0)
		if err != nil {
			return "", err
		}
		out := fmt.Sprintf("%s note %d, %s, for %s: version %d", verb, n.ID, n.Title, t.c.Name, n.Number)
		if n.Pinned {
			out += ", pinned"
		}
		if n.Archived {
			out += ", archived"
		}
		return fmt.Sprintf("%s.\n%s\nAction %d: undo_action takes it back.", out, t.link(n), action), nil
	}), nil
}

// unlike refuses a title that a note has.
func (t *tools) unlike(ctx context.Context, title string) error {
	if words.Fold(title) == "" {
		return nil
	}
	for _, archived := range []bool{false, true} {
		all, err := t.Find(ctx, "", archived)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(all, func(n Note) bool { return words.Fold(n.Title) == words.Fold(title) }); i >= 0 {
			where := ""
			if archived {
				where = ", in the archive"
			}
			return fmt.Errorf("not saved: there's note %d, %s%s. Change that one, or send again: true if they want another", all[i].ID, all[i].Title, where)
		}
	}
	return nil
}
