// Package notes is the shared notes, each with its earlier versions.
package notes

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mechie/butaca/kit/markdown"
	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/words"
)

// A Store reads and changes the section's data.
type Store struct{ House *house.House }

// Colours are the papers a note can be on; "" is the plain one.
var Colours = []string{"", "teal", "straw"}

// Details are what's said about a note rather than in it: changing them
// makes no version.
type Details struct {
	Colour           string
	Pinned, Archived bool
}

// Content is what a note says, in Markdown.
type Content struct{ Title, Text string }

// A Version is a note's content at one point.
type Version struct {
	Number int
	Content
	By string // who wrote it; "": the app itself
	At time.Time
}

// A Note is a note as one of its versions has it.
type Note struct {
	ID int64
	Details
	Version
	Current int     // the number of its newest version
	Photos  []Photo // oldest first
}

const noteQuery = `SELECT n.id, n.colour, n.pinned, n.archived, v.number, v.title, v.text, coalesce(u.display_name, ''), v.created_at,
		(SELECT max(number) FROM notes_versions WHERE note_id = n.id)
	FROM notes_notes n JOIN notes_versions v ON v.note_id = n.id LEFT JOIN users u ON u.id = v.author_id `

func load(ctx context.Context, q db.Querier, where string, args ...any) ([]Note, error) {
	return db.Collect(ctx, q, func(r *sql.Rows, n *Note) error {
		var at string
		if err := r.Scan(&n.ID, &n.Colour, &n.Pinned, &n.Archived, &n.Number, &n.Title, &n.Text, &n.By, &at, &n.Current); err != nil {
			return err
		}
		n.At, _ = time.Parse(time.RFC3339, at) // db.Time wrote it
		return nil
	}, noteQuery+where, args...)
}

const newest = `v.number = (SELECT max(number) FROM notes_versions WHERE note_id = n.id) `

// has reports whether a note has the words of text, or ones starting like
// them; or text itself, if it has none (an emoji).
func (n Note) has(text string) bool {
	if text = strings.TrimSpace(text); text != "" && len(words.Of(text)) == 0 {
		return strings.Contains(n.Title+"\n"+n.Text, text)
	}
	return words.Typed(text, words.Of(n.Title, n.Text))
}

// Find returns the notes with these words, or that have words starting
// like them: the archived ones, or the others. Pinned ones come first,
// then the last written.
func (s *Store) Find(ctx context.Context, text string, archived bool) ([]Note, error) {
	all, err := s.shown(ctx, `WHERE n.archived = ? AND `+newest+`ORDER BY n.pinned DESC, v.created_at DESC, v.id DESC`, archived)
	return slices.DeleteFunc(all, func(n Note) bool { return !n.has(text) }), err
}

// shown is load with the notes' photos.
func (s *Store) shown(ctx context.Context, where string, args ...any) ([]Note, error) {
	var ps []Photo
	all, err := house.Read(ctx, s.House, func(tx *sql.Tx) (all []Note, err error) {
		if ps, err = pictures(ctx, tx, `true`); err != nil {
			return nil, err
		}
		return load(ctx, tx, where, args...)
	})
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if i := slices.IndexFunc(all, func(n Note) bool { return n.ID == p.Note }); i >= 0 {
			all[i].Photos = append(all[i].Photos, p)
		}
	}
	return all, nil
}

// Note returns a note as version has it (0: the newest).
func (s *Store) Note(ctx context.Context, id int64, version int) (Note, error) {
	return house.Read(ctx, s.House, func(tx *sql.Tx) (Note, error) {
		n, err := note(ctx, tx, id, version)
		if err != nil {
			return Note{}, err
		}
		n.Photos, err = pictures(ctx, tx, `p.note_id = ?`, id)
		return n, err
	})
}

func note(ctx context.Context, q db.Querier, id int64, version int) (Note, error) {
	found, err := load(ctx, q, `WHERE n.id = ?1 AND (?2 = 0 OR v.number <= ?2) ORDER BY v.number DESC LIMIT 1`, id, version)
	if err == nil && (len(found) == 0 || version != 0 && found[0].Number != version) {
		err = house.ErrNotFound
	}
	if err != nil {
		return Note{}, err
	}
	return found[0], nil
}

