package demo_test

import (
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/demo"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/words"
)

var now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// connected finds, of the assistants that are still connected after now,
// those that what follows says.
const connected = `SELECT count(*) > 0 FROM oauth_grants WHERE revoked_at IS NULL AND deleted_at IS NULL AND expires_at > '2026-03-02'
	AND user_id = (SELECT id FROM users WHERE auth_subject = 'alex@example.com') AND `

// features is what the demo house must show: each query finds something.
var features = map[string]string{
	"two people":             `SELECT group_concat(display_name || ' ' || auth_subject, ', ' ORDER BY id) = 'Alex alex@example.com, Sam sam@example.com' FROM users`,
	"action too old to undo": `SELECT count(*) > 0 FROM actions WHERE id NOT IN (SELECT action_id FROM change_log)`,

	"recipe of each status":              `SELECT count(DISTINCT status) = 4 FROM cooking_recipes`,
	"recipe with no drawing":             `SELECT count(*) > 0 FROM cooking_recipes WHERE dish_vessel IS NULL`,
	"drawing in each dish":               `SELECT count(DISTINCT dish_vessel) = 5 FROM cooking_recipes`,
	"drawing of each food":               `SELECT count(DISTINCT dish_food) = 6 FROM cooking_recipes`,
	"source that is a link":              `SELECT count(*) > 0 FROM cooking_recipes WHERE source LIKE 'https://%'`,
	"source in words":                    `SELECT count(*) > 0 FROM cooking_recipes WHERE source <> '' AND source NOT LIKE 'https://%'`,
	"tag of each kind":                   `SELECT count(DISTINCT kind) = 5 FROM cooking_tags`,
	"recipe with just a title":           `SELECT count(*) > 0 FROM cooking_revisions v WHERE steps = '[]' AND NOT EXISTS (SELECT 1 FROM cooking_ingredients WHERE revision_id = v.id)`,
	"yield in servings":                  `SELECT count(*) > 0 FROM cooking_revisions WHERE yield_low > 0 AND yield_unit = ''`,
	"yield of something else":            `SELECT count(*) > 0 FROM cooking_revisions WHERE yield_unit <> ''`,
	"yield that's a range":               `SELECT count(*) > 0 FROM cooking_revisions WHERE yield_high > 0`,
	"version that restored another":      `SELECT count(*) > 0 FROM cooking_revisions WHERE restores_id > 0`,
	"reason for a change":                `SELECT count(*) > 0 FROM cooking_revisions WHERE reason <> ''`,
	"recipe with cups, grams and a dash": `SELECT count(*) > 0 FROM (SELECT 1 FROM cooking_ingredients WHERE unit IN ('cup', 'g', 'dash') GROUP BY revision_id HAVING count(DISTINCT unit) = 3)`,
	"amount in words":                    `SELECT count(*) > 0 FROM cooking_ingredients WHERE amount <> '' AND low IS NULL`,
	"amount that's a range":              `SELECT count(*) > 0 FROM cooking_ingredients WHERE high > 0`,
	"amount that doesn't scale":          `SELECT count(*) > 0 FROM cooking_ingredients WHERE why_fixed <> ''`,
	"optional ingredient":                `SELECT count(*) > 0 FROM cooking_ingredients WHERE optional`,
	"groups of ingredients":              `SELECT count(DISTINCT section) > 1 FROM cooking_ingredients WHERE section <> ''`,
	"temperature in a step":              `SELECT count(*) > 0 FROM cooking_revisions WHERE steps LIKE '%°%'`,
	"cook of an older version":           `SELECT count(*) > 0 FROM cooking_cooks c JOIN cooking_revisions v ON v.id = c.revision_id WHERE EXISTS (SELECT 1 FROM cooking_revisions WHERE previous_id = v.id)`,
	"cook by both":                       `SELECT count(*) > 0 FROM (SELECT 1 FROM cooking_cook_people GROUP BY cook_id HAVING count(*) = 2)`,
	"cook with changes":                  `SELECT count(*) > 0 FROM cooking_cooks WHERE changes <> ''`,
	"cook in some month":                 `SELECT count(*) > 0 FROM cooking_cooks WHERE length(cooked_on) = 7`,
	"cook nobody rated":                  `SELECT count(*) > 0 FROM cooking_cooks WHERE id NOT IN (SELECT cook_id FROM cooking_ratings)`,
	"half star":                          `SELECT count(*) > 0 FROM cooking_ratings WHERE score % 2 = 1`,
	"rating nobody is named for":         `SELECT count(*) > 0 FROM cooking_ratings WHERE user_id IS NULL`,
	"note on a recipe":                   `SELECT count(*) > 0 FROM cooking_recipe_notes`,

	"photo of a cook":            `SELECT count(*) > 0 FROM cooking_photos WHERE cook_id > 0`,
	"photo of a recipe":          `SELECT count(*) > 0 FROM cooking_photos WHERE cook_id IS NULL`,
	"photo with a caption":       `SELECT count(*) > 0 FROM cooking_photos WHERE caption <> ''`,
	"photo as the picture":       `SELECT count(*) > 0 FROM cooking_recipes WHERE cover_id > 0`,
	"photo, but still a drawing": `SELECT count(*) > 0 FROM cooking_recipes r JOIN cooking_photos p ON p.recipe_id = r.id WHERE r.cover_id IS NULL`,

	"taste of each strength":              `SELECT count(DISTINCT strength) = 3 FROM cooking_tastes`,
	"taste of the household's":            `SELECT count(*) > 0 FROM cooking_tastes WHERE user_id IS NULL AND guest_id IS NULL`,
	"taste of one person's":               `SELECT count(*) > 0 FROM cooking_tastes WHERE user_id IS NOT NULL`,
	"taste of a guest's":                  `SELECT count(DISTINCT guest_id) > 1 FROM cooking_tastes`,
	"guest with nothing written down":     `SELECT count(*) > 0 FROM cooking_guests WHERE id NOT IN (SELECT guest_id FROM cooking_tastes WHERE guest_id IS NOT NULL)`,
	"taste with a note":                   `SELECT count(*) > 0 FROM cooking_tastes WHERE note <> ''`,
	"icon of the house's own":             `SELECT count(*) > 0 FROM cooking_icons WHERE words <> '[]'`,
	"icon that's hidden":                  `SELECT count(*) = 1 FROM cooking_hidden_icons`,
	"icons a person checked":              `SELECT count(*) > 0 FROM cooking_contains c JOIN cooking_revisions v ON v.id = c.revision_id WHERE v.checked AND c.says = 'yes'`,
	"icons nobody has checked":            `SELECT count(*) > 0 FROM cooking_revisions WHERE NOT checked`,
	"icon an assistant suggests":          `SELECT count(*) > 0 FROM cooking_contains WHERE says = 'maybe' AND because <> ''`,
	"stock in each tier":                  `SELECT count(DISTINCT tier) = 3 FROM cooking_stock`,
	"stock with no category":              `SELECT count(*) > 0 FROM cooking_stock WHERE category = ''`,
	"stock that ran out":                  `SELECT count(*) > 0 FROM cooking_stock WHERE out`,
	"stock with a note":                   `SELECT count(*) > 0 FROM cooking_stock WHERE note <> ''`,
	"equipment there is, and there isn't": `SELECT count(DISTINCT have) = 2 FROM cooking_equipment`,
	"equipment with a note":               `SELECT count(*) > 0 FROM cooking_equipment WHERE note <> ''`,
	"assistant that changes things":       connected + `scope = 'household:read household:write' AND used_at IS NOT NULL`,
	"assistant that only reads":           connected + `scope = 'household:read' AND used_at IS NULL`,
	"change through an assistant":         connected + `scope = 'household:read household:write' AND used_at IS NOT NULL AND id IN (SELECT grant_id FROM actions)`,

	"house note": `SELECT count(*) > 0 FROM cooking_house_notes`,

	"list half done":                      `SELECT count(*) > 0 FROM (SELECT 1 FROM lists_items GROUP BY list_id HAVING count(ticked_at) BETWEEN 1 AND count(*) - 1)`,
	"reminder that's late":                `SELECT count(*) > 0 FROM lists_reminders r JOIN lists_items i ON i.id = r.item_id WHERE i.ticked_at IS NULL AND r.day < '2026-03-01'`,
	"reminder after ticking":              `SELECT count(*) > 0 FROM lists_reminders WHERE every > 1 AND NOT fixed`,
	"reminder on fixed days":              `SELECT count(*) > 0 FROM lists_reminders WHERE every > 0 AND fixed`,
	"reminder for one of them, once":      `SELECT count(*) > 0 FROM lists_reminders WHERE every = 0 AND user_id IS NOT NULL`,
	"ticked thing to do again":            `SELECT count(*) > 0 FROM lists_reminders r JOIN lists_items i ON i.id = r.item_id WHERE i.ticked_at IS NOT NULL AND r.day > '2026-03-01'`,
	"device with notifications":           `SELECT count(*) > 0 FROM push_devices`,
	"list all done":                       `SELECT count(*) > 0 FROM (SELECT 1 FROM lists_items GROUP BY list_id HAVING count(ticked_at) = count(*))`,
	"list with nothing on":                `SELECT count(*) > 0 FROM lists_lists WHERE id NOT IN (SELECT list_id FROM lists_items)`,
	"list in shop order":                  `SELECT count(*) > 0 FROM lists_lists l WHERE shop_order AND NOT archived AND (SELECT count(DISTINCT i.id) FROM lists_items i JOIN lists_walked w ON w.list_id = l.id AND w.folded = i.folded WHERE i.list_id = l.id AND i.ticked_at IS NULL) > 1`,
	"list as things were added":           `SELECT count(*) > 0 FROM lists_lists WHERE NOT shop_order AND NOT archived`,
	"trip to a shop":                      `SELECT max(n) > 1 FROM (SELECT count(*) AS n FROM lists_walked GROUP BY list_id, substr(at, 1, 13))`,
	"thing its shop order doesn't know":   `SELECT count(*) > 0 FROM lists_items i JOIN lists_lists l ON l.id = i.list_id WHERE l.shop_order AND i.ticked_at IS NULL AND i.folded NOT IN (SELECT folded FROM lists_walked WHERE list_id = l.id)`,
	"archived list":                       `SELECT count(*) > 0 FROM lists_lists WHERE archived`,
	"note on each paper":                  `SELECT count(DISTINCT colour) = 3 FROM notes_notes`,
	"pinned note":                         `SELECT count(*) > 0 FROM notes_notes WHERE pinned`,
	"archived note":                       `SELECT count(*) > 0 FROM notes_notes WHERE archived`,
	"note with photos":                    `SELECT count(*) > 2 FROM notes_photos`,
	"photo of a note, with a caption":     `SELECT count(*) > 0 FROM notes_photos WHERE caption <> ''`,
	"note that changed":                   `SELECT count(*) > 0 FROM notes_versions WHERE number > 1`,
	"note that's only a title":            `SELECT count(*) > 0 FROM notes_versions v WHERE text = '' AND number = (SELECT max(number) FROM notes_versions w WHERE w.note_id = v.note_id)`,
	"note with lists, a quote and a link": `SELECT count(*) > 0 FROM notes_versions v WHERE char(10) || text LIKE '%' || char(10) || '- _%' AND char(10) || text LIKE '%' || char(10) || '1. _%' AND char(10) || text LIKE '%' || char(10) || '> _%' AND text LIKE '%[_%](https://_%)%' AND number = (SELECT max(number) FROM notes_versions w WHERE w.note_id = v.note_id)`,
	"thing that's out and on a list":      `SELECT count(*) > 0 FROM cooking_stock s JOIN lists_items i ON i.folded = s.folded JOIN lists_lists l ON l.id = i.list_id WHERE s.out AND i.ticked_at IS NULL AND NOT l.archived`,
	"thing that's out and on none":        `SELECT count(*) > 0 FROM cooking_stock s WHERE s.out AND NOT EXISTS (SELECT 1 FROM lists_items i JOIN lists_lists l ON l.id = i.list_id WHERE i.folded = s.folded AND i.ticked_at IS NULL AND NOT l.archived)`,
	"thing a tick put back":               `SELECT count(*) > 0 FROM actions a JOIN change_log c ON c.action_id = a.id WHERE a.kind = 'item.bought' AND c.table_name = 'cooking_stock'`,
	"items added by both":                 `SELECT count(DISTINCT added_by) = 2 FROM lists_items`,
}

