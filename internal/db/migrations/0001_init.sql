-- The app's own tables. Each section's tables come in later migrations,
-- prefixed with its name (cooking_, notes_). docs/schema.md describes
-- them all in plain words.
--
-- Conventions:
-- - Everything belongs to the one household: no table is scoped by user.
-- - Times are UTC, YYYY-MM-DDTHH:MM:SSZ. Dates people enter are TEXT:
--   YYYY, YYYY-MM or YYYY-MM-DD.
-- - Booleans are INTEGER 0/1. JSON is TEXT, checked with json_valid.
-- - Every write to an audited table belongs to an action and is recorded
--   in change_log by triggers that internal/db/audit.go generates from
--   the schema after each migration. Audited tables have an
--   id INTEGER PRIMARY KEY AUTOINCREMENT, so that no ID is given out
--   twice, and rows are really deleted: the log keeps what an undo needs
--   to bring them back.

-- Marks the file as a Niuet database (see db.ApplicationID).
PRAGMA application_id = 1313428820;

-- The people of the household, by their Tailscale login. The columns
-- kit/oauth reads (id, auth_subject, display_name, locale) keep the names
-- it expects.
CREATE TABLE users (
    id           INTEGER PRIMARY KEY,
    display_name TEXT NOT NULL CHECK (display_name <> ''),
    auth_subject TEXT NOT NULL UNIQUE COLLATE NOCASE, -- Tailscale login
    locale       TEXT,                                -- NULL: from Accept-Language
    theme        TEXT CHECK (theme IN ('light', 'dark')), -- NULL: the device's
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
) STRICT;

-- Remote MCP access (kit/oauth, which says what each table is for).
-- Tokens and codes are stored as SHA-256 hashes only.
CREATE TABLE oauth_clients (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL,
    redirect_uris TEXT NOT NULL CHECK (json_valid(redirect_uris)),
    created_at    TEXT NOT NULL
) STRICT;

CREATE TABLE oauth_grants (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users(id),
    client_id  TEXT REFERENCES oauth_clients(id), -- NULL: a token
    name       TEXT,                              -- a token's name, as typed
    token_tail TEXT,                              -- a token's last four characters
    scope      TEXT NOT NULL,
    resource   TEXT NOT NULL,                     -- the MCP URL tokens are bound to
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,                     -- '9999-12-31T23:59:59Z': no end
    used_at    TEXT,
    revoked_at TEXT,
    revoked_by TEXT CHECK (revoked_by IN ('user', 'operator', 'client', 'reuse', 'access')),
    deleted_at TEXT,                              -- no longer listed; kept for its actions
    CHECK ((client_id IS NULL) = (name IS NOT NULL)),
    CHECK ((client_id IS NULL) = (token_tail IS NOT NULL))
) STRICT;
CREATE INDEX oauth_grants_user ON oauth_grants(user_id);

CREATE TABLE oauth_codes (
    hash           TEXT PRIMARY KEY,
    client_id      TEXT NOT NULL REFERENCES oauth_clients(id),
    user_id        INTEGER NOT NULL REFERENCES users(id),
    redirect_uri   TEXT NOT NULL,
    code_challenge TEXT NOT NULL,
    scope          TEXT NOT NULL,
    resource       TEXT NOT NULL,
    lifetime       TEXT NOT NULL CHECK (lifetime IN ('30d', '90d', '1y', 'none')),
    expires_at     TEXT NOT NULL,
    grant_id       INTEGER REFERENCES oauth_grants(id),
    UNIQUE (client_id, code_challenge)
) STRICT;

CREATE TABLE oauth_tokens (
    hash       TEXT PRIMARY KEY,
    grant_id   INTEGER NOT NULL REFERENCES oauth_grants(id),
    kind       TEXT NOT NULL CHECK (kind IN ('access', 'refresh')),
    expires_at TEXT NOT NULL,
    used_at    TEXT
) STRICT;
CREATE INDEX oauth_tokens_grant ON oauth_tokens(grant_id);
CREATE INDEX oauth_tokens_expires ON oauth_tokens(expires_at);

-- One thing someone did: saved a recipe, ticked an item. Undoing it is an
-- action too, so an undo can itself be undone.
CREATE TABLE actions (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id   INTEGER REFERENCES users(id),        -- NULL: the app itself (an import)
    grant_id  INTEGER REFERENCES oauth_grants(id), -- the assistant it was done through; NULL: the app
    kind      TEXT NOT NULL,                       -- what was done, e.g. 'recipe.edit'; 'undo:recipe.edit' for its undo
    subject   TEXT NOT NULL,                       -- to what: a title, as it was then
    at        TEXT NOT NULL,
    undoes    INTEGER REFERENCES actions(id),
    undone_by INTEGER REFERENCES actions(id),      -- the undo in force
    CHECK (grant_id IS NULL OR user_id IS NOT NULL)
) STRICT;
CREATE INDEX actions_grant ON actions(grant_id, id) WHERE grant_id IS NOT NULL;

-- The action whose transaction is running, in the one row house.Do
-- writes and removes: the audit triggers stamp it on every change, and a
-- write outside an action fails.
CREATE TABLE current_action (
    id INTEGER NOT NULL
) STRICT;

-- What each action wrote, row by row.
CREATE TABLE change_log (
    id         INTEGER PRIMARY KEY,
    action_id  INTEGER NOT NULL REFERENCES actions(id),
    table_name TEXT NOT NULL,
    row_id     INTEGER NOT NULL,
    op         TEXT NOT NULL CHECK (op IN ('insert', 'update', 'delete')),
    before     TEXT CHECK (before IS NULL OR json_valid(before)),
    after      TEXT CHECK (after IS NULL OR json_valid(after)),
    CHECK ((op = 'insert') = (before IS NULL)),
    CHECK ((op = 'delete') = (after IS NULL))
) STRICT;
CREATE INDEX change_log_action ON change_log(action_id);
CREATE INDEX change_log_row ON change_log(table_name, row_id);
