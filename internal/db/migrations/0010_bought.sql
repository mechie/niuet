-- The tick on a list that had it there again, for as long as nothing else
-- has said whether there's any: taking that one back puts it out again. It's
-- the lists' name for the tick, which the kitchen only compares.
ALTER TABLE cooking_stock ADD COLUMN bought TEXT;
