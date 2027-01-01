# Schema

What each table holds. The migrations in `internal/db/migrations` are the
source of truth, and say more in their comments.

Times are UTC text, `YYYY-MM-DDTHH:MM:SSZ`; dates people enter are
`YYYY`, `YYYY-MM` or `YYYY-MM-DD`. There's one household, so no table says
whose a row is; names on things say who did them. A section's tables start
with its name. Where changes can be undone, a row's ID is never given to
another, so a deleted one can come back.

## The app's

| Table | Holds |
| --- | --- |
| `users` | the people, by Tailscale login, with their language and theme |
| `actions` | everything someone did: who, through which assistant (`grant_id`), what (`kind`, `subject`), when (`made_at` too, if it waited on a phone without signal), and what undid it |
| `change_log` | the rows each action wrote, as JSON before and after, for as long as it can be undone (`NIUET_UNDO_DAYS`) |
| `push_devices` | the browsers that get notifications, each with the address its maker's service gave it |
| `push_messages` | notifications to send at `at`, or to try again then, until `until`; one with a `tag` takes the place of the last |
| `push_key` | the app's key, with which it signs what it sends; every device was signed up with it |
| `version_numbers` | the highest number given to a version of a recipe or a note, also if it was undone |
| `current_action` | the action being written; empty between transactions |
| `oauth_clients`, `oauth_grants`, `oauth_codes`, `oauth_tokens` | assistants' connections; tokens and codes only as hashes |
| `schema_migrations` | which migrations have run |

An action that undoes another has `undoes`, and the other's `kind` after
`undo:` (or `redo:`, when what it undid was itself an undo); the other's `undone_by` points
back while the undo stands.

```sql
-- What changed lately, and who changed it
SELECT a.at, u.display_name, a.kind, a.subject
FROM actions a LEFT JOIN users u ON u.id = a.user_id
ORDER BY a.id DESC LIMIT 20;
```

## Cooking

| Table | Holds |
| --- | --- |
| `cooking_recipes` | a recipe; its `id` is its number ("R4"). Its title, status, source, the words its drawing is made from (`dish_*`), and the photo shown instead (`cover_id`; `drawn`: the drawing was picked over its photos) |
| `cooking_tags` | a recipe's tags, each of a kind |
| `cooking_revisions` | every version of a recipe: what it makes, its times, steps (a JSON array) and tips, who wrote it and why, and whether a person has `checked` what's in it. The current one has the highest `number` |
| `cooking_ingredients` | a version's ingredients. `amount` is as written; `low`, `high` and `unit` are what it says, when it's a number |
| `cooking_contains` | what a version has that there's an icon for. `icon` is the app's code for it, or the `id` of a `cooking_icons`; `says` is `maybe` (an assistant's suggestion, or said of an earlier version), `yes` or `no`, which a person says; `because` is where it is. What its ingredients' names alone suggest isn't stored |
| `cooking_icons` | the house's own icons. `words` is what else it's called in ingredients, a JSON array |
| `cooking_hidden_icons` | the app's icons that nobody here needs |
| `cooking_cooks` | one time someone made a recipe, from the exact version they used |
| `cooking_cook_people` | who cooked it |
| `cooking_ratings` | what each person thought of a cook, from 1 to 10: half stars, so 7 is ★3.5 |
| `cooking_recipe_notes` | comments on a recipe that aren't about one cook |
| `cooking_photos` | photos of a recipe, or of one cook of it (`cook_id`). `file` is its name in the data folder's `photos/`, where a small square copy ends in `-t.jpg` |
| `cooking_guests` | who visits, by name, for their tastes |
| `cooking_tastes` | what someone, a guest (`guest_id`) or, with neither, the whole household never eats, avoids unless they ask for it, or loves |
| `cooking_stock` | what the kitchen has always, usually or sometimes; `out` is 1 when there's none right now; `bought` is the tick on a list (its item and action) that had it there again, if nothing has said otherwise since |
| `cooking_equipment` | tools the kitchen has, or that it's worth knowing it doesn't |
| `cooking_house_notes` | how things are done here, by topic |

Tastes, guests, stock, equipment and house notes are found by name. `folded` is
the name without accents, capitals or punctuation, and unique (a taste's,
for its person).

A version is never edited: a change adds one, whose `previous_id` is the
one before, and going back to an old one adds a copy of it, whose
`restores_id` says which. Undoing one leaves a gap: its number isn't used
again.

Units are codes (`internal/cooking/amount`), which the interface
translates; what people write stays as they wrote it.

```sql
-- How each version of recipe 4 went
SELECT v.number, v.reason, c.cooked_on, u.display_name, g.score / 2.0 AS stars
FROM cooking_revisions v
LEFT JOIN cooking_cooks c ON c.revision_id = v.id
LEFT JOIN cooking_ratings g ON g.cook_id = c.id
LEFT JOIN users u ON u.id = g.user_id
WHERE v.recipe_id = 4 ORDER BY v.number, c.cooked_on;
```

## Lists

| Table | Holds |
| --- | --- |
| `lists_lists` | a list, in use or archived. Its number is never given out twice, and `folded` keeps its name unique, as in the kitchen; an item's, what it says, on its list. With `shop_order` it goes in the order `lists_walked` teaches |
| `lists_items` | what's on it, in the order of `position`; `ticked_at` is empty while it's to do, and has milliseconds (`…:SS.000Z`), as several are ticked in a second. Those ticked show after the rest, the last one ticked first. `tick` is the action that last ticked it. `added_by` is who added it, or put it back after it was ticked, and `put` the action that put it there because the house ran out of it |
| `lists_said` | when an item was last said to be needed or done though it was already, so that what a phone without signal did before that, and sends later, doesn't change it |
| `lists_walked` | when things were ticked, for some 500 days, also of items cleared since. Triggers keep it, so undoing a tick unlearns it, and what a deleted list taught goes once the deletion can't be undone |
| `lists_received` | the keys phones gave what they've added, so that one sent again because its answer was lost isn't added twice |
| `lists_reminders` | when an item is to be done: `day`, the next, at `time` where `zone` is (empty: the server's). With `every` of `unit` it's again after that long, counted from the day it's ticked, or on its own days if `fixed`; a ticked item's `day` is when it goes back on the list. `user_id` is who's told, empty for everyone |
| `lists_told` | the last moment each reminder was told of |

```sql
-- What's still to do, list by list
SELECT l.name, i.text
FROM lists_lists l JOIN lists_items i ON i.list_id = l.id
WHERE NOT l.archived AND i.ticked_at IS NULL
ORDER BY l.id, i.position;
```

## Notes

| Table | Holds |
| --- | --- |
| `notes_notes` | a note: its paper's colour, and whether it's pinned or archived. Its `id` is its number, never given out twice |
| `notes_versions` | what it said each time it was changed, title included, and who wrote it. The current one has the highest `number` |
| `notes_photos` | its photos, whatever the version, kept as those of recipes are |

```sql
-- Every note as it is now
SELECT n.id, v.title, v.text
FROM notes_notes n JOIN notes_versions v ON v.note_id = n.id
WHERE NOT EXISTS (SELECT 1 FROM notes_versions WHERE previous_id = v.id);
```
