package demo_test

import (
	"testing"
	"time"

	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/demo"
	"github.com/mechie/niuet/internal/house"
)

var now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// features is what the demo house must show: each query finds something.
var features = map[string]string{
	"two people": `SELECT group_concat(display_name || ' ' || auth_subject, ', ' ORDER BY id) = 'Alex alex@example.com, Sam sam@example.com' FROM users`,
}

func TestSeed(t *testing.T) {
	t.Parallel()
	h := &house.House{DB: dbtest.Migrated(t)}
	if err := demo.Seed(t.Context(), h, "alex@example.com", now); err != nil {
		t.Fatal(err)
	}
	for name, query := range features {
		var ok bool
		if err := h.DB.QueryRowContext(t.Context(), query).Scan(&ok); err != nil || !ok {
			t.Errorf("the demo house has no %s (%v)", name, err)
		}
	}
	if err := demo.Seed(t.Context(), h, "alex@example.com", now); err == nil {
		t.Error("seeded a house with people in it")
	}
}

// Someone with the partner's login, in any case, would be both people, and
// one without a login nobody.
func TestSeedAsPartner(t *testing.T) {
	t.Parallel()
	h := &house.House{DB: dbtest.Migrated(t)}
	for _, login := range []string{"Sam@Example.com", " sam@example.com ", " "} {
		if err := demo.Seed(t.Context(), h, login, now); err == nil {
			t.Errorf("seeded a house for %q", login)
		}
	}
	if users, err := h.Users(t.Context()); err != nil || len(users) != 0 {
		t.Errorf("people after a refused seed: %v (%v), want none", users, err)
	}
}
