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
    seen    TEXT NOT NULL, -- when that got here: later, if it was ticked without signal
    PRIMARY KEY (item_id, at)
) STRICT, WITHOUT ROWID;
CREATE INDEX lists_walked_list ON lists_walked(list_id, at);

-- Triggers, so that undoing a tick unlearns it too. A tick is let go of
-- once it's too old to count (walked in internal/lists/walk.go), and a
-- deleted list's are once nothing can bring the list back.
CREATE TRIGGER lists_walk AFTER UPDATE OF ticked_at ON lists_items WHEN OLD.ticked_at IS NULL AND NEW.ticked_at IS NOT NULL BEGIN
    INSERT INTO lists_walked (item_id, list_id, folded, user_id, at, seen)
        SELECT NEW.id, NEW.list_id, NEW.folded, NEW.ticked_by, NEW.ticked_at, a.at FROM current_action c JOIN actions a ON a.id = c.id
        WHERE true ON CONFLICT DO NOTHING;
    DELETE FROM lists_walked WHERE at < strftime('%Y-%m-%dT%H:%M:%fZ', NEW.ticked_at, '-500 days')
        OR list_id NOT IN (SELECT id FROM lists_lists)
            AND NOT EXISTS (SELECT 1 FROM change_log WHERE table_name = 'lists_lists' AND row_id = list_id AND op = 'delete');
END;
-- Within the hour it's a tap taken back; later, the thing is needed again,
-- and it was there all the same, unless it's the tick itself that's undone,
-- also after it was redone.
CREATE TRIGGER lists_unwalk AFTER UPDATE OF ticked_at ON lists_items WHEN OLD.ticked_at IS NOT NULL AND NEW.ticked_at IS NULL BEGIN
    DELETE FROM lists_walked WHERE item_id = OLD.id AND at = OLD.ticked_at
        AND EXISTS (SELECT 1 FROM current_action c JOIN actions a ON a.id = c.id
            WHERE unixepoch(coalesce(a.made_at, a.at)) - unixepoch(OLD.ticked_at) < 3600
                OR OLD.tick IN (WITH RECURSIVE undone(id) AS (SELECT a.undoes UNION ALL SELECT u.undoes FROM undone JOIN actions u ON u.id = undone.id)
                    SELECT id FROM undone));
END;
