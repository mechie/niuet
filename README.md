# Niuet

A private household app: recipes that remember how each cook went, what's
in the kitchen, and shared notes and lists. Self-hosted, reachable over a
tailnet only, and open to each person's own Claude. *Niuet* is Catalan for
a little nest.

- **Recipes** keep every version and why it changed, and how each cook of
  them went: half stars from everyone who ate, notes and photos. They
  scale and convert, and have a mode for reading across the kitchen, which
  goes on without signal, with timers that ring a locked phone too. Icons
  say which allergens and meats are in one, and a list can leave them out.
- **The kitchen** knows what's in stock, what you have to cook with, and
  what each person loves, avoids and must never be given.
- **Lists and notes** are shared. A list works in a shop without signal,
  its things can remind phones of themselves, once or every so often, and a
  note keeps its earlier versions.
- **Assistants**: each person connects their own Claude, which can do most
  of what the app does and knows the kitchen before it suggests dinner.
- **Whatever is changed can be undone**, by anyone in the house, for 180
  days or as long as you say, unless something since depends on it, and
  everything exported to read without the app.
- In English and Catalan, in light and dark, installed on a phone like an
  app.

See [self-hosting](docs/self-hosting.md) to run it,
[development](docs/development.md) to build it and
[decisions](docs/decisions.md) for why it is the way it is. To report a
vulnerability, see [SECURITY.md](SECURITY.md).

## Dependencies

Beyond Go's standard library:

- [`ncruces/go-sqlite3`](https://github.com/ncruces/go-sqlite3): SQLite
  without cgo, so the binary is static and cross-compiles.
- [`chromedp`](https://github.com/chromedp/chromedp) and its `cdproto`, in
  the browser tests' own module (`e2e/`): they drive Chrome without Node.
  The pages' accessibility is checked by a copy of
  [axe-core](https://github.com/dequelabs/axe-core).
- [`mechie/butaca`](https://github.com/mechie/butaca): its `kit/`
  packages, for assistants (the MCP protocol and signing in to it). See "Its own repo, sharing
  Butaca's `kit/`" in [decisions](docs/decisions.md).
- `golang.org/x/image`: opens WebP photos.
- `golang.org/x/text`: takes the accents off words, so that searching for
  "carbasso" finds "carbassó".

The interface's typeface is [Figtree](https://github.com/erikdkennedy/figtree),
under the SIL Open Font License (`internal/web/static/fonts/OFL.txt`).