func TestSeed(t *testing.T) {
	t.Parallel()
	h, files := &house.House{DB: dbtest.Migrated(t)}, &photos.Files{Dir: t.TempDir()}
	if err := demo.Seed(t.Context(), h, files, "alex@example.com", now); err != nil {
		t.Fatal(err)
	}
	for name, query := range features {
		var ok bool
		if err := h.DB.QueryRowContext(t.Context(), query).Scan(&ok); err != nil || !ok {
			t.Errorf("the demo house has no %s (%v)", name, err)
		}
	}
	// A cook is logged once it's been cooked, and nothing is still to come.
	var early, late int
	if err := h.DB.QueryRowContext(t.Context(), `SELECT
		(SELECT count(*) FROM cooking_cooks WHERE substr(created_at, 1, 10) < cooked_on),
		(SELECT count(*) FROM actions WHERE at > ?)`, db.Time(now)).Scan(&early, &late); err != nil || early+late > 0 {
		t.Errorf("%d cooks logged before their day, %d actions still to come (%v)", early, late, err)
	}
	if err := demo.Seed(t.Context(), h, files, "alex@example.com", now); err == nil {
		t.Error("seeded a house with people in it")
	}
}

// Someone with the partner's login, in any case, would be both people, and
// one without a login nobody.
func TestSeedAsPartner(t *testing.T) {
	t.Parallel()
	h := &house.House{DB: dbtest.Migrated(t)}
	for _, login := range []string{"Sam@Example.com", " sam@example.com ", " "} {
		if err := demo.Seed(t.Context(), h, &photos.Files{Dir: t.TempDir()}, login, now); err == nil {
			t.Errorf("seeded a house for %q", login)
		}
	}
	if users, err := h.Users(t.Context()); err != nil || len(users) != 0 {
		t.Errorf("people after a refused seed: %v (%v), want none", users, err)
	}
}

