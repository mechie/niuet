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

// Whatever ends its lines, the Text of a Text is the same.
func TestText(t *testing.T) {
	for in, want := range map[string]string{" Boil.\r\nRest. ": "Boil.\nRest.", "Boil.\rRest.\r": "Boil.\nRest.", "Boil.\r\r\nRest.": "Boil.\n\nRest."} {
		if got := Text(in); got != want || Text(got) != got {
			t.Errorf("%q: %q, and then %q", in, got, Text(got))
		}
	}
}

func TestKey(t *testing.T) {
	for _, tc := range []struct{ a, b string }{{"Crème", "CREME"}, {"white-miso", "White miso"}, {"🍋", "🍋"}, {"★ A", "a"}, {" 🍋  🍊 ", "🍋 🍊"}, {"ΑΡΑΚΑΣ", "αρακας"}, {"Weißkohl", "WEISSKOHL"}} {
		if Key(tc.a) != Key(tc.b) || Key(tc.a) == "" {
			t.Errorf("%q: %q, %q: %q", tc.a, Key(tc.a), tc.b, Key(tc.b))
		}
	}
	if Key("🍋") == Key("🍊") {
		t.Error("two names without words are the same")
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
		{"ou", "4 ous", true, true},
		{"taronja", "Taronges", true, true},
		{"carbassons", "1 carbassó", true, true},
		{"llimo", "llimons", true, true},
		{"peix", "peixos", true, true},
		{"pa", "pans", true, true},
		{"leaf", "bay leaves", true, true},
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
