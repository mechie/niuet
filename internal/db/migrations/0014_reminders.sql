-- Notifications: the devices they go to and what's still to be sent.

-- The app's own key, with which it says who it is to the services that
-- carry them. Every device was signed up with it, so it stays.
CREATE TABLE push_key (
    one     INTEGER PRIMARY KEY CHECK (one = 1),
    private TEXT NOT NULL -- P-256, base64url
) STRICT;

CREATE TABLE push_devices (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id  INTEGER NOT NULL REFERENCES users(id),
    endpoint TEXT NOT NULL UNIQUE, -- the address its browser's service gave it
    p256dh   TEXT NOT NULL, -- its public key, and the secret that go into what only it can read
    auth     TEXT NOT NULL,
    origin   TEXT NOT NULL, -- where it reaches the app: https://<host>
    lang     TEXT NOT NULL,
    kind     TEXT NOT NULL CHECK (kind IN ('iphone', 'ipad', 'android', 'computer')),
    added_at TEXT NOT NULL
) STRICT;
CREATE INDEX push_devices_user ON push_devices(user_id);

CREATE TABLE push_messages (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id INTEGER NOT NULL REFERENCES push_devices(id) ON DELETE CASCADE,
    tag       TEXT NOT NULL, -- of what it's about: a later one takes its place
    title     TEXT NOT NULL CHECK (title <> ''),
    body      TEXT NOT NULL,
    path      TEXT NOT NULL, -- of the page it opens
    at        TEXT NOT NULL, -- when it goes, or is tried again
    until     TEXT NOT NULL, -- when it's too late to be of use
    tries     INTEGER NOT NULL DEFAULT 0,
    UNIQUE (device_id, tag)
) STRICT;
CREATE INDEX push_messages_at ON push_messages(at);

-- A date on a list's item. It's audited apart from the item, so that a tick
-- made without signal stands though the date was changed since.
CREATE TABLE lists_reminders (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    item_id INTEGER NOT NULL UNIQUE REFERENCES lists_items(id),
    day     TEXT CHECK (day IS NOT NULL OR ticked_day IS NOT NULL), -- YYYY-MM-DD, the next; a ticked item is to do again then. NULL: it was once, and is done
    ticked_day TEXT, -- the day it had before the item was ticked, for unticking it
    time    TEXT NOT NULL, -- HH:MM
    zone    TEXT NOT NULL, -- whose time it is, e.g. Europe/Madrid; '': the server's
    every   INTEGER NOT NULL CHECK (every >= 0), -- so many units; 0: once
    unit    TEXT NOT NULL CHECK (unit IN ('day', 'week', 'month', 'year')),
    fixed   INTEGER NOT NULL CHECK (fixed IN (0, 1)), -- 1: on those days whenever it's done; 0: counted from the day it's ticked
    since   TEXT NOT NULL, -- the day a fixed one's are counted from, as day, or its 31st would become the 28th for good
    user_id INTEGER REFERENCES users(id) -- who's told; NULL: everyone
) STRICT;

-- The last time each was told of, so that it's told once.
CREATE TABLE lists_told (
    reminder_id INTEGER PRIMARY KEY, -- also of one that's gone, so not a reference
    at          TEXT NOT NULL
) STRICT;
