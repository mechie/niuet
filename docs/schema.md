# Schema

What each table holds. The migrations in `internal/db/migrations` are the
source of truth, and say more in their comments.

Times are UTC text, `YYYY-MM-DDTHH:MM:SSZ`; dates people enter are
`YYYY`, `YYYY-MM` or `YYYY-MM-DD`. There's one household, so no table says
whose a row is; names on things say who did them. A section's tables start
with its name.

## The app's

| Table | Holds |
| --- | --- |
| `users` | the people, by Tailscale login, with their language and theme |
| `actions` | everything someone did: who, through which assistant (`grant_id`), what (`kind`, `subject`), when, and what undid it |
| `change_log` | the rows each action wrote, as JSON before and after |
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
