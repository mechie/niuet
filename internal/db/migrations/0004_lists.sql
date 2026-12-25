-- Lists: shared ones, such as the shopping. A list lives on once
-- everything on it is done, for the next time.

-- IDs are never given out twice, here or for the items: a phone that was
-- offline may still send a tick for one that's gone.
CREATE TABLE lists_lists (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    name     TEXT NOT NULL COLLATE NOCASE CHECK (name <> ''),
    folded   TEXT NOT NULL UNIQUE CHECK (folded <> ''), -- the name's words.Key, by which it's found
    archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1))
) STRICT;

CREATE TABLE lists_items (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    list_id   INTEGER NOT NULL REFERENCES lists_lists(id),
    text      TEXT NOT NULL CHECK (text <> ''),
    folded    TEXT NOT NULL CHECK (folded <> ''), -- its words.Key, by which it's found
    position  INTEGER NOT NULL, -- in the list, lowest first
    added_by  INTEGER REFERENCES users(id), -- or put back; NULL: the app itself
    ticked_at TEXT, -- to the millisecond, for their order; NULL: still to do
    ticked_by INTEGER REFERENCES users(id),
    put       INTEGER REFERENCES actions(id), -- that put it here because the house ran out of it
    UNIQUE (list_id, folded),
    CHECK (ticked_by IS NULL OR ticked_at IS NOT NULL)
) STRICT;
CREATE INDEX lists_items_list ON lists_items(list_id, position);
