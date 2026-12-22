# Development

You need the project's version of Go, `git`, `make`, and a C compiler
with cgo on (`gcc` or `clang`), which the race detector needs. The check
tools (staticcheck, gosec, golangci-lint, govulncheck, actionlint,
gotestsum, gremlins, gitleaks) are pinned in `tools/` and built by
`go tool` on first use, so there is nothing else to install.

```
make check   # no tracked file over 1 MB, gofmt, go mod tidy, vet, staticcheck, gosec, golangci-lint, actionlint, tests with -race, govulncheck
make cover   # coverage of the tests, into coverage/; CI sends it to Codecov
make secrets # secrets in the git history, or in the commits after SINCE=<commit>
make mutate  # mutation testing: the changes to each MUTATE package's code its tests don't notice
```

Once a change to Go code passes its tests, mutation-test what it changed
with Gremlins and write a test for each mutant that LIVED. Take the
command from the `gremlins` skill (`.claude/skills/gremlins/SKILL.md`),
which an agent can follow step by step: it caps the memory of each test
and of the whole run, and a mutant that never leaves a loop can take all
the machine has without them.

## What CI checks

On every pull request and push to `main`: `make check` (`ci.yml`) and
spelling (`typos.yml`; a line misspelt on purpose ends with
`// typos:ignore-line`). On pull requests, secrets in their commits and
the dependencies they add (`security.yml`, which daily scans the whole
history for secrets and runs govulncheck). Also the Markdown files'
links when one changes (`links.yml`, and weekly), and CodeQL and zizmor
(`codeql.yml`, `zizmor.yml`), which report to the Security tab with
OpenSSF Scorecard (`scorecard.yml`). A workflow's checkout keeps no
credentials. `make mutate` runs weekly and only reports (`mutation.yml`).
Dependabot proposes updates a week after each release.

Codecov's numbers are informational: read them to find what no test runs.

## Migrations

Migrations are `internal/db/migrations/NNNN_name.sql`, numbered from
`0001` with no gaps and embedded in the binary; [`schema.md`](schema.md)
describes what they define. Each runs in its own transaction along with
its `schema_migrations` row. A binary refuses to start on a database
migrated by a newer version. A new table goes in `audited` or `unaudited`
in `internal/db/audit.go` (a test checks).

## Packages

| Package | Holds |
| --- | --- |
| `cmd/niuet` | the subcommands (`niuet help` lists them) |
| `internal/db` | open, read-only hardening, migrations, change-log triggers, snapshots, restore |
| `internal/house` | what sections share: people, actions, history, undo |
| `internal/backup` | the nightly snapshot |
| `internal/health` | what `/healthz` checks beyond the database: backups' age, free disk |

## Contributing

Send a pull request from a branch, with commits and a title in
[Conventional Commits](https://www.conventionalcommits.org/) form
(`fix(web): …`). It needs `make check` passing, tests for what it changes,
the docs it makes stale fixed, and no personal data in code, fixtures or
its text.
