# Security model

How Niuet decides who a request is from and what is exposed. To report a
vulnerability, see [SECURITY.md](../SECURITY.md).

## Identity

Niuet has no passwords or sessions of its own. Tailscale Serve adds a
`Tailscale-User-Login` header to each request (and strips it from what
clients send), and Niuet answers only the logins in
`NIUET_ALLOWED_LOGINS`; anything else gets 403. That is only safe if
nothing but Serve can reach the app, so:

- Serve runs in a Tailscale sidecar container that is its own tailnet
  node, and talks to Niuet over a Unix socket in a volume only the two
  containers mount.
- Niuet's container has no network, and the app refuses to listen on
  anything but a socket or loopback unless `NIUET_INSECURE_TCP` is set.
  What you still trust is the Docker engine and anyone who can run
  `docker` on the host.
- Don't replace this with a published loopback port and Serve on the
  host: on Docker Desktop every container can reach those.

`/healthz` needs no identity, since the container's healthcheck calls it.
It answers `ok` or names the checks that fail, with no paths, sizes or
times.

Everyone let in shares one household and sees all of it
([decisions](decisions.md#one-shared-household-2026-12-22)). The history
says who did what.

## The container

It runs as a non-root user with a read-only root filesystem and no
capabilities, and writes only to its volumes. Logs are rotated.

## In the browser

- Cross-origin form posts are refused (`net/http.CrossOriginProtection`).
  So is any form from a browser too old to send `Sec-Fetch-Site`, as
  Tailscale Serve doesn't pass the host it was asked for to a socket;
  those also predate the `light-dark()` colours the pages need.
- Every response has a strict same-origin Content-Security-Policy, with no
  inline script or style, and `Cross-Origin-Resource-Policy: same-origin`,
  so other sites can't load anything from it. The policy requires Trusted
  Types: scripts build elements rather than HTML text.

## Logs

Logs record the login, method, path and status, and never other headers,
query strings or environment values.
