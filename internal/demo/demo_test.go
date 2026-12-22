package demo_test

import (
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/demo"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
)

var now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// connected finds, of the assistants that are still connected after now,
// those that what follows says.
const connected = `SELECT count(*) > 0 FROM oauth_grants WHERE revoked_at IS NULL AND deleted_at IS NULL AND expires_at > '2026-03-02'
	AND user_id = (SELECT id FROM users WHERE auth_subject = 'alex@example.com') AND `

// features is what the demo house must show: each query finds something.
var features = map[string]string{
	"two people": `SELECT group_concat(display_name || ' ' || auth_subject, ', ' ORDER BY id) = 'Alex alex@example.com, Sam sam@example.com' FROM users`,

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
	"taste of the household's":            `SELECT count(*) > 0 FROM cooking_tastes WHERE user_id IS NULL`,
	"taste of one person's":               `SELECT count(*) > 0 FROM cooking_tastes WHERE user_id IS NOT NULL`,
	"taste with a note":                   `SELECT count(*) > 0 FROM cooking_tastes WHERE note <> ''`,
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
	"list all done":                       `SELECT count(*) > 0 FROM (SELECT 1 FROM lists_items GROUP BY list_id HAVING count(ticked_at) = count(*))`,
	"list with nothing on":                `SELECT count(*) > 0 FROM lists_lists WHERE id NOT IN (SELECT list_id FROM lists_items)`,
	"archived list":                       `SELECT count(*) > 0 FROM lists_lists WHERE archived`,
	"note on each paper":                  `SELECT count(DISTINCT colour) = 3 FROM notes_notes`,
	"pinned note":                         `SELECT count(*) > 0 FROM notes_notes WHERE pinned`,
	"archived note":                       `SELECT count(*) > 0 FROM notes_notes WHERE archived`,
	"note with photos":                    `SELECT count(*) > 2 FROM notes_photos`,
	"photo of a note, with a caption":     `SELECT count(*) > 0 FROM notes_photos WHERE caption <> ''`,
	"note that changed":                   `SELECT count(*) > 0 FROM notes_versions WHERE number > 1`,
	"note that's only a title":            `SELECT count(*) > 0 FROM notes_versions v WHERE text = '' AND number = (SELECT max(number) FROM notes_versions w WHERE w.note_id = v.note_id)`,
	"note with lists, a quote and a link": `SELECT count(*) > 0 FROM notes_versions v WHERE char(10) || text LIKE '%' || char(10) || '- _%' AND char(10) || text LIKE '%' || char(10) || '1. _%' AND char(10) || text LIKE '%' || char(10) || '> _%' AND text LIKE '%[_%](https://_%)%' AND number = (SELECT max(number) FROM notes_versions w WHERE w.note_id = v.note_id)`,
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
