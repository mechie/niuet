-- The item of a list whose tick had it there again, for as long as nothing
-- else has said whether there's any: unticking that one puts it out again.
-- It's lists_items.id, without a foreign key: the kitchen doesn't know the
-- lists, and an item that's gone can come back with Undo.
ALTER TABLE cooking_stock ADD COLUMN bought INTEGER;
