-- Cooking: what's in a recipe that someone may have to know of. Its icons
-- are words the app knows ("gluten"), or the ID of one of the house's own.
CREATE TABLE cooking_icons (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    name    TEXT NOT NULL COLLATE NOCASE CHECK (name <> ''),
    folded  TEXT NOT NULL UNIQUE CHECK (folded <> ''), -- the name's words.Key
    drawing TEXT NOT NULL,
    words   TEXT NOT NULL CHECK (json_type(words) = 'array') -- what else to look for in ingredients
) STRICT;

-- The app's own icons that this house doesn't need.
CREATE TABLE cooking_hidden_icons (
    id   INTEGER PRIMARY KEY AUTOINCREMENT,
    icon TEXT NOT NULL UNIQUE
) STRICT;

-- What a person or an assistant said of a version. What nobody has said
-- anything of goes by the ingredients' words, which aren't kept.
CREATE TABLE cooking_contains (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    revision_id INTEGER NOT NULL REFERENCES cooking_revisions(id),
    icon        TEXT NOT NULL,
    says        TEXT NOT NULL CHECK (says IN ('maybe', 'yes', 'no')), -- maybe: an assistant's, for a person to check
    because     TEXT NOT NULL DEFAULT '', -- the ingredient
    UNIQUE (revision_id, icon)
) STRICT;

-- 1: a person has checked what's in it.
ALTER TABLE cooking_revisions ADD COLUMN checked INTEGER NOT NULL DEFAULT 0 CHECK (checked IN (0, 1));
