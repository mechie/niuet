# Niuet

Private household app: recipes that keep every version and how each cook
went, what's in the kitchen, and shared notes and lists. Self-hosted, one
binary: Go + SQLite + server-rendered HTML with a little plain
JavaScript, installed on phones as a PWA, reachable over a tailnet only.
A sibling of [Butaca](https://github.com/mechie/butaca), whose `kit/`
packages it imports and whose structure it follows.

## Read first

- `docs/decisions.md`: what has been decided and why. Check it before
  re-deciding anything.
- `docs/schema.md`: the tables in plain words. Keep it in step with the
  migrations.
- `docs/development.md`: the checks, what CI runs, and the packages.

## No personal data

The repo is public. Tracked files, code comments, test fixtures, commit
messages and PR text hold no personal information, numbers from running
code on someone's real data included: no real names or nicknames,
hostnames, tailnet names, IPs, local paths or excerpts from real recipes,
notes or lists. Use placeholders (`<host>`, `example.ts.net`) and invented
data; leave out anything in doubt.

## Rules that are easy to break

- **Secrets** live in `.env` (gitignored). Never copy values into docs,
  logs, fixtures or commits.
- **Dependencies.** Standard library, `golang.org/x` and Butaca's `kit/`
  first; each direct dependency is justified in the README.
- **No Node, no npm, no build step** for the frontend. Pages must work
  without JavaScript.
- **Every change to shared data is an action.** Write through `house.Do`;
  the audit triggers refuse a write outside one. A new table is listed as
  audited or not in `internal/db/audit.go`, and if audited has
  `id INTEGER PRIMARY KEY AUTOINCREMENT` and no cascading foreign keys
  (tests check).
- **A new migration adds an upgrade fixture**: `go test ./internal/db -run
  TestUpgrades -update`, and commit it. Never change a released one
  (`docs/development.md`, "Migrations").
- **No text in templates.** Call `t "id"` or `tn "id" n`, and add the
  message in English and Catalan to the section's catalog.
- **Each kind of action has a message** `act.KIND` and a place in its
  section's `Kinds`; the toast and the history show it.
- **Page data is typed**: a page and its data's type go in the section's
  `Pages` (`webtest.CheckPages` reads the templates against it).
- **The CSP allows no inline script or style**, and no HTML made in
  JavaScript: scripts build elements.
- **Redirect with `web.SeeOther` or `web.Redirect`**, never
  `http.Redirect`.
- **gosec runs in `make lint`.** Fix a finding, or mark a false positive
  with `// #nosec G### -- why` on its line (the rule and reason are
  required).
- **Checks before a PR**: `make check`, plus `make e2e` for UI changes, as
  CI runs. Review a UI change in `make qa`'s screenshots.
- **Keep the demo house complete.** A feature, or a state a page can show,
  adds invented data showing it to `internal/demo` and a line to
  `features` in its test.
- **Mutation-test Go changes.** Once a change to Go code passes its
  tests, run Gremlins on the diff and kill what lives (the `gremlins`
  skill, `.claude/skills/gremlins/SKILL.md`).
- **Docs before a PR.** Reread the docs a change touches, fix what it made
  stale, and cut finished plans, history `git log` keeps, and anything
  that repeats the code or another doc. Every session reads these files,
  so each line should help someone act or avoid a mistake.

## Commits and pull requests

- Conventional Commits, for commit messages and PR titles.
- Pull requests are stacked in one line: each targets the newest open one,
  or `main`. The body says what changes and why, then what was checked and
  what wasn't; it doesn't describe the stack.
- CodeRabbit reviews a repository's PRs once an hour at most, and skips
  those not based on `main`: ask for its review with a comment,
  `@coderabbitai review`. After pushing fixes, reply in each of its
  threads with what changed and the commit. A pull request merges once a
  review comes back clean; every open one gets a first review before any
  gets a second, from the bottom of the stack up.
- Codecov's report is there to spot what no test runs, not a target.
