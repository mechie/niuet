package words

import (
	"slices"
	"testing"
)

func TestOf(t *testing.T) {
	got := Of("Crema de Carbassó, 2 (cel·la)", "Grans d'all", "½ cup")
	if want := []string{"crema", "de", "carbasso", "2", "cella", "grans", "d", "all", "½", "cup"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if Fold("  Lemon-Cake! ") != Fold("lemon cake") || Fold("Lemon cake") == Fold("Lemon cakes") {
		t.Error("fold")
	}
}

func TestMatch(t *testing.T) {
	for _, tc := range []struct {
		query, text  string
		typed, named bool
	}{
		{"", "Rice", true, true},
		{"egg", "Eggs", true, true},
		{"eggs", "1 egg", true, true},
		{"egg", "Eggplant", true, false},
		{"tomatoes", "Tomato paste", true, true},
		{"tomato", "tomatoes", true, true},
		{"berry", "Mixed berries", true, true},
		{"berries", "Berry jam", true, true},
		{"ceba", "Cebes tendres", true, true},
		{"cebes", "Ceba", true, true},
		{"pastanaga", "pastanagues", true, true},
		{"mongetes", "mongeta", true, true},
		{"truques", "truca", true, true},
		{"miss", "Miso", false, false},
		{"mi", "Miso", true, false},
		{"gas", "Garlic", false, false},
		{"gas", "Ga", false, false},
		{"bass", "Bas", false, false},
		{"tomaquet", "Tomàquets", true, true},
		{"sesame oil", "Oil, toasted sesame", true, true},
		{"sesame oil", "Sesame seeds", false, false},
		{"carbasso", "Carbassó", true, true},
		{"boil", "oil", false, false},
		{"oil", "boil", false, false},
	} {
		in := Of(tc.text)
		if got := Typed(tc.query, in); got != tc.typed {
			t.Errorf("typed %q in %q: %v", tc.query, tc.text, got)
		}
		if got := Named(tc.query, in); got != tc.named {
			t.Errorf("named %q in %q: %v", tc.query, tc.text, got)
		}
	}
}
