# Development

You need the project's version of Go, `git`, `make`, and a C compiler
with cgo on (`gcc` or `clang`), which the race detector needs. The check
tools (staticcheck, gosec, golangci-lint, govulncheck, actionlint,
gotestsum, gremlins, gitleaks) are pinned in `tools/` and built by
`go tool` on first use, so there is nothing else to install.

The browser tests (`make e2e`, `make qa`, `make cover`) run on Linux on
x86-64. The first run downloads Chrome (`e2e/getchrome.sh`), which takes
`curl` and either `unzip` or `python3`, and on Debian and Ubuntu any
library Chrome needs that the system lacks.

```
make check   # no tracked file over 1 MB, gofmt, go mod tidy, vet, staticcheck, gosec, golangci-lint, actionlint, tests with -race, govulncheck
make e2e     # the browser tests (e2e/, a module of its own), in a pinned Chrome it downloads
make qa      # screenshots of every page in each setup, and what's wrong with them, into qa-shots/
make demo    # the app on an invented house, at http://127.0.0.1:8080
make site    # the demo site, the app built for the browser, into _site/; make site-test drives it in Chrome
make cover   # coverage of the unit and browser tests, into coverage/; CI sends it to Codecov
make secrets # secrets in the git history, or in the commits after SINCE=<commit>
make fuzz    # each fuzz target for FUZZTIME (default 1m), or the one FUZZ=<folder>/<name> names
make mutate  # mutation testing: the changes to each MUTATE package's code its tests don't notice
```

Once a change to Go code passes its tests, mutation-test what it changed
with Gremlins and write a test for each mutant that LIVED. Take the
command from the `gremlins` skill (`.claude/skills/gremlins/SKILL.md`),
which an agent can follow step by step: it caps the memory of each test
and of the whole run, and a mutant that never leaves a loop can take all
the machine has without them.

## What CI checks

On every pull request and push to `main`: `make check`, `make e2e`, and the image on
amd64 and arm64, run as it's deployed (`ci.yml`, `deploy/smoke.sh`), and
spelling (`typos.yml`; a line misspelt on purpose ends with
`// typos:ignore-line`). On pull requests, secrets in their commits and
the dependencies they add (`security.yml`, which daily scans the whole
history for secrets and runs govulncheck). Also the Markdown files'
links when one changes (`links.yml`, and weekly), and CodeQL and zizmor
(`codeql.yml`, `zizmor.yml`), which report to the Security tab with
OpenSSF Scorecard (`scorecard.yml`). A workflow's checkout keeps no
credentials. Each fuzz target runs for ten minutes a night, from what
earlier nights found (`fuzz.yml`): the readers of what people type and of
their photos, and `FuzzForms` and `FuzzTools`, which send anything to the
whole app and check that what's refused changes nothing and what isn't
leaves every page and the export working, and `FuzzUndo`, which checks
that a series of actions can be undone and done again. A failing input lands in its
package's `testdata/fuzz/`, to commit with the fix. `make mutate` runs weekly and only reports (`mutation.yml`).
Dependabot proposes updates a week after each release.

Codecov's numbers are informational: read them to find what no test runs.

## Migrations

Migrations are `internal/db/migrations/NNNN_name.sql`, numbered from
`0001` with no gaps and embedded in the binary; [`schema.md`](schema.md)
describes what they define. Each runs in its own transaction along with
its `schema_migrations` row. A binary refuses to start on a database
migrated by a newer version. A new table goes in `audited` or `unaudited`
in `internal/db/audit.go` (a test checks).

A released migration is never changed: what's next goes in a new one,
which comes with an upgrade fixture. `go test ./internal/db -run
TestUpgrades -update` writes the demo house at the new version into
`internal/db/testdata/upgrade/`; commit it. `TestUpgrades` migrates every
fixture to the newest schema and fails on a lost row or a changed value;
a migration that changes data on purpose says so in `upgradeChanges`.

## Releasing

The version isn't in the source: `main.version` is `dev` unless the build
sets it, as the Dockerfile does from its `VERSION` argument.

1. `make release V=<version>` (`tools/release.sh`, with `gh` signed in).
   It refuses anything but the next version and a branch whose CI isn't
   green, and shows its plan and asks before it does anything
   (`DRY_RUN=1` stops there). Then it points `compose.example.yml` at the
   new version in a pull request, merges that once its required checks
   pass, waits for the merge's own tests and pushes the tag
   `v<version>`. Interrupted, it goes on from there when run again. If the
   merge's own tests fail, fix the branch and run it again: it tags the
   branch as repaired. The merge is by git's `user.email`, which has to be
   an address of the account `gh` is signed in to.

   A new minor or major, or a patch of the newest line, is cut from
   `main`. The first patch of an older line creates `release/<x.y>` from
   its last tag and stops, for the fixes to land there; run it again to
   release. Once there's a `release/<x.y>`, that line's patches
   are cut from it, the newest line's too. `FROM=<branch>` picks another
   of these, such as `FROM=main`.
2. On the tag (only `vX.Y.Z`), once the tests and the image's run pass,
   CI publishes the image for amd64 and arm64 to `ghcr.io/<owner>/niuet`, and a GitHub
   release with generated notes and the `make dist` binaries, all
   attested. Only the newest version takes `latest`. Nothing is published
   from a branch.

The first image published makes the package, which is private until its
owner makes it public in the package's settings on GitHub.

## Packages