func TestLengthen(t *testing.T) {
	t.Parallel()
	h := &house.House{DB: dbtest.Migrated(t)}
	if err := demo.Seed(t.Context(), h, &photos.Files{Dir: t.TempDir()}, "alex@example.com", now); err != nil {
		t.Fatal(err)
	}
	logged := count(t, h, `SELECT count(*) FROM change_log`)
	if err := demo.Lengthen(t.Context(), h.DB); err != nil {
		t.Fatal(err)
	}
	if n := count(t, h, `SELECT count(*) FROM change_log`); n != logged {
		t.Errorf("the log went from %d changes to %d", logged, n)
	}
	if n := count(t, h, `SELECT count(*) FROM current_action`); n != 0 {
		t.Error("it left an action open")
	}
	for name, short := range map[string]string{
		"recipe titles":  `SELECT count(*) FROM cooking_recipes WHERE length(title) < 110`,
		"steps":          `SELECT count(*) FROM cooking_revisions, json_each(steps) WHERE length(value) < 290`,
		"list items":     `SELECT count(*) FROM lists_items WHERE length(text) < 150`,
		"links it broke": `SELECT count(*) FROM cooking_recipes WHERE source LIKE 'https://% %'`,
	} {
		if n := count(t, h, short); n != 0 {
			t.Errorf("%s: %d", name, n)
		}
	}
	// What's found by its words still is.
	for table, column := range map[string]string{
		"lists_lists": "name", "lists_items": "text", "cooking_tastes": "subject",
		"cooking_stock": "name", "cooking_equipment": "name", "cooking_house_notes": "topic",
	} {
		var name, folded string
		if err := h.DB.QueryRowContext(t.Context(), `SELECT `+column+`, folded FROM `+table+` ORDER BY id DESC LIMIT 1`).Scan(&name, &folded); err != nil || folded != words.Key(name) {
			t.Errorf("%s: %q is found by %q (%v)", table, name, folded, err)
		}
	}
	// Every text column people write in is on its list: the ones it
	// leaves say what they are.
	left := map[string]bool{
		"cooking_ingredients.amount": true, // read as a number
		"cooking_ingredients.unit":   true, // codes from here on
		"cooking_recipes.status":     true, "cooking_recipes.dish_vessel": true, "cooking_recipes.dish_food": true,
		"cooking_recipes.dish_colour": true, "cooking_recipes.dish_toppings": true,
		"cooking_tags.kind": true, "cooking_tastes.strength": true, "cooking_stock.tier": true, "notes_notes.colour": true,
		"cooking_stock.bought": true,                            // the name of a tick
		"cooking_photos.file":  true, "notes_photos.file": true, // names of files
		"cooking_revisions.created_at": true, "cooking_cooks.cooked_on": true, "cooking_cooks.created_at": true, // times
		"cooking_recipe_notes.created_at": true, "cooking_photos.created_at": true, "lists_items.ticked_at": true,
		"lists_reminders.day": true, "lists_reminders.ticked_day": true, "lists_reminders.since": true, "lists_reminders.time": true, "lists_reminders.zone": true, "lists_reminders.unit": true,
		"notes_versions.created_at": true, "notes_photos.created_at": true,
		"users.created_at": true, "actions.at": true, "actions.made_at": true, "lists_said.at": true, "oauth_clients.created_at": true,
		"oauth_grants.created_at": true, "oauth_grants.expires_at": true, "oauth_grants.used_at": true,
		"oauth_grants.revoked_at": true, "oauth_grants.deleted_at": true,
		"cooking_contains.icon": true, "cooking_contains.says": true, "cooking_hidden_icons.icon": true, "cooking_icons.drawing": true, // words the app knows
		"cooking_icons.words": true, // JSON, shown only in the icon's own form
		"users.auth_subject":  true, "users.locale": true, "users.theme": true, "actions.kind": true,
		"oauth_clients.id": true, "oauth_clients.redirect_uris": true, "oauth_grants.client_id": true,
		"oauth_grants.token_tail": true, "oauth_grants.scope": true, "oauth_grants.resource": true, "oauth_grants.revoked_by": true,
		"oauth_grants.name": true, // of a token, and Niuet makes none
	}
	for _, table := range append(db.Audited(), "users", "actions", "oauth_clients", "oauth_grants") {
		rows, err := h.DB.QueryContext(t.Context(), `SELECT name FROM pragma_table_info(?) WHERE type = 'TEXT'`, table)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var column string
			if err := rows.Scan(&column); err != nil {
				t.Fatal(err)
			}
			if left[table+"."+column] || column == "folded" { // of a name, only to find it by
				continue
			}
			var got bool
			if err := h.DB.QueryRowContext(t.Context(), `SELECT count(*) > 0 FROM `+table+` WHERE `+column+` LIKE '%Extraordinarily%' OR `+column+` LIKE '% with the E%'`).Scan(&got); err != nil || !got {
				t.Errorf("%s.%s isn't long: list it in longColumns, or here (%v)", table, column, err)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
}

func count(t *testing.T, h *house.House, query string) int {
	t.Helper()
	var n int
	if err := h.DB.QueryRowContext(t.Context(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
