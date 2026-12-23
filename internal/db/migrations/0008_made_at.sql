-- When what waited on a phone without signal was done, if that's before it
-- arrived (at): what's sent later is in the order it was done in.
ALTER TABLE actions ADD COLUMN made_at TEXT;
