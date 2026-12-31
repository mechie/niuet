-- Photos of recipes and of cooks. The pictures are files, in the photos
-- folder (internal/photos).

CREATE TABLE cooking_photos (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id  INTEGER NOT NULL REFERENCES cooking_recipes(id),
    cook_id    INTEGER REFERENCES cooking_cooks(id), -- the cook of that recipe it's of; NULL: none
    file       TEXT NOT NULL UNIQUE CHECK (file <> ''), -- its name in the folder
    width      INTEGER NOT NULL CHECK (width > 0),
    height     INTEGER NOT NULL CHECK (height > 0),
    caption    TEXT NOT NULL DEFAULT '',
    user_id    INTEGER REFERENCES users(id), -- who added it
    created_at TEXT NOT NULL
) STRICT;
CREATE INDEX cooking_photos_recipe ON cooking_photos(recipe_id);
CREATE INDEX cooking_photos_cook ON cooking_photos(cook_id);

-- The one shown in place of the recipe's drawing; NULL: the drawing.
ALTER TABLE cooking_recipes ADD COLUMN cover_id INTEGER REFERENCES cooking_photos(id);
-- 1: the drawing was picked over the photos, so a new one leaves it.
ALTER TABLE cooking_recipes ADD COLUMN drawn INTEGER NOT NULL DEFAULT 0 CHECK (drawn IN (0, 1));
