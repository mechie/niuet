-- When what waited on a phone without signal was done, if that's before it
-- arrived (at): what's sent later is in the order it was done in.
ALTER TABLE actions ADD COLUMN made_at TEXT;

-- When an item was last said to be needed, as ticked_at says when it was
-- last said to be done.
ALTER TABLE lists_items ADD COLUMN wanted_at TEXT NOT NULL DEFAULT '';
