-- Lists in the order they're ticked in, trip after trip.
ALTER TABLE lists_lists ADD COLUMN shop_order INTEGER NOT NULL DEFAULT 0 CHECK (shop_order IN (0, 1)); -- 0: as added

-- When things were ticked, which says where in a shop they are. The items
-- themselves are cleared, and what the history knows of them is forgotten.
CREATE TABLE lists_walked (
    item_id INTEGER NOT NULL, -- also of one that's gone, so not a reference
    list_id INTEGER NOT NULL, -- likewise: undoing its deletion finds its order again
    folded  TEXT NOT NULL, -- what the item said, as its words.Key
    user_id INTEGER, -- NULL: the app itself
    at      TEXT NOT NULL, -- the item's ticked_at
    PRIMARY KEY (item_id, at)
) STRICT, WITHOUT ROWID;
CREATE INDEX lists_walked_list ON lists_walked(list_id, folded, at);

-- Triggers, so that undoing a tick unlearns it too. The last eight times
-- are plenty to go by, and a deleted list's go once nothing can bring it
-- back (the days an undo lasts are 180 unless set).
CREATE TRIGGER lists_walk AFTER UPDATE OF ticked_at ON lists_items WHEN OLD.ticked_at IS NULL AND NEW.ticked_at IS NOT NULL BEGIN
    INSERT INTO lists_walked (item_id, list_id, folded, user_id, at) VALUES (NEW.id, NEW.list_id, NEW.folded, NEW.ticked_by, NEW.ticked_at)
        ON CONFLICT DO NOTHING;
    DELETE FROM lists_walked WHERE list_id = NEW.list_id AND folded = NEW.folded
        AND at < (SELECT at FROM lists_walked WHERE list_id = NEW.list_id AND folded = NEW.folded ORDER BY at DESC LIMIT 1 OFFSET 7);
    DELETE FROM lists_walked WHERE list_id NOT IN (SELECT id FROM lists_lists) AND at < strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-200 days');
END;
-- Within the hour it's a tap taken back; later, the thing is needed again,
-- and it was there all the same.
CREATE TRIGGER lists_unwalk AFTER UPDATE OF ticked_at ON lists_items WHEN OLD.ticked_at IS NOT NULL AND NEW.ticked_at IS NULL BEGIN
    DELETE FROM lists_walked WHERE item_id = OLD.id AND at = OLD.ticked_at
        AND (SELECT unixepoch(a.at) FROM current_action c JOIN actions a ON a.id = c.id) - unixepoch(at) < 3600;
END;
