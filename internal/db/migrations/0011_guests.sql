-- Cooking: people who visit, for what they don't eat. They aren't users:
-- all there is to them is a name and their tastes.
CREATE TABLE cooking_guests (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    name   TEXT NOT NULL COLLATE NOCASE CHECK (name <> ''),
    folded TEXT NOT NULL UNIQUE CHECK (folded <> '') -- the name's words.Key, by which they're found
) STRICT;

-- A taste is of a person, of a guest, or (neither) of the whole household.
ALTER TABLE cooking_tastes ADD COLUMN guest_id INTEGER REFERENCES cooking_guests(id) CHECK (guest_id IS NULL OR user_id IS NULL);
DROP INDEX cooking_tastes_subject;
CREATE UNIQUE INDEX cooking_tastes_subject ON cooking_tastes(coalesce(user_id, 0), coalesce(guest_id, 0), folded);
