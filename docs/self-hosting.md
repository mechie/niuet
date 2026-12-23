# Self-hosting

`niuet help` lists every command and environment variable. Only
`NIUET_ALLOWED_LOGINS` has to be set: the Tailscale logins let in,
comma-separated. Everyone on it shares one household and sees all of it.

## Deploying

Niuet takes who you are from Tailscale, so it must only be reachable
through Tailscale Serve ([security](security.md)). Build the image from
the repo (`docker build --tag niuet:<version> --build-arg
VERSION=<version> .`), then add both services of
[`compose.example.yml`](../compose.example.yml) to your stack, with the
logging, volumes and network they name:

1. In the [Tailscale admin console](https://login.tailscale.com/admin),
   turn on MagicDNS and HTTPS Certificates, add a tag such as `tag:niuet`
   to `tagOwners`, and create a one-use auth key with that tag.
2. Put `TS_AUTHKEY=<key>` in `niuet/tailscale.env` next to the compose
   file, and copy
   [`deploy/tailscale/serve.json`](../deploy/tailscale/serve.json) into
   `niuet/serve/`.
3. Run `docker compose up --detach niuet niuet-ts`. The sidecar registers
   as `https://<hostname>.<tailnet>.ts.net` and fetches its certificate.
   It keeps its state in the `niuet-ts-state` volume and uses the key only
   once.

Someone on another tailnet can come in too: share the `niuet` node with
them, add their login to `NIUET_ALLOWED_LOGINS`, and run `docker compose
up -d niuet`.

## Connecting Claude

Assistants reach Niuet at a public address of its own, which answers
nothing else ([security](security.md#assistants)). It takes a second
Tailscale sidecar, with Funnel:

1. In the tailnet policy, add `tag:niuet-mcp` to `tagOwners` and give
   that tag alone the `funnel` attribute:

   ```json
   "tagOwners": {"tag:niuet-mcp": ["autogroup:admin"]},
   "nodeAttrs": [{"target": ["tag:niuet-mcp"], "attr": ["funnel"]}]
   ```

   Give it access to nothing: it only receives. If the policy still has
   the default rule that allows everything (`src: ["*"]`), narrow it so
   the tag is in no rule's `src`.
2. Create a one-use auth key with that tag, put `TS_AUTHKEY=<key>` in
   `niuet/tailscale-mcp.env`, and copy
   [`deploy/tailscale/serve-mcp.json`](../deploy/tailscale/serve-mcp.json)
   to `niuet/serve-mcp/serve.json`.
3. Copy [`compose-mcp.example.yml`](../compose-mcp.example.yml) next to
   your compose file as `compose-mcp.yml`, and put
   `COMPOSE_FILE=compose.yml:compose-mcp.yml` in the `.env` beside them
   (`;` instead of `:` on Windows). Every later `docker compose` command
   then reads both; one that reads only the first, as an update might,
   would start Niuet without its public address. Run
   `docker compose up --detach niuet niuet-mcp-ts`.
4. From outside the tailnet, check that `curl
   https://<mcp node>.<tailnet>.ts.net/.well-known/oauth-protected-resource`
   answers JSON, and `curl https://<mcp node>.<tailnet>.ts.net/` a 404.

Then each person adds the address in Niuet's Settings to their own Claude,
as a custom connector, on a device that can open Niuet: that's where they
allow it. Once connected it works from anywhere, Claude's phone app
included.

## Updating

Point the compose file's `image:` at the new version and run `docker
compose up -d niuet`. Niuet takes a snapshot before it changes the
schema, `niuet-<time>-before-update.sqlite3`. To roll back, go back to the
previous image in the compose file, and if a migration ran, restore that
snapshot: a version refuses to open a database migrated by a newer one.

## Backups

The live database is in a Docker named volume, where SQLite's locking is
reliable. Snapshots go to a host folder for your backup tool to pick up:

- Niuet takes one nightly at `NIUET_SNAPSHOT_TIME`, one at startup if the
  newest is over a day old, and one before applying any migration.
- A file named `niuet-YYYYMMDD-HHMMSSZ.sqlite3` (in UTC; with
  `-before-update` for that last kind) is always a
  complete snapshot that was opened and checked before it took that name.
- Only the image's user (uid 65532) can read them. On a Linux host, give
  it the folder (`chown 65532:65532 <backups dir>`) and run your backup
  tool as root.
- Niuet keeps the newest snapshot of each of the last 14 days that have
  one and of each of the last 12 months, and those taken before an update
  on any of the days those are from, and deletes the others. It never
  touches files that aren't named like snapshots.
- Photos are files in the data folder's `photos/`. With each nightly
  snapshot, and with `niuet snapshot`, the new ones are copied to
  `photos/` in the backup folder. Nothing is ever deleted there.

### Restoring

1. Stop the app, `docker compose stop niuet`, and whatever else you have
   reading the database, until it's restored.
2. Restore with a one-off container on the same volumes:

   ```
   docker compose run --rm --no-deps niuet restore niuet-YYYYMMDD-HHMMSSZ.sqlite3
   ```

   It checks the snapshot, moves the current database into
   `/data/replaced-<time>/`, copies the snapshot in, and brings back
   any photo `/data/photos/` lacks. If some are nowhere, it ends by
   naming their files: copy them to `/data/photos/` from another backup,
   if there's one. It refuses if it finds the database in use, which it
   can't always tell; if that one is too broken to ask, put `-force`
   before the file's name.
3. Start it again with `docker compose up -d niuet` (`start` would bring
   back the image it had), check that `docker
   ps` shows it healthy, and open the app.

A snapshot brings back the connections it had: if one was disconnected
since, disconnect it again in Settings. An assistant that renewed its
access since the snapshot, as one in use does now and then, will ask to
connect again: disconnect the one Settings lists and connect it anew.

If you want the replaced database back, change over within a day: photos
added since the snapshot are deleted after that.

Niuet never removes the `replaced-*` folders; delete them once you're
happy with the restore.

## Taking everything out

Settings, Export downloads a zip that needs no app to read: recipes with
every version and cook, the kitchen, lists and notes as Markdown, the
photos, and all of it as JSON. Photos that were taken away aren't in it.
The same from the server, with the app running:

```
docker compose exec -T niuet niuet export > niuet.zip
```

It's for reading or moving elsewhere, not a backup: only a snapshot can be
restored.

## Health

Docker calls `niuet healthcheck`, which asks `/healthz`. It fails when the
database doesn't answer, the newest snapshot is older than
`NIUET_HEALTH_BACKUP_HOURS`, photos as old as that aren't in the backup
folder, or the data or backup folder's disk is short of room
(`NIUET_HEALTH_MIN_FREE_MB`). For an hour after it starts it says nothing of
the backups, so that a late one can be made first. The answer names the
check, and the app's log says why. A restart doesn't fix the disk or whatever keeps
backups from being made, so alert on the state rather than restarting on it.
