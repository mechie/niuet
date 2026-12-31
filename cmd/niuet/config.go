package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mechie/niuet/internal/backup"
)

const usage = `usage: niuet <command> [flags]

commands (niuet <command> -h tells more):
  serve        run the app: pages and the nightly snapshot (needs the environment below)
  migrate      apply pending migrations
  snapshot     write a verified snapshot and the new photos to the backup folder,
               and prune old snapshots
  export [-o FILE]
               write everything to a zip to read without Niuet: recipes and notes
               as text, all the data as JSON, and the photos
  import [-check] FILE
               add recipes, with their versions and cooks, and the kitchen from
               a JSON file (-check: only say what it would do)
  sql [-json] [-db FILE] [-timeout D] QUERY
               run one read-only statement and print the rows (-timeout 30s)
  restore [-force] FILE
               replace the database with a snapshot, and bring back missing
               photos (app must be stopped; -force if the database is too
               broken to tell)
  healthcheck  ask the running app's /healthz (the container's healthcheck)
  version      print the version

environment:
  NIUET_DATA_DIR    folder of the database and the photos (default /data)
  NIUET_BACKUP_DIR  folder of the snapshots, and a copy of the photos (default /backups)
  NIUET_ADDR        listen address: unix:/path or host:port (default 127.0.0.1:8080;
                    only loopback, unless NIUET_INSECURE_TCP is set)
  NIUET_INSECURE_TCP  1 to allow a NIUET_ADDR beyond loopback, which lets anyone who
                    can connect come in as any login
  NIUET_ALLOWED_LOGINS  comma-separated Tailscale logins allowed in (default: none)
  NIUET_UNDO_DAYS   for how many days what's done can be undone (default 180; 0: always).
                    After that, what was deleted is gone, photos included
  NIUET_SNAPSHOT_TIME  local time of the nightly snapshot (default 03:30)
  NIUET_HEALTH_BACKUP_HOURS  report unhealthy when the newest snapshot is older (default 36;
                    0: don't check)
  NIUET_HEALTH_MIN_FREE_MB  report unhealthy when the data or backup folder's disk has less
                    free, or no room for a snapshot (default 256; 0: don't check)
  NIUET_MCP_ADDR    listen address of the public side, for assistants, as NIUET_ADDR
                    (default: none can connect)
  NIUET_MCP_URL     the public side's address, https://<host>
  NIUET_APP_URL     the app's own address on the tailnet, https://<host>
  NIUET_MCP_REDIRECT_URIS  comma-separated addresses a sign-in may answer to
                    (default Claude's, https://claude.ai/api/mcp/auth_callback)
  NIUET_LOG_LEVEL   debug, info, warn or error (default info)
  TZ                time zone for snapshots, whose names are in UTC, and for devices
                    that report none (default UTC)
`

type config struct {
	DataDir, BackupDir string
	Addr               string
	AllowedLogins      []string
	UndoDays           int // 0: always
	SnapshotHour       int
	SnapshotMin        int
	LogLevel           slog.Level
	// What /healthz holds against: the newest snapshot's age and free
	// disk space. 0: not checked.
	HealthBackupAge time.Duration
	HealthMinFree   uint64
	// Assistants connect to MCPAddr, which the internet knows as MCPURL,
	// after someone allows them at AppURL. "": none can.
	MCPAddr, MCPURL, AppURL string
	MCPRedirectURIs         []string
}

func (c config) dbPath() string    { return filepath.Join(c.DataDir, "niuet.db") }
func (c config) photosDir() string { return filepath.Join(c.DataDir, "photos") }

