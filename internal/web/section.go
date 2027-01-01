package web

import (
	"context"
	"database/sql"
	"html/template"
	"io/fs"
	"net/http"
	"reflect"

	"github.com/mechie/butaca/kit/mcp"

	"github.com/mechie/niuet/internal/export"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
)

// A Section is a part of the app with its own data and pages.
type Section struct {
	// Name goes before its pages' names: Render finds its recipe.html as
	// "cooking/recipe".
	Name string
	// Templates holds a *.html file per page, defining "content" and any
	// block of the layout it changes. One whose name starts with _ holds
	// what several of the section's pages share.
	Templates fs.FS
	// Pages is the type of each page's Data, nil for none. Render refuses
	// another, and webtest.CheckPages holds the templates to it.
	Pages    map[string]reflect.Type
	Messages i18n.Catalog
	Tabs     []Tab
	// Kept matches the paths of the pages a phone keeps a copy of, for
	// without signal: a regular expression that JavaScript reads too. The
	// first tab's page is one of them; "": none. Each says its own path in
	// the header Niuet-Page, since the tab's shows one of the others.
	Kept string
	// Share is the path photos shared from a phone's gallery are sent to,
	// in a form's field "photos"; "": it takes none. One section can.
	Share string
	// Kinds are the kinds of action it does. Each has a message act.KIND
	// taking the action's subject ("Added %s"), which the toast and the
	// history show.
	Kinds []string
	// Quiet are those of them the history leaves out when someone does
	// them in the app, where they'd bury the rest.
	Quiet []string
	// RunsOut are those of them that say their subject has run out: the
	// toast offers to put it where Shopping says.
	RunsOut []string
	// Shopping tells the others where to put what the house has run out
	// of; nil: it has nowhere. One section can.
	Shopping func(context.Context, *house.House) (Shopping, error)
	// Stock is told what's bought; the zero Stock: it keeps none. One
	// section can.
	Stock Stock
	// Due does what it's time for, as each minute begins, and tells people;
	// nil: nothing ever is.
	Due func(context.Context, *house.House, Tell) error
	// Funcs are the section's own template functions; nil: none.
	Funcs  func(*i18n.Printer) template.FuncMap
	Routes func(*App, Router)
	// Export writes its data to read without the app; nil: nothing.
	Export export.Section
	// Tools are what an assistant can do here, for whoever it acts for;
	// nil: nothing. One without Annotations only reads.
	Tools func(*house.House, Caller) []mcp.Tool
	// Instructions tell an assistant when to use them.
	Instructions string
}

// Shopping is where what the house has run out of can go.
type Shopping struct {
	// To is the list to put it on, by its name. Its URL takes a form with
	// the thing's name in the field "text", and "back"; "": there's none.
	To Link
	// On is the list a thing is on already, still to get; the zero Link:
	// none.
	On func(thing string) Link
}

// A Notice is a notification.
type Notice struct {
	Tag         string // of what it's about: a later one takes its place
	Title, Body string
	Path        string // of the page a tap opens
}

// Tell has a notice go to a person's devices, or with 0 everyone's, once
// what's done in tx is saved. say writes it in each one's language.
type Tell func(ctx context.Context, tx *sql.Tx, user int64, say func(*i18n.Printer) Notice) error

// Stock knows what the house has run out of. Another section tells it what
// was bought, by its name, within the action that says so, so that they're
// undone together.
type Stock struct {
	// Got has a thing that's out be there again, and returns its name; "":
	// it wasn't out, or has run out since the action was made. No two ticks
	// go by the same name, which undo and redo keep.
	Got func(ctx context.Context, a *house.Act, thing, tick string) (string, error)
	// NotGot has what Got did for a tick be out again; "": that didn't
	// change it, or something has since.
	NotGot func(ctx context.Context, a *house.Act, tick string) (string, error)
}

// A Tab is one of the places in the bottom bar.
type Tab struct {
	Path  string // where it goes, and what Page.Tab says when it's the current one
	Label string // a message ID
	Icon  string
}

// Router is what routes register on: an *http.ServeMux, or the list a
// test reads.
type Router interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}
