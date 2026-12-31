-- Notes: what a household wants to remember, on as many pages as it
-- takes.

-- A note's ID is its number, never given out twice.
CREATE TABLE notes_notes (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    colour   TEXT NOT NULL DEFAULT '' CHECK (colour IN ('', 'teal', 'straw')), -- its paper; '': plain
    pinned   INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0, 1)),
    archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1))
) STRICT;

-- What a note said at one point: a change adds one and never edits one.
-- The current one has the highest number.
CREATE TABLE notes_versions (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    note_id     INTEGER NOT NULL REFERENCES notes_notes(id),
    number      INTEGER NOT NULL CHECK (number > 0), -- from 1; an undone one's isn't used again
    -- The one before it, so that one can't be undone from under it, nor
    -- brought back once another took its place.
    previous_id INTEGER REFERENCES notes_versions(id),
    title       TEXT NOT NULL CHECK (title <> ''),
    text        TEXT NOT NULL, -- Markdown, what kit/markdown reads of it
    author_id   INTEGER REFERENCES users(id),
    created_at  TEXT NOT NULL,
    UNIQUE (note_id, number),
    CHECK ((number = 1) = (previous_id IS NULL))
) STRICT;
CREATE UNIQUE INDEX notes_versions_previous ON notes_versions(previous_id);
