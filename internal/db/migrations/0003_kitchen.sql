-- Cooking: what the household likes, has and does, which whoever suggests
-- a recipe should know. Each thing is found by its name, so there's one
-- row for one name.

CREATE TABLE cooking_tastes (
    id       INTEGER PRIMARY KEY,
    user_id  INTEGER REFERENCES users(id), -- NULL: the whole household's
    strength TEXT NOT NULL CHECK (strength IN ('never', 'avoid', 'loves')), -- avoid: unless they ask for it
    subject  TEXT NOT NULL CHECK (subject <> ''), -- "raw onion"
    note     TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE UNIQUE INDEX cooking_tastes_subject ON cooking_tastes(coalesce(user_id, 0), subject COLLATE NOCASE);

-- What's usually in the kitchen. What isn't listed isn't there, but for
-- fresh food, which nobody writes down.
CREATE TABLE cooking_stock (
    id       INTEGER PRIMARY KEY,
    name     TEXT NOT NULL UNIQUE COLLATE NOCASE CHECK (name <> ''),
    category TEXT NOT NULL DEFAULT '', -- as typed: "Spices"
    tier     TEXT NOT NULL CHECK (tier IN ('always', 'usually', 'sometimes')),
    note     TEXT NOT NULL DEFAULT '',
    out      INTEGER NOT NULL DEFAULT 0 CHECK (out IN (0, 1)) -- 1: none right now, whatever its tier
) STRICT;

CREATE TABLE cooking_equipment (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE COLLATE NOCASE CHECK (name <> ''),
    have INTEGER NOT NULL CHECK (have IN (0, 1)), -- 0: worth knowing they don't
    note TEXT NOT NULL DEFAULT ''
) STRICT;

-- How things are done here: batch sizes, lunch boxes, how an assistant
-- should answer.
CREATE TABLE cooking_house_notes (
    id    INTEGER PRIMARY KEY,
    topic TEXT NOT NULL UNIQUE COLLATE NOCASE CHECK (topic <> ''),
    text  TEXT NOT NULL CHECK (text <> '')
) STRICT;
