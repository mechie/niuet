# Decisions

What was decided, why, and what was rejected. Check here before
re-deciding anything; the date each was made or last revised ends its
heading.

## Structure

### Its own repo, sharing Butaca's `kit/` (2026-12-22)
Niuet is a sibling of [Butaca](https://github.com/mechie/butaca): Go,
SQLite, server-rendered HTML, one binary on a tailnet. The parts that are
the same and security-sensitive (the OAuth server, remote MCP's public
listener, the MCP protocol, the Markdown renderer) are imported from
Butaca's public `kit/` folder at a released version, so a fix is made
once. Smaller parts are copied and then owned here, since the two apps'
needs differ. Rejected: one repo with two binaries (releases and history
tangled together); recipes as another type inside Butaca (its data
belongs to one person each, and a film's content doesn't change); copying
everything (security fixes made twice).

### Sections that don't know each other (2026-12-22)
Cooking, and notes and lists, are sections: each has its own Go package,
table prefix and links (`/cooking/…`). People, sign-in, language, history,
undo, photos and export belong to the app, so another section gets them
for free. Sections never import each other. Left out: a plugin system,
section settings and any generic "item" model, until a third section
shows what they'd need.

## People and data

### One shared household (2026-12-22)
Everyone on the allow list sees and can change everything, in every
section, and so can the assistants they connect. Names say who did
something; they never limit who sees it. Only account settings are
personal: language, theme and connections. So queries aren't scoped by
person, unlike Butaca's, and IDs in links are plain numbers: there's
nobody to hide a count from, and "recipe 4" is how people talk about one.

### No sign-in screen (2026-12-22)
Tailscale Serve says who a request is from, and the app allow-lists
logins. That's safe only while nothing but Serve can reach the app.

### Recipes keep every version (2026-12-22)
A change to a recipe adds a version and never edits one, and a cook points
at the version that was made, so a rating stays with what it rated.

### Ratings are half stars (2026-12-22)
Stored as whole numbers from 1 to 10; shown, entered and spoken as half
stars, so "a 4" can't be read as 4 out of 10.

### Every change is an action (2026-12-22)
Whatever someone does (save a recipe, tick an item) is one action: who did
it, through which assistant if any, what it's called and when, with every
row it wrote (`house.Do`, triggers in `internal/db/audit.go`). The history
and the undo of every section come from that, and nothing a section adds
can forget to take part: a write to its tables outside an action fails.
- **Undo is whole or not at all.** It puts every row back as it was, and
  refuses when one has changed since or something new depends on it,
  rather than taking someone else's later work along. Undo is an action
  too, so it can be undone.
- **An assistant undoes only its own connection's actions**; a person,
  anyone's.
- **Rows are really deleted**, and the log brings them back. Rejected:
  Butaca's `deleted_at` on every table, which every query must remember.
- **Foreign keys never cascade between audited tables**: undoing "added a
  recipe" must fail, not delete the notes others left on it.
- Personal settings aren't actions: nobody wants them in the shared
  history.

## The interface

### A shell the sections plug into (2026-12-22)
`internal/web` is the shell: who is asking, the layout and its shared
parts, Settings, the history, the installable app. A section gives it a
`web.Section` (its pages, their data types, messages, tabs and kinds of
action), and `cmd/niuet` lists the sections. The shell checks at startup
that they fit together, and never names one.

### English and Catalan from the first screen (2026-12-22)
Templates hold no text of their own: they ask for a message by ID, and
tests fail on one missing from either language. What people write is
never translated.

### One undo everywhere (2026-12-22)
The toast after a tap, the history and assistants all undo by action ID,
through one route. A section only says, once per kind of action, how it
reads: "Added %s".
