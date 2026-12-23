// Package db opens Niuet's SQLite database, applies migrations and takes
// snapshots.
package db

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
)

// ApplicationID is written to the database header by the first migration,
// so a snapshot can be recognised as a Niuet database ("NIUT").
const ApplicationID = 0x4e495554

// TimeLayout is how the schema stores times: UTC text, so that times
// compare as strings.
const TimeLayout = "2006-01-02T15:04:05Z"

// Time formats t as the schema stores times.
func Time(t time.Time) string { return t.UTC().Format(TimeLayout) }

// rwParams is the connection setup for the app's own pool. _txlock=immediate
// plus busy_timeout means concurrent writers queue instead of failing with
// SQLITE_BUSY. Pragmas run in order, so busy_timeout comes first: setting
// journal_mode needs a lock and would otherwise fail at once if another
// connection holds one.
const rwParams = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate"

// roParams is the connection setup for read-only access to a live database.
const roParams = "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)"

func dsn(path, params string) string {
	u := url.URL{Scheme: "file", OmitHost: true, Path: path, RawQuery: params}
	return u.String()
}

// Open opens the database read-write, creating it if needed.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	// SQLite's default 0644 would let any account on the host read a new
	// one, as with snapshots (reserve). An empty file is a new database to
	// it, and any trouble making one is for it to report.
	if f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o600); err == nil {
		f.Close()
	}
	db, err := driver.Open(dsn(path, rwParams))
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return db, nil
}

// Optimize refreshes the query planner's statistics (sqlite_stat1) of
// tables that have none or have grown a lot since: without them, SQLite
// may read a whole table to find a few rows. Cheap enough to
// run at startup and daily, as SQLite advises for long-lived processes.
func Optimize(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `PRAGMA optimize=0x10002`)
	return err
}

// OpenReadOnly opens an existing database for queries only. Besides mode=ro
// and query_only, every connection refuses ATTACH (which read-only mode
// still allows, and which can create files or read other databases) and is
// limited by an authorizer to reading.
func OpenReadOnly(ctx context.Context, path string) (*sql.DB, error) {
	db, err := driver.Open(dsn(path, roParams), hardenReadOnly)
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s read-only: %w", path, err)
	}
	return db, nil
}

func hardenReadOnly(c *sqlite3.Conn) error {
	c.Limit(sqlite3.LIMIT_ATTACHED, 0)
	return c.SetAuthorizer(readOnlyAuthorizer)
}

// readOnlyPragmas may be called with an argument on a read-only connection;
// all of them only report. Any other pragma with an argument is a write.
var readOnlyPragmas = map[string]bool{
	"foreign_key_check": true,
	"foreign_key_list":  true,
	"index_info":        true,
	"index_list":        true,
	"index_xinfo":       true,
	"integrity_check":   true,
	"quick_check":       true,
	"table_info":        true,
	"table_list":        true,
	"table_xinfo":       true,
}

// sideEffectPragmas do work even without an argument.
var sideEffectPragmas = map[string]bool{
	"incremental_vacuum": true,
	"optimize":           true,
	"shrink_memory":      true,
	"wal_checkpoint":     true,
}

// readOnlyAuthorizer allows reading tables, calling functions and read-only
// pragmas, and denies everything else (writes, DDL, ATTACH/DETACH, ...).
func readOnlyAuthorizer(action sqlite3.AuthorizerActionCode, name3rd, name4th, _, _ string) sqlite3.AuthorizerReturnCode {
	switch action {
	case sqlite3.AUTH_SELECT, sqlite3.AUTH_READ, sqlite3.AUTH_FUNCTION,
		sqlite3.AUTH_RECURSIVE, sqlite3.AUTH_TRANSACTION, sqlite3.AUTH_SAVEPOINT:
		return sqlite3.AUTH_OK
	case sqlite3.AUTH_PRAGMA:
		name3rd = strings.ToLower(name3rd)
		if sideEffectPragmas[name3rd] {
			return sqlite3.AUTH_DENY
		}
		if name4th == "" || readOnlyPragmas[name3rd] {
			return sqlite3.AUTH_OK
		}
	}
	return sqlite3.AUTH_DENY
}
