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
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
)

// A Section writes its data for people to read, a file at a time: a path
// ("recipes/4-stew.md") and its text.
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

// Write writes the export. version is the app's.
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
	for _, s := range sections {
		if err := s(ctx, h, file); err != nil {
			return err
		}
	}
	f, err := create("niuet.json", zip.Deflate)
	if err != nil {
		return err
	}
	if err := data(ctx, f, h.DB, version, now); err != nil {
		return err
	}
	if err := pictures(create, files); err != nil {
		return err
	}
	return z.Close()
}

// data writes the database, but for what is the server's own: logins,
// assistants' connections and the log of every row, which snapshots keep.
func data(ctx context.Context, w io.Writer, d *sql.DB, version string, now time.Time) error {
	tx, err := d.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}) // all of it as it is at one moment
	if err != nil {
		return err
	}
	defer tx.Rollback()
	head, err := json.Marshal(map[string]string{"app": "niuet", "version": version, "exported": db.Time(now)})
	if err != nil {
		return err
	}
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
			return err
		}
		out.print(fmt.Sprintf("\n%q: ", t))
		out.rows(ctx, tx, `SELECT `+db.RowJSON("t", cols)+` FROM `+db.QuoteIdent(t)+` t ORDER BY id`)
	}
	out.print("}}\n")
	return out.err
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
	for rows.Next() {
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

func pictures(create func(string, uint16) (io.Writer, error), files *photos.Files) error {
	all, err := files.All()
	if err != nil {
		return err
	}
	for _, name := range all {
		in, err := files.Open(name)
		if errors.Is(err, os.ErrNotExist) { // gone in the meantime
			continue
		}
		if err != nil {
			return err
		}
		out, err := create(path.Join("photos", name), zip.Store) // a JPEG gets no smaller
		if err == nil {
			_, err = io.Copy(out, in)
		}
		if err := errors.Join(err, in.Close()); err != nil {
			return err
		}
	}
	return nil
}
