package notes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/mechie/butaca/kit/mcp"

	"github.com/mechie/niuet/internal/fuzzy"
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
		about = append(about, "last written by "+n.By+" on "+string(fuzzy.DayOf(n.At.In(t.House.Today().Location()))))
	}
	if n.Pinned {
		about = append(about, "pinned")
	}
	if n.Archived {
		about = append(about, "archived")
	}
	return n.Title + "\n" + strings.Join(about, ", ") + "\n" + t.link(n) + "\n\n" + n.Text + t.shots(n.Photos)
}

// shots are links to photos: an assistant can't see one, and the user can.
func (t *tools) shots(ps []Photo) string {
	if len(ps) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nPhotos, for the user to open")
	for _, p := range ps {
		b.WriteString("\n- " + t.c.URL + p.Page())
		if p.Caption != "" {
			b.WriteString(": " + p.Caption)
		}
	}
	return b.String()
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
	var was Content
	onto := func(d *Details, c *Content) {
		was = *c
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
	var n Note
	var action int64
	var err error
	if in.Note == 0 {
		var d Details
		var c Content
		onto(&d, &c)
		verb = "Saved"
		n, action, err = t.addNote(ctx, t.c.By, d, c, !in.Again)
	} else {
		if in.Version == 0 && (in.Title != nil || in.Text != nil) {
			return "", errors.New("say which version you're changing: read the note with search_notes first")
		}
		n, action, err = t.editNote(ctx, t.c.By, in.Note, in.Version, !in.Again, onto)
	}
	if like := (*TitleError)(nil); errors.As(err, &like) {
		where := ""
		if like.Note.Archived {
			where = ", in the archive"
		}
		return "", fmt.Errorf("not saved: there's note %d, %s%s. Change that one, or send again: true if they want another", like.Note.ID, like.Note.Title, where)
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
	// The version is what a later change to the text goes by, so it's said
	// only to who has seen that text: pinning needs none.
	// New text is only written over what was read; sending the same as is
	// there shows it's been seen too.
	seen := in.Note == 0 || in.Version == n.Number || n.Content != was
	if !seen && in.Text != nil {
		c, err := Content{n.Title, *in.Text}.clean()
		seen = err == nil && c == n.Content
	}
	var about []string
	if seen {
		about = append(about, fmt.Sprintf("version %d", n.Number))
	}
	if n.Pinned {
		about = append(about, "pinned")
	}
	if n.Archived {
		about = append(about, "archived")
	}
	out := fmt.Sprintf("%s note %d, %s, for %s", verb, n.ID, n.Title, t.c.Name)
	if len(about) > 0 {
		out += ": " + strings.Join(about, ", ")
	}
	out += "."
	if !seen && in.Version != 0 {
		out += " Someone has changed its text since the version you read: read it again before you change that."
	}
	return fmt.Sprintf("%s\n%s\nAction %d: undo_action takes it back.", out, t.link(n), action), nil
}