// Versions returns every version of a note, the newest first.
func (s *Store) Versions(ctx context.Context, id int64) ([]Note, error) {
	all, err := load(ctx, s.House.DB, `WHERE n.id = ? ORDER BY v.number DESC`, id)
	if err == nil && len(all) == 0 {
		err = house.ErrNotFound
	}
	return all, err
}

// longestTitle is how much of a note with no title stands in for one.
const longestTitle = 60

// clean is c tidied up. A note needs no title of its own: its first line
// does, or how it starts, as plain text. A list keeps the item that does,
// and a line with links stays too, for where they lead.
func (c Content) clean() (Content, error) {
	c.Title, c.Text = words.Line(c.Title), words.Text(c.Text)
	if c.Title != "" {
		return c, nil
	}
	if c.Text == "" {
		return c, house.Invalid("text", "notes.error.empty")
	}
	first, rest, _ := strings.Cut(c.Text, "\n")
	c.Title = words.Line(first)
	shown := string(markdown.Render(c.Title))
	stays := strings.Contains(shown, "<li>") || strings.Contains(shown, "<a ")
	if plain := words.Line(plain(shown)); plain != "" {
		c.Title = plain
	}
	if utf8.RuneCountInString(c.Title) <= longestTitle {
		if !stays {
			c.Text = words.Text(rest)
		}
		return c, nil
	}
	c.Title = string([]rune(c.Title)[:longestTitle])
	if i := strings.LastIndex(c.Title, " "); i > 0 {
		c.Title = c.Title[:i]
	}
	c.Title += "…"
	return c, nil
}

func (d Details) check() error {
	if !slices.Contains(Colours, d.Colour) {
		return house.Invalid("colour", "error.choice")
	}
	return nil
}

// A TitleError is why a note is refused: this one has its title.
type TitleError struct{ Note Note }

func (e *TitleError) Error() string { return e.Note.Title + ": there's a note with that title" }

// Add writes a new note.
func (s *Store) Add(ctx context.Context, by house.By, d Details, c Content) (id, action int64, err error) {
	n, action, err := s.addNote(ctx, by, d, c, false)
	return n.ID, action, err
}

// unlike refuses a title with a TitleError when a note other than id has
// it, in the archive or not.
func unlike(ctx context.Context, q db.Querier, id int64, title string) error {
	all, err := load(ctx, q, `WHERE n.id <> ? AND `+newest+`ORDER BY n.archived, n.id`, id)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(all, func(n Note) bool { return words.Key(n.Title) == words.Key(title) }); i >= 0 {
		return &TitleError{all[i]}
	}
	return nil
}

// addNote returns the note as it was saved. With alone, no other may have its
// title.
func (s *Store) addNote(ctx context.Context, by house.By, d Details, c Content, alone bool) (n Note, action int64, err error) {
	action, err = s.House.Do(ctx, by, "note.add", "", func(a *house.Act) error {
		c, err := c.clean()
		if err != nil {
			return err
		}
		if err := d.check(); err != nil {
			return err
		}
		if alone {
			if err := unlike(ctx, a, 0, c.Title); err != nil {
				return err
			}
		}
		a.Subject = c.Title
		var id int64
		if err := a.QueryRowContext(ctx, `INSERT INTO notes_notes (colour, pinned, archived) VALUES (?, ?, ?) RETURNING id`, d.Colour, d.Pinned, d.Archived).Scan(&id); err != nil {
			return err
		}
		if err := write(ctx, a, id, c); err != nil {
			return err
		}
		n, err = note(ctx, a, id, 0)
		return err
	})
	if err != nil {
		return Note{}, 0, err
	}
	return n, action, nil
}

// write saves a version of a note, after those it has.
func write(ctx context.Context, a *house.Act, id int64, c Content) error {
	number, err := a.Next(ctx, "notes_versions", "note_id", id)
	if err != nil {
		return err
	}
	_, err = a.ExecContext(ctx, `INSERT INTO notes_versions (note_id, number, previous_id, title, text, author_id, created_at)
		VALUES (?1, ?2, (SELECT id FROM notes_versions WHERE note_id = ?1 ORDER BY number DESC LIMIT 1), ?3, ?4, nullif(?5, 0), ?6)`,
		id, number, c.Title, c.Text, a.By.User, db.Time(a.At))
	return err
}

