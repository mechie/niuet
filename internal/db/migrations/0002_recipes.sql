-- Cooking: recipes, their versions, and how each cook of them went. The
-- rules these can't state are in internal/cooking.

-- A recipe's ID is its number, which people use ("R4").
CREATE TABLE cooking_recipes (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    title  TEXT NOT NULL CHECK (title <> ''),
    status TEXT NOT NULL CHECK (status IN ('queued', 'keeper', 'to_retry', 'archived')),
    source TEXT NOT NULL DEFAULT '', -- a link, or where it came from in words
    -- The words its drawing is made from (cooking.Dish); all NULL: a
    -- plain plate.
    dish_vessel   TEXT,
    dish_food     TEXT,
    dish_colour   TEXT,
    dish_toppings TEXT CHECK (json_valid(dish_toppings)), -- an array
    CHECK ((dish_vessel IS NULL) = (dish_food IS NULL)
        AND (dish_vessel IS NULL) = (dish_colour IS NULL)
        AND (dish_vessel IS NULL) = (dish_toppings IS NULL))
) STRICT;

-- A recipe's text at one point: a change adds one and never edits one.
-- The current one has the highest number.
CREATE TABLE cooking_revisions (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id  INTEGER NOT NULL REFERENCES cooking_recipes(id),
    number     INTEGER NOT NULL CHECK (number > 0), -- from 1; an undone one's isn't used again
    -- The one before it, so that one can't be undone from under it, nor
    -- brought back once another took its place.
    previous_id INTEGER REFERENCES cooking_revisions(id),
    restores_id INTEGER REFERENCES cooking_revisions(id), -- the earlier one it is a copy of
    -- What it makes: a number or a range of servings, or of yield_unit
    -- ("muffins"). NULL: not said.
    yield_low  REAL CHECK (yield_low > 0),
    yield_high REAL CHECK (yield_high > yield_low),
    yield_unit TEXT NOT NULL DEFAULT '', -- as typed; '': servings
    active_minutes INTEGER CHECK (active_minutes > 0),
    total_minutes  INTEGER CHECK (total_minutes > 0),
    steps      TEXT NOT NULL CHECK (json_type(steps) = 'array'), -- of texts
    tips       TEXT NOT NULL DEFAULT '',
    author_id  INTEGER REFERENCES users(id),
    reason     TEXT NOT NULL DEFAULT '', -- why it changed, in a line
    created_at TEXT NOT NULL,
    UNIQUE (recipe_id, number),
    CHECK ((number = 1) = (previous_id IS NULL)),
    CHECK (yield_low IS NOT NULL OR (yield_high IS NULL AND yield_unit = ''))
) STRICT;
CREATE UNIQUE INDEX cooking_revisions_previous ON cooking_revisions(previous_id);
CREATE INDEX cooking_revisions_restores ON cooking_revisions(restores_id);

CREATE TABLE cooking_ingredients (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    revision_id INTEGER NOT NULL REFERENCES cooking_revisions(id),
    position    INTEGER NOT NULL,
    section     TEXT NOT NULL DEFAULT '', -- the group it's under: "Sauce"
    name        TEXT NOT NULL CHECK (name <> ''),
    amount      TEXT NOT NULL DEFAULT '', -- as written: "1½ cups", "to taste"
    -- What amount says, where it's a number (internal/cooking/amount).
    low         REAL CHECK (low > 0),
    high        REAL CHECK (high > low),
    unit        TEXT NOT NULL DEFAULT '', -- a code; '': a count, or no number
    note        TEXT NOT NULL DEFAULT '', -- "crushed"
    optional    INTEGER NOT NULL DEFAULT 0 CHECK (optional IN (0, 1)),
    -- 1: the amount stays when the recipe is scaled, because of why_fixed.
    fixed       INTEGER NOT NULL DEFAULT 0 CHECK (fixed IN (0, 1)),
    why_fixed   TEXT NOT NULL DEFAULT '',
    UNIQUE (revision_id, position),
    CHECK (low IS NOT NULL OR (high IS NULL AND unit = '')),
    CHECK (fixed = 1 OR why_fixed = '')
) STRICT;

-- One time someone made a recipe, from the exact version they used.
CREATE TABLE cooking_cooks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    revision_id INTEGER NOT NULL REFERENCES cooking_revisions(id),
    cooked_on   TEXT CHECK (cooked_on GLOB '[12][0-9][0-9][0-9]'
        OR cooked_on GLOB '[12][0-9][0-9][0-9]-[01][0-9]'
        OR cooked_on GLOB '[12][0-9][0-9][0-9]-[01][0-9]-[0-3][0-9]'), -- NULL: not known
    changes     TEXT NOT NULL DEFAULT '', -- what they did differently that day
    notes       TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
) STRICT;
CREATE INDEX cooking_cooks_revision ON cooking_cooks(revision_id);

CREATE TABLE cooking_cook_people (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    cook_id INTEGER NOT NULL REFERENCES cooking_cooks(id),
    user_id INTEGER NOT NULL REFERENCES users(id),
    UNIQUE (cook_id, user_id)
) STRICT;

-- What someone thought of a cook, one each.
CREATE TABLE cooking_ratings (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    cook_id INTEGER NOT NULL REFERENCES cooking_cooks(id),
    user_id INTEGER REFERENCES users(id), -- NULL: nobody said whose (an import)
    score   INTEGER NOT NULL CHECK (score BETWEEN 1 AND 10) -- in half stars
) STRICT;
CREATE UNIQUE INDEX cooking_ratings_person ON cooking_ratings(cook_id, coalesce(user_id, 0));

-- Comments on a recipe that aren't about one cook.
CREATE TABLE cooking_recipe_notes (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id  INTEGER NOT NULL REFERENCES cooking_recipes(id),
    user_id    INTEGER REFERENCES users(id),
    text       TEXT NOT NULL CHECK (text <> ''),
    created_at TEXT NOT NULL
) STRICT;
CREATE INDEX cooking_recipe_notes_recipe ON cooking_recipe_notes(recipe_id);

CREATE TABLE cooking_tags (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id INTEGER NOT NULL REFERENCES cooking_recipes(id),
    kind      TEXT NOT NULL CHECK (kind IN ('cuisine', 'equipment', 'diet', 'meal', 'other')),
    name      TEXT NOT NULL CHECK (name <> '') COLLATE NOCASE,
    UNIQUE (recipe_id, name)
) STRICT;
