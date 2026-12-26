-- The highest number given to a version of a row (a recipe, a note), also
-- when that version was undone and the log no longer remembers it: no other
-- takes its number.
CREATE TABLE version_numbers (
    table_name TEXT NOT NULL, -- the versions'
    parent_id  INTEGER NOT NULL, -- what they're versions of
    highest    INTEGER NOT NULL,
    PRIMARY KEY (table_name, parent_id)
) STRICT;

-- Those undone until now are only in the log.
INSERT INTO version_numbers (table_name, parent_id, highest)
SELECT table_name, coalesce(row ->> 'recipe_id', row ->> 'note_id'), max(row ->> 'number')
FROM (SELECT table_name, coalesce(after, before) AS row FROM change_log
    WHERE table_name IN ('cooking_revisions', 'notes_versions'))
GROUP BY 1, 2;
