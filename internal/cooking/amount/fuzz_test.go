package amount

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mechie/niuet/internal/i18n"
)

// sound fails the test unless a is an amount: nothing, or numbers someone
// could measure in a unit there is.
func sound(t *testing.T, what string, a Amount) {
	t.Helper()
	_, known := units[a.Unit]
	for _, n := range []float64{a.Low, a.High} {
		if n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			t.Fatalf("%s: %+v", what, a)
		}
	}
	if !known || a.High != 0 && a.High <= a.Low || a.Low == 0 && a.Unit != "" {
		t.Fatalf("%s: %+v", what, a)
	}
}

// Whatever a recipe says, an amount read from it is one, and stays one
// scaled, converted and shown.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"1½ cups water", "2-3 cloves", "a pinch", "1,250 g", "1.250 kg", "1/0 cup", "1 1/2 to 2 tsp.", "½", "fl. oz", "to taste", "1000000 mg"} {
		f.Add(s, 1.5)
	}
	f.Add("1/8 tsp", .001)
	f.Add("1-1.001 kg", 1.5)
	f.Add("0.000001 g", 1e-320)
	b, err := i18n.Merge(Messages)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, text string, factor float64) {
		spaced := strings.Join(strings.Fields(text), " ")
		whole := Parse(text)
		if whole.Text != spaced {
			t.Fatalf("%q is kept as %q", text, whole.Text)
		}
		start, rest := Cut(text)
		if !strings.HasPrefix(spaced, start.Text) || !strings.HasSuffix(spaced, rest) {
			t.Fatalf("%q is cut into %q and %q", text, start.Text, rest)
		}
		if start.Low == 0 && rest != spaced {
			t.Fatalf("%q lost its start: %q", text, rest)
		}
		count, _ := CutNumber(text)
		for _, a := range []Amount{whole, start, count} {
			sound(t, text, a)
			sound(t, text+" converted", a.Convert())
			sound(t, text+" there and back", a.Convert().Convert())
			if factor > 0 && factor < 1000 {
				scaled := a.Scale(factor)
				sound(t, text+" scaled", scaled)
				if (scaled.Low == 0) != (a.Low == 0) {
					t.Fatalf("%q × %g is %+v", text, factor, scaled)
				}
				sound(t, text+" scaled and converted", scaled.Convert())
			}
			for _, lang := range i18n.Locales() {
				p := b.For(lang)
				shown := a.Show(p)
				if a.Low == 0 {
					continue
				}
				if again, _ := Cut(shown); again.Low == 0 { // "0 g", say
					t.Fatalf("%q shows in %s as %q, which reads as %+v", text, lang, shown, again)
				}
			}
		}
	})
}

// A step's words are never lost, and a timer is for a time worth one.
func FuzzStep(f *testing.F) {
	f.Add("Bake at 350–375 °F for 1 h 20 min, then half an hour at 180C.")
	f.Add("Reposa mitja hora i mitja, o 1,5 hores.")
	f.Fuzz(func(t *testing.T, step string) {
		var all strings.Builder
		for _, p := range Temperatures(step) {
			if p.Text == "" {
				t.Fatal("an empty part")
			}
			all.WriteString(p.Text)
		}
		if all.String() != step {
			t.Fatalf("%q became %q", step, all.String())
		}
		for _, s := range Times(step) {
			if s.Seconds <= 0 || s.Seconds > longest || !utf8.ValidString(s.What) && utf8.ValidString(step) {
				t.Fatalf("%+v", s)
			}
		}
	})
}
