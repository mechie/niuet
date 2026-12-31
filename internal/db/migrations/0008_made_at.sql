-- When what waited on a phone without signal was done, if that's before it
-- arrived (at): what's sent later is in the order it was done in.
ALTER TABLE actions ADD COLUMN made_at TEXT;

-- When an item was last said to be needed (ticked is 0) or done (1) though
-- it was already, which changes nothing but what a phone without signal
-- did before that and sends later.
CREATE TABLE lists_said (
    item_id INTEGER NOT NULL, -- also of one that's gone, so not a reference
    ticked  INTEGER NOT NULL CHECK (ticked IN (0, 1)),
    at      TEXT NOT NULL,
    PRIMARY KEY (item_id, ticked)
) STRICT, WITHOUT ROWID;

-- The additions phones have sent, by the key each gave its own: one sent
-- again because its answer was lost, maybe days ago, isn't added twice.
CREATE TABLE lists_received (
    key TEXT PRIMARY KEY
) STRICT, WITHOUT ROWID;
