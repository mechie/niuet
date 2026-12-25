-- Cooking: what the household likes, has and does, which whoever suggests
-- a recipe should know. Each thing is found by its name, so there's one
-- row for one name: "folded" is the name without accents, capitals or
-- punctuation (words.Key), and unique, which also stops an undo from
-- bringing back a name something else has now.

CREATE TABLE cooking_tastes (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id  INTEGER REFERENCES users(id), -- NULL: the whole household's
    strength TEXT NOT NULL CHECK (strength IN ('never', 'avoid', 'loves')), -- avoid: unless they ask for it
    subject  TEXT NOT NULL CHECK (subject <> ''), -- "raw onion"
    folded   TEXT NOT NULL CHECK (folded <> ''),
    note     TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE UNIQUE INDEX cooking_tastes_subject ON cooking_tastes(coalesce(user_id, 0), folded);

-- What's usually in the kitchen. What isn't listed isn't there, but for
-- fresh food, which nobody writes down.
CREATE TABLE cooking_stock (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    name     TEXT NOT NULL COLLATE NOCASE CHECK (name <> ''),
    folded   TEXT NOT NULL UNIQUE CHECK (folded <> ''),
    category TEXT NOT NULL DEFAULT '', -- as typed: "Spices"
    tier     TEXT NOT NULL CHECK (tier IN ('always', 'usually', 'sometimes')),
    note     TEXT NOT NULL DEFAULT '',
    out      INTEGER NOT NULL DEFAULT 0 CHECK (out IN (0, 1)) -- 1: none right now, whatever its tier
) STRICT;

CREATE TABLE cooking_equipment (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    name   TEXT NOT NULL COLLATE NOCASE CHECK (name <> ''),
    folded TEXT NOT NULL UNIQUE CHECK (folded <> ''),
    have   INTEGER NOT NULL CHECK (have IN (0, 1)), -- 0: worth knowing they don't
    note   TEXT NOT NULL DEFAULT ''
) STRICT;

-- How things are done here: batch sizes, lunch boxes, how an assistant
-- should answer.
CREATE TABLE cooking_house_notes (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    topic  TEXT NOT NULL COLLATE NOCASE CHECK (topic <> ''),
    folded TEXT NOT NULL UNIQUE CHECK (folded <> ''),
    text   TEXT NOT NULL CHECK (text <> '')
) STRICT;