| Package | Holds |
| --- | --- |
| `cmd/niuet` | the subcommands (`niuet help` lists them) |
| `internal/db` | open, read-only hardening, migrations, change-log triggers, snapshots, restore |
| `internal/house` | what sections share: people, actions, history, undo |
| `internal/cooking` | the cooking section: recipes, their versions, cooks and ratings, finding them, the kitchen, bringing them all in from a file, and an assistant's tools for them |
| `internal/cooking/amount` | reads, scales, converts and shows amounts: "1½ cups" |
| `internal/lists` | the lists section, with its tools |
| `internal/notes` | the notes section, with its tools |
| `internal/photos` | the photos people add, for any section: made small, saved, served, copied for backups |
| `internal/push` | notifications: the devices that get them, and sending them (web push) |
| `internal/words` | matches what someone types: accents, capitals, plurals |
| `internal/web` | the shell: identity, headers, layout, components, Settings, history, the installable app |
| `internal/web/webtest` | runs the app for tests, and checks every page's templates against their data (`CheckPages`) |
| `internal/i18n` | the message engine, dates and numbers; `i18ntest` checks a catalog |
| `internal/fuzzy` | dates that may be only a year or a month |
| `internal/export` | everything in one zip to read without the app: each section's own Markdown, the audited tables as JSON, the photos |
| `internal/backup` | the nightly snapshot, and the copy of the photos |
| `internal/demo`, `cmd/niuet-demo` | the invented house `make demo` and the browser tests run on |
| `e2e` | drives the app in Chrome: flows, and a tour of every page that checks its layout and accessibility |
| `internal/sections` | the list of sections, for each command that runs the app |
| `internal/demosite`, `cmd/niuet-wasm`, `site` | the demo site: the app on the demo house, inside a browser |
| `internal/health` | what `/healthz` checks beyond the database: backups' age, photos not backed up, free disk |

## Pages

A section is a `web.Section`, listed in `internal/sections`. Each page is
a file in its `templates/` that defines `content`, may replace the
layout's other blocks (`_layout.html`), and has its data's type in
`Pages`. Handlers answer through the `*web.App` they're given: `Render`,
`Fail` (which knows the house's errors), `FormError` and `Toast`. They
redirect with `web.Redirect`. What `app.js` adds is asked for with `data-`
attributes, listed at its top. What works without signal is apart from it
and has tests of its own, in JavaScript (`e2e/testdata/unit`): `waiting.js`
sends later what couldn't be sent, and `sw.js` is the service worker.
`cd e2e && go test -run TestUnits .` runs just those.

To look at it, run `make demo`, or `make qa` and read the screenshots.
One of the tour's setups, and `make demo LONG=1`, have every name and text
long (`demo.Lengthen`): a new text column joins its `longColumns`.
The tour finds pages by following links on the demo house, and fails on a
route no link leads to: a feature adds data that shows it to
`internal/demo`, and a line to `features` in its test. Where the browser
tests need a handle that no `href`, `name` or `value` gives, the template
has a `data-hook`. In a container without user namespaces, set
`NIUET_E2E_NO_SANDBOX=1`.

The app's icons (`internal/web/static/icon-*.png`) are renders of the
design system's SVGs.

## The demo site

`make site` writes a site of plain files to `_site/`, on which the app
runs in the visitor's browser: `cmd/niuet-wasm` built for WebAssembly, the
demo house and its photos, the app's static files, a service worker
(`site/sw.js`) and the landing page (`site/index.html`, with
`site/landing/`), which is the 404 page too, so a deep link offers to open
the demo and goes on there. `cmd/niuet-demo/site.go` puts it together, and
its catalog has the landing page's texts.

The worker answers what the static host can't with the app, through
`demosite.Server`, which keeps the app's cookies and passes on what a
worker hides from it. After each change it keeps the house and its photos
in IndexedDB, under the schema's version, so a new schema starts from the
shipped house. The app sees the photos as files because `site/fs.js` is
the filesystem Go asks for in a browser; a call it lacks fails as "not
implemented on js". `make lint` vets the browser build. `make site-test`
(`e2e/site`) drives the whole site, and CI runs it on each pull request
too: run it when changing any of this.

The landing page's pictures (`site/landing/*.webp`) are screenshots of the
demo house at 390×720, twice as dense, in each language and theme (cooking
mode is always dark), taken by hand.

`site.yml` publishes it on GitHub Pages on the tag of each release that's
the newest version (a patch of an older one leaves it as it is), or by
hand, and does nothing until the repository has Pages on: Settings, Pages, with
GitHub Actions as the source and a domain of its own, since the app's links
start at the root. Settings, Environments, github-pages must then let tags
like `v*` deploy: by default it's only the main branch.

## Assistants

A section's tools are in its `Section.Tools`, and `web.App.Assistant`
joins them. A test calls one with the JSON an assistant would send, and
compares the whole answer (`internal/cooking/tools_test.go`): those words
are all the assistant has to go on, so read them as it would.

They're served by `cmd/niuet/remote.go` on a listener of its own, with
`kit/remote` and `kit/oauth` in front; `internal/web/connect.go` has the
app's side of connecting: the page that allows it, and Settings.

## Contributing

Send a pull request from a branch, with commits and a title in
[Conventional Commits](https://www.conventionalcommits.org/) form
(`fix(web): …`). It needs `make check` passing, tests for what it changes,
the docs it makes stale fixed, and no personal data in code, fixtures or
its text.
