-- Photos on notes, of the note and not of one of its versions. The
-- pictures are files, in the photos folder (internal/photos).

CREATE TABLE notes_photos (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    note_id    INTEGER NOT NULL REFERENCES notes_notes(id),
    file       TEXT NOT NULL UNIQUE CHECK (file <> ''), -- its name in the folder
    width      INTEGER NOT NULL CHECK (width > 0),
    height     INTEGER NOT NULL CHECK (height > 0),
    caption    TEXT NOT NULL DEFAULT '',
    user_id    INTEGER REFERENCES users(id), -- who added it
    created_at TEXT NOT NULL
) STRICT;
CREATE INDEX notes_photos_note ON notes_photos(note_id);
