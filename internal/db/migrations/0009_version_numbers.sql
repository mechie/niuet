-- The highest number given to a version of a row (a recipe, a note), also
-- when that version was undone and the log no longer remembers it: no other
-- takes its number.
CREATE TABLE version_numbers (
    table_name TEXT NOT NULL, -- the versions'
    parent_id  INTEGER NOT NULL, -- what they're versions of
    highest    INTEGER NOT NULL,
    PRIMARY KEY (table_name, parent_id)
) STRICT;
