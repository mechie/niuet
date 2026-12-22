# Security policy

## Supported versions

There's no release yet. Once there is, only the latest gets fixes.

## Reporting a vulnerability

Please don't open a public issue. Use GitHub's private reporting: the
repository's **Security** tab, then **Report a vulnerability**
(<https://github.com/mechie/niuet/security/advisories/new>). Include the
version or commit, what an attacker needs (a tailnet login, a login on
the allow list, access to the host), the steps to reproduce, and what
they gain.

Expect an answer within a week.

## Scope

The threat model is in [docs/security.md](docs/security.md). Niuet trusts
the `Tailscale-User-Login` header, so it must be reachable
only through Tailscale Serve. Reports that need that setup broken first
(publishing the port, exposing the socket) are out of scope. Anything
that lets a request without an allowed login through is in scope.
Everyone on the allow list shares one household and sees all of it, by
design ([decisions](docs/decisions.md#one-shared-household-2026-12-22)).

## How dependencies are watched

- Dependabot opens security updates as soon as an advisory affects a Go
  module used here, and proposes version updates a week after each
  release (`.github/dependabot.yml`). GitHub sends no advisories for
  container images or actions pinned by commit SHA, so a fix to one comes
  as a version update.
- CI runs `govulncheck` on pull requests and pushes to `main`, and
  `.github/workflows/security.yml` runs it again daily.
- A pull request that adds a dependency with a known advisory fails its
  dependency review.
- Actions and base images are pinned by commit SHA or digest, and OpenSSF Scorecard checks that and
  the rest of the repo's supply-chain practices weekly.
