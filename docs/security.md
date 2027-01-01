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
- Niuet's container has a network that no other joins, for sending
  notifications, and publishes no port. The app refuses to listen on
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

## Assistants

When `NIUET_MCP_ADDR` is set, a second socket is the only public surface,
published by a second sidecar that alone has Funnel. It answers `/mcp`
and the OAuth routes and 404 for everything else, limits how often and
how much anyone can ask, and trusts no Tailscale header: only a bearer
token counts there.

- **Someone let in has to allow each connection**, on a page only the
  tailnet can open. It names the assistant and where the answer goes,
  works once and for ten minutes, and only sends answers to
  `NIUET_MCP_REDIRECT_URIS` or to the device itself.
- **An assistant acts as the person who allowed it**, with their name and
  its own in the history. One allowed only to read isn't offered the
  tools that change things.
- **Tokens are stored as hashes**, last an hour and renew themselves; a
  renewal used twice ends the connection. Disconnecting in Settings, or
  taking a login off `NIUET_ALLOWED_LOGINS`, ends it at once.
- What an assistant reads may hold text someone else wrote (a recipe from
  a link), so a poisoned one could ask it for changes. It can only do what
  its tools do, which is all in the history and can be undone.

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

## Notifications

- A phone's address comes from its browser, so the app only sends to the
  services that make them (Apple's, Google's, Mozilla's and Microsoft's),
  over HTTPS, and follows no redirect.
- **What one says is encrypted for the phone** (RFC 8291). The service that
  carries it sees when, how long it is, the phone's address and the app's
  public key.
- The app's key and the phones' addresses are in the database, and so in
  its snapshots: whoever has one could send those phones notifications.
- Whoever is taken off `NIUET_ALLOWED_LOGINS` gets no more reminders.

## Photos

- Only people add them, never an assistant, which gets links to their
  pages. What's kept is always encoded again, so nothing else in the file
  survives, where it was taken included.
- They're read and decoded in Go, one at a time, so that they fit in the
  container's memory: a file over 20 MB is refused before it's all read, and
  the header says what decoding takes.

## Logs

Each request's line has the login, method, path and status, and never
other headers or the query string.
