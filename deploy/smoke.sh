#!/bin/sh
# Smoke test of a built image, as docs/self-hosting.md deploys and restores it:
# fresh named volumes, the image's own user, socket and healthcheck. CI's
# image job runs it on every build; by hand: sh deploy/smoke.sh IMAGE, with
# python3 there too.
set -eu

image=${1:?usage: sh deploy/smoke.sh IMAGE}
name=niuet-smoke-$$
vols="-v $name-data:/data -v $name-backups:/backups -v $name-run:/run/niuet -v $name-mcp:/run/niuet-mcp"
# As compose.example.yml runs it.
flags="--network none --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges:true --memory 128m"
copy=$(mktemp)
# As compose-mcp.example.yml sets it.
mcp="-e NIUET_MCP_ADDR=unix:/run/niuet-mcp/mcp.sock -e NIUET_MCP_URL=https://niuet-mcp.example.ts.net -e NIUET_APP_URL=https://niuet.example.ts.net"
migrations=$(ls "$(dirname "$0")/../internal/db/migrations" | grep -c '\.sql$')

cleanup() {
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker volume rm "$name-data" "$name-backups" "$name-run" "$name-mcp" >/dev/null 2>&1 || true
	rm -f "$copy"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM # sh may not run the one above when a signal ends it

fail() {
	echo "smoke: $*" >&2
	docker logs "$name" >&2 2>&1 || true
	exit 1
}

# healthy waits for the app to answer its healthcheck (over the socket).
healthy() {
	i=0
	until docker exec "$name" niuet healthcheck >/dev/null 2>&1; do
		i=$((i + 1))
		[ "$i" -lt 30 ] || fail "not healthy after 30 tries"
		sleep 1
	done
}

# shellcheck disable=SC2086 # $vols, $flags and $mcp are several flags
docker run -d --name "$name" $vols $flags $mcp -e NIUET_ALLOWED_LOGINS=smoke@example.com -e TZ=Europe/Madrid "$image" >/dev/null
healthy
echo "smoke: healthy"

[ "$(docker inspect -f '{{.Config.User}}' "$name")" = "nonroot:nonroot" ] || fail "not running as nonroot"
docker exec "$name" niuet sql "SELECT max(version) AS v FROM schema_migrations" | grep -qx "$migrations" ||
	fail "not migrated to version $migrations"
# TZ applies: the nightly snapshot is scheduled in the zone's time, once
# the one taken at startup is done.
i=0
until next=$(docker logs "$name" 2>&1 | grep '"snapshot: next run"'); do
	i=$((i + 1))
	[ "$i" -lt 30 ] || fail "no nightly snapshot scheduled after 30s"
	sleep 1
done
echo "$next" | python3 -c 'import datetime, json, sys, zoneinfo
at = datetime.datetime.fromisoformat(json.load(sys.stdin)["at"])
there = at.astimezone(zoneinfo.ZoneInfo("Europe/Madrid"))
sys.exit(at.utcoffset() != there.utcoffset())' || fail "the nightly snapshot isn't scheduled in TZ's time"
echo "smoke: migrated to $migrations, TZ applied"

# A snapshot, as the image's user, into the backups volume.
out=$(docker exec "$name" niuet snapshot) || fail "snapshot"
snap=$(echo "$out" | head -n 1)
case "$snap" in /backups/niuet-*.sqlite3) ;; *) fail "snapshot: $snap" ;; esac
# The snapshot gets something that the database doesn't have, to tell them
# apart once it's restored.
docker cp -q "$name:$snap" "$copy"
python3 -c 'import sqlite3, sys
db = sqlite3.connect(sys.argv[1])
db.execute("CREATE TABLE smoke(x)")
db.execute("INSERT INTO smoke VALUES (?)", ("from the snapshot",))
db.commit()
db.close()' "$copy"
chmod 644 "$copy"
docker cp -q "$copy" "$name:$snap"

# SIGTERM stops it cleanly.
docker stop -t 20 "$name" >/dev/null
[ "$(docker inspect -f '{{.State.ExitCode}}' "$name")" = 0 ] || fail "exit code $(docker inspect -f '{{.State.ExitCode}}' "$name") after SIGTERM"

# Restore with a one-off container on the same volumes, as docs/self-hosting.md
# says, then start again on the restored database.
# shellcheck disable=SC2086
docker run --rm $vols $flags "$image" restore "$(basename "$snap")" || {
	echo "smoke: restore" >&2 # it said why itself, not the app's log
	exit 1
}
docker start "$name" >/dev/null
healthy
docker exec "$name" niuet sql "SELECT x FROM smoke" | grep -qx "from the snapshot" || fail "the database isn't the snapshot's"
echo "smoke: snapshot, clean stop, restore and restart ok ($(docker exec "$name" niuet version))"
