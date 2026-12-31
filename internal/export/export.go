// Package export writes everything the household has into one zip that
// needs no app to read: Markdown for people, JSON for programs, and the
// photos.
package export

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/words"
)

// A Section writes its data for people to read, a file at a time: a path
// ("recipes/4-stew.md") and its text. It reads with house.Read, so that
// all of them write the same moment.
type Section func(ctx context.Context, h *house.House, file func(name, text string) error) error

const readme = `# Everything in Niuet

- The Markdown files are for reading, with any text editor.
- ` + "`photos/`" + ` has the photos. A small copy of each, for lists, ends in ` + "`-t.jpg`" + `.
- ` + "`niuet.json`" + ` has all of it, for a program: "people", "tables" (every row
  of each, as Niuet keeps them: see
  https://github.com/mechie/niuet/blob/main/docs/schema.md) and "history"
  (who did what, the first thing first).
`

// Name is what to call an export made at t.
func Name(t time.Time) string { return "niuet-" + t.Format("20060102") + ".zip" }

// Write writes the export, all of it as it is at one moment. version is the
// app's.
func Write(ctx context.Context, w io.Writer, h *house.House, files *photos.Files, sections []Section, version string) error {
	z, now := zip.NewWriter(w), h.Today()
	create := func(name string, method uint16) (io.Writer, error) {
		return z.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: now})
	}
	file := func(name, text string) error {
		f, err := create(name, zip.Deflate)
		if err == nil {
			_, err = io.WriteString(f, text)
		}
		return err
	}
	if err := file("README.md", readme); err != nil {
		return err
	}
	var shown []photos.File
	if err := house.Still(ctx, h, func(h *house.House) error {
		for _, s := range sections {
			if err := s(ctx, h, file); err != nil {
				return err
			}
		}
		f, err := create("niuet.json", zip.Deflate)
		if err == nil {
			shown, err = data(ctx, f, h, version, now)
		}
		return err
	}); err != nil {
		return err
	}
	if err := pictures(ctx, create, files, shown); err != nil {
		return err
	}
	return z.Close()
}

// data writes the database, but for what is the server's own: logins,
// assistants' connections and the log of every row, which snapshots keep.
// It returns the photos that something in it has.
func data(ctx context.Context, w io.Writer, h *house.House, version string, now time.Time) ([]photos.File, error) {
	head, err := json.Marshal(map[string]string{"app": "niuet", "version": version, "exported": db.Time(now)})
	if err != nil {
		return nil, err
	}
	return house.Read(ctx, h, func(tx *sql.Tx) ([]photos.File, error) {
		out := &printer{w: w}
		out.print(string(head[:len(head)-1]))
		rows := func(name, query string) {
			out.print(fmt.Sprintf(",\n%q: ", name))
			out.rows(ctx, tx, query)
		}
		rows("people", `SELECT json_object('id', id, 'name', display_name) FROM users ORDER BY id`)
		rows("history", `SELECT json_object('id', id, 'user_id', user_id, 'kind', kind, 'subject', subject, 'at', at, 'undoes', undoes, 'undone_by', undone_by) FROM actions ORDER BY id`)
		out.print(",\n\"tables\": {")
		for i, t := range db.Audited() {
			if i > 0 {
				out.print(",")
			}
			cols, err := db.Columns(ctx, tx, t)
			if err != nil {
				return nil, err
			}
			out.print(fmt.Sprintf("\n%q: ", t))
			out.rows(ctx, tx, `SELECT `+db.RowJSON("t", cols)+` FROM `+db.QuoteIdent(t)+` t ORDER BY id`)
		}
		out.print("}}\n")
		if out.err != nil {
			return nil, out.err
		}
		return photos.Shown(ctx, tx)
	})
}

// printer keeps the first error and writes nothing after it.
type printer struct {
	w   io.Writer
	err error
}

func (p *printer) print(s string) {
	if p.err == nil {
		_, p.err = io.WriteString(p.w, s)
	}
}

// rows writes a list of the objects a query makes, one on each line.
func (p *printer) rows(ctx context.Context, q db.Querier, query string) {
	if p.err != nil {
		return
	}
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		p.err = err
		return
	}
	defer rows.Close()
	sep := "[\n"
	for p.err == nil && rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			p.err = err
			return
		}
		p.print(sep + row)
		sep = ",\n"
	}
	if sep == "[\n" {
		p.print("[")
	}
	p.print("]")
	if p.err == nil {
		p.err = rows.Err()
	}
}

// pictures writes the files of the photos shown. Those taken away are left
// out, though the folder has them for an undo.
func pictures(ctx context.Context, create func(string, uint16) (io.Writer, error), files *photos.Files, shown []photos.File) error {
	written := map[string]bool{}
	for _, f := range shown {
		if written[f.Name] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		written[f.Name] = true
		for _, name := range f.Files() {
			if err := picture(create, files, name); err != nil {
				return err
			}
		}
	}
	return nil
}

func picture(create func(string, uint16) (io.Writer, error), files *photos.Files, name string) error {
	in, err := files.Open(name)
	if errors.Is(err, os.ErrNotExist) { // the rest is worth having without it
		return nil
	}
	if err != nil {
		return err
	}
	if is, err := in.Stat(); err != nil || is.Size() == 0 { // cut short, it's as good as gone
		return errors.Join(err, in.Close())
	}
	out, err := create(path.Join("photos", name), zip.Store) // a JPEG gets no smaller
	if err == nil {
		_, err = io.Copy(out, in)
	}
	return errors.Join(err, in.Close())
}

// longestName is the most bytes a file's name has of a title: folders take
// 255 at most, with the number and what's added to a second copy.
const longestName = 100

// FileName names the file of something with a number and a title, without
// its extension.
func FileName(id int64, title string) string {
	slug := "-" + strings.Join(words.Of(title), "-")
	for i := range slug {
		if i > longestName {
			slug = slug[:i]
			break
		}
	}
	return strconv.FormatInt(id, 10) + strings.TrimRight(slug, "-")
}
