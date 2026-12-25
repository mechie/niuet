package main

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
)

const usage = `usage: niuet <command> [flags]

commands (niuet <command> -h tells more):
  migrate      apply pending migrations
  snapshot     write a verified snapshot to the backup folder and prune old ones
  sql [-json] [-db FILE] [-timeout D] QUERY
               run one read-only statement and print the rows (-timeout 30s)
  restore [-force] FILE
               replace the database with a snapshot (app must be stopped;
               -force if the database is too broken to tell)
  version      print the version

environment:
  NIUET_DATA_DIR    database folder (default /data)
  NIUET_BACKUP_DIR  snapshot folder (default /backups)
  NIUET_LOG_LEVEL   debug, info, warn or error (default info)
  TZ                time zone snapshots' days are counted in (default UTC;
                    their names are always in UTC)
`

type config struct {
	DataDir, BackupDir string
	LogLevel           slog.Level
}

func (c config) dbPath() string { return filepath.Join(c.DataDir, "niuet.db") }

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
	}
	if err := c.LogLevel.UnmarshalText([]byte(get("NIUET_LOG_LEVEL", "info"))); err != nil {
		return c, fmt.Errorf("NIUET_LOG_LEVEL: %w", err)
	}
	return c, nil
}