// Edit changes a note: change alters what it's given in place. A change
// to what the note says makes a new version; base is the one it started
// from, and if someone has saved another since, Edit is refused with
// house.ErrChanged, unless it says the same as that one (a save sent
// twice) or as base, and so changes only details. That takes no base (0).
func (s *Store) Edit(ctx context.Context, by house.By, id int64, base int, change func(*Details, *Content)) (int64, error) {
	_, action, err := s.editNote(ctx, by, id, base, false, change)
	return action, err
}

// editNote is Edit, and returns the note as it left it. With alone, it can't
// take another's title.
func (s *Store) editNote(ctx context.Context, by house.By, id int64, base int, alone bool, change func(*Details, *Content)) (now Note, action int64, err error) {
	action, err = s.House.Do(ctx, by, "note.edit", "", func(a *house.Act) error {
		n, err := note(ctx, a, id, 0)
		if err != nil {
			return err
		}
		d, c := n.Details, n.Content
		change(&d, &c)
		if c, err = c.clean(); err != nil {
			return err
		}
		if err := d.check(); err != nil {
			return err
		}
		if base != 0 && base != n.Current && c != n.Content {
			from, err := note(ctx, a, id, base)
			if err != nil && !errors.Is(err, house.ErrNotFound) {
				return err
			}
			if err != nil || c != from.Content {
				return house.ErrChanged
			}
			c = n.Content
		}
		if alone && words.Key(c.Title) != words.Key(n.Title) {
			if err := unlike(ctx, a, id, c.Title); err != nil {
				return err
			}
		}
		a.Subject = c.Title
		if d != n.Details {
			if _, err := a.ExecContext(ctx, `UPDATE notes_notes SET colour = ?, pinned = ?, archived = ? WHERE id = ?`, d.Colour, d.Pinned, d.Archived, id); err != nil {
				return err
			}
		}
		if c != n.Content {
			if base == 0 {
				return house.ErrChanged
			}
			if err := write(ctx, a, id, c); err != nil {
				return err
			}
		}
		if now, err = note(ctx, a, id, 0); err != nil || c != n.Content {
			return err
		}
		switch {
		case d.Archived && !n.Archived:
			a.Kind = "note.archive"
		case !d.Archived && n.Archived:
			a.Kind = "note.unarchive"
		case d.Pinned && !n.Pinned:
			a.Kind = "note.pin"
		case !d.Pinned && n.Pinned:
			a.Kind = "note.unpin"
		}
		return nil
	})
	return now, action, err
}

// Restore makes an earlier version the current one again, as a new copy
// of it. One it's the same as already changes nothing.
func (s *Store) Restore(ctx context.Context, by house.By, id int64, version int) (int64, error) {
	return s.House.Do(ctx, by, "note.restore", "", func(a *house.Act) error {
		n, err := note(ctx, a, id, version)
		if err != nil {
			return err
		}
		now, err := note(ctx, a, id, 0)
		if err != nil {
			return err
		}
		a.Subject = n.Title
		if n.Content == now.Content {
			return nil
		}
		return write(ctx, a, id, n.Content)
	})
}

// Delete deletes a note and its versions, for good but for an undo.
func (s *Store) Delete(ctx context.Context, by house.By, id int64) (int64, error) {
	return s.House.Do(ctx, by, "note.delete", "", func(a *house.Act) error {
		n, err := note(ctx, a, id, 0)
		if err != nil {
			return err
		}
		a.Subject = n.Title
		if _, err := a.ExecContext(ctx, `DELETE FROM notes_photos WHERE note_id = ?`, id); err != nil {
			return err
		}
		// Each version points at the one before.
		for number := n.Current; number > 0; number-- {
			if _, err := a.ExecContext(ctx, `DELETE FROM notes_versions WHERE note_id = ? AND number = ?`, id, number); err != nil {
				return err
			}
		}
		_, err = a.ExecContext(ctx, `DELETE FROM notes_notes WHERE id = ?`, id)
		return err
	})
}