func loadConfig(getenv func(string) string) (config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	c := config{
		DataDir:   get("NIUET_DATA_DIR", "/data"),
		BackupDir: get("NIUET_BACKUP_DIR", "/backups"),
		Addr:      get("NIUET_ADDR", "127.0.0.1:8080"),
	}
	hours, err := strconv.Atoi(get("NIUET_HEALTH_BACKUP_HOURS", "36"))
	if err != nil || hours < 0 || hours > 8760 {
		return c, fmt.Errorf("NIUET_HEALTH_BACKUP_HOURS: want a number of hours up to 8760 (a year), 0 to not check")
	}
	c.HealthBackupAge = time.Duration(hours) * time.Hour
	mb, err := strconv.ParseUint(get("NIUET_HEALTH_MIN_FREE_MB", "256"), 10, 32)
	if err != nil {
		return c, fmt.Errorf("NIUET_HEALTH_MIN_FREE_MB: want a number of megabytes, 0 to not check")
	}
	c.HealthMinFree = mb << 20
	if c.UndoDays, err = strconv.Atoi(get("NIUET_UNDO_DAYS", "180")); err != nil || c.UndoDays < 0 || c.UndoDays > 36500 {
		return c, fmt.Errorf("NIUET_UNDO_DAYS: want a number of days up to 36500 (a century), 0 to keep everything")
	}
	c.AllowedLogins = list(getenv("NIUET_ALLOWED_LOGINS"))
	if c.SnapshotHour, c.SnapshotMin, err = backup.ParseClock(get("NIUET_SNAPSHOT_TIME", "03:30")); err != nil {
		return c, fmt.Errorf("NIUET_SNAPSHOT_TIME: %w", err)
	}
	if err := c.LogLevel.UnmarshalText([]byte(get("NIUET_LOG_LEVEL", "info"))); err != nil {
		return c, fmt.Errorf("NIUET_LOG_LEVEL: %w", err)
	}
	if err := checkAddr("NIUET_ADDR", c.Addr); err != nil {
		return c, err
	}
	if c.MCPAddr = get("NIUET_MCP_ADDR", ""); c.MCPAddr != "" {
		c.MCPURL, c.AppURL = get("NIUET_MCP_URL", ""), strings.TrimSuffix(get("NIUET_APP_URL", ""), "/")
		c.MCPRedirectURIs = list(get("NIUET_MCP_REDIRECT_URIS", "https://claude.ai/api/mcp/auth_callback"))
		if err := checkAddr("NIUET_MCP_ADDR", c.MCPAddr); err != nil {
			return c, err
		}
		if sameAddr(c.MCPAddr, c.Addr) {
			return c, fmt.Errorf("NIUET_MCP_ADDR: must not be NIUET_ADDR: the internet reaches one, and must never reach the other")
		}
		if c.MCPURL == "" || c.AppURL == "" {
			return c, fmt.Errorf("NIUET_MCP_ADDR needs NIUET_MCP_URL and NIUET_APP_URL")
		}
	}
	insecure, err := strconv.ParseBool(get("NIUET_INSECURE_TCP", "false"))
	if err != nil {
		return c, fmt.Errorf("NIUET_INSECURE_TCP: want 1 or 0")
	}
	if exposedTCP(c.Addr) && !insecure {
		return c, fmt.Errorf("NIUET_ADDR %s: other machines or containers could connect and sign in as any login; "+
			"use unix:/path (the socket Serve proxies to) or a loopback address, or set NIUET_INSECURE_TCP=1", c.Addr)
	}
	return c, nil
}

// checkAddr checks an address to listen on, which name sets.
func checkAddr(name, addr string) error {
	if path, ok := strings.CutPrefix(addr, "unix:"); ok {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("%s: socket path %q must be absolute", name, path)
		}
	} else if _, port, err := net.SplitHostPort(addr); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	} else if p, err := net.LookupPort("tcp", port); err == nil && p == 0 { // also "", or "00"
		return fmt.Errorf("%s %s: it needs a port, or nobody would know which it got", name, addr)
	} else if _, number := strconv.Atoi(port); err != nil && (number == nil || errors.Is(number, strconv.ErrRange)) {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// sameAddr reports whether two addresses that passed checkAddr are the
// same one, however each is written. All the machine's are, in IPv4 or 6.
func sameAddr(a, b string) bool { return plainAddr(a) == plainAddr(b) }

func plainAddr(addr string) string {
	if path, ok := strings.CutPrefix(addr, "unix:"); ok {
		return "unix:" + filepath.Clean(path)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip = ip.Unmap(); ip.IsUnspecified() {
			host = ""
		} else {
			host = ip.String()
		}
	}
	if p, err := net.LookupPort("tcp", port); err == nil {
		port = strconv.Itoa(p)
	}
	return net.JoinHostPort(host, port)
}

func list(v string) []string {
	var out []string
	for l := range strings.SplitSeq(v, ",") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// exposedTCP reports whether addr is a TCP address other machines or
// containers may reach: any host but a loopback one (an empty host is
// every interface). The app trusts Tailscale-User-Login, so only Serve
// may connect to it.
func exposedTCP(addr string) bool {
	if strings.HasPrefix(addr, "unix:") {
		return false
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return true
	}
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}
