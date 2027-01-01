package amount

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTimes(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"Fry about 8 min. Add the garlic for 1 min.":         "[480 60]",
		"Stir for 30 s, 30 seconds more, then 45 sec":        "[30 45]",
		"Simmer 8-10 minutes, or 12 to 15 if it's cold.":     "[480]",
		"Bake 1 h 20 min at 180 °C":                          "[4800]",
		"1 hour and 5 minutes, 2 hours, 90 min":              "[3900 7200 5400]",
		"Rest 1½ hours. Then 1.5 min.":                       "[5400 90]",
		"2 h i 10 minuts, després 3 segons":                  "[7800 3]", // typos:ignore-line
		"A 5-minute rest":                                    "[300]",
		"Leave it an hour, or half an hour":                  "[3600 1800]",
		"an hour and a half; una hora i mitja":               "[5400]",
		"Mitja hora i un minut":                              "[1860]", // typos:ignore-line
		"Take a second pan for a minute":                     "[60]",
		"Leave it 12 hours":                                  "[]",
		"An hour, then 5 min, 1 h, 60 min, 2 h":              "[3600 300 7200]",
		"4 hours, 5 hours":                                   "[14400]",
		"2 h, 70 min":                                        "[7200 4200]",
		"10 min 5 min":                                       "[600 300]",
		"Add 2 hams, 3 minced shallots, 0 min":               "[]",
		"Rest 1 hour and a half. 2 hours and a half":         "[5400 9000]",
		"1 hora i mitja; 5 minutos y medio":                  "[5400 330]", // typos:ignore-line
		"Microwave for 1 min 30 s":                           "[90]",
		"An hour and 5 minutes, then 5 minutes":              "[3900 300]",
		"1 h 5 min 10 s, 20 s":                               "[3910 20]",
		"2 hours and a half and 5 minutes":                   "[9300]",
		"1 hour, 60 minutes, 2 hours, half an hour":          "[3600 7200 1800]",
		"1 hour, then 5 minutes":                             "[3600 300]",
		"5 s and a half":                                     "[5]",
		"1h30min; 1h30; 2h30m; 1h05":                         "[5400 9000 3900]",
		"1h30min 10 s":                                       "[5410]",
		"Three quarters of an hour, a quarter of an hour":    "[2700 900]",
		"Un quart d'hora, tres quarts d’hora, mig minut":     "[900 2700 30]", // typos:ignore-line
		"Un cuarto de hora, medio minuto":                    "[900 30]",      // typos:ignore-line
		"Half a minute, half an hour":                        "[30 1800]",
		"1 sípia neta, 2 hígados":                            "[]",         // typos:ignore-line
		"Between 5 and 10 minutes, entre 1½ i 2 hores":       "[300 5400]", // typos:ignore-line
		"entre 5 y 10 minutos; beat 5 and 10 min":            "[300 600]",  // typos:ignore-line
		"1h30-2h; 1 h 5 min - 2 h; 2 min to 3 min":           "[5400 3900 120]",
		"Bake 1-1h30, or 2-2 h 30 min; 3 h - 1 h":            "[3600 7200 10800]",
		"1 h 30 min - 2 h; 1 h 30 min. Between 1 and 1h30":   "[5400 3600]",
		"Between 1h30 and 2 h; 5 min and 10 min":             "[5400 300 600]",
		"entre mitja hora i 1 hora":                          "[1800]",     // typos:ignore-line
		"1 minuto y medio minuto":                            "[90]",       // typos:ignore-line
		"2 minutos y media hora":                             "[120 1800]", // typos:ignore-line
		"":                                                   "[]",
		"2 min 30 to 3 min":                                  "[150]",
		"Bake 1 h 30 at 180 °C, or 2 hours 15.":              "[5400 8100]",
		"Bake for 1 h. 30":                                   "[5400]",
		"1.5 h. 20; 3 min. 20. Rest 2 min. 20 g of salt":     "[6600 200 120]",
		"1 h 30 - 2 h; 3 min 20":                             "[5400 200]",
		"5 min 12 eggs; 1 h 30 min 20 s":                     "[300 5420]",
		"una hora i quart; 2 horas y cuarto":                 "[4500 8100]", // typos:ignore-line
		"an hour and three quarters; 1 minute and a quarter": "[6300 75]",
		"1 hour and a quarter of an hour":                    "[4500]",
	} {
		seconds := []int{}
		for _, at := range Times(text) {
			seconds = append(seconds, at.Seconds)
		}
		if got := fmt.Sprint(seconds); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}

// A step as long as anyone could send is read as soon as any other.
func TestWhatLong(t *testing.T) {
	t.Parallel()
	began := time.Now()
	for _, text := range []string{"Cook " + strings.Repeat("for ", 20000) + "10 min", "10 min " + strings.Repeat("and ", 20000) + "cook"} {
		if got := Times(text); len(got) != 1 || got[0].What != "Cook" {
			t.Errorf("read as %d", len(got))
		}
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("it took %v", took)
	}
}

func TestWhat(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"Fry about 8 min. Add the garlic for 1 min.":                    "Fry | Add the garlic",
		"Pour the stock over it, cover it and leave it for 5 minutes.":  "Pour the stock over it, cover it and leave it",
		"Boil for 10 minutes, then rest for at least another 5 minutes": "Boil | Rest",
		"Heat 1.5 l of oil. Simmer (15 to 20 min) and stir":             "Simmer",
		"For 5 minutes, let it rest. Then eat":                          "Let it rest",
		"Bake it\nTurn it after 20 min":                                 "Turn it",
		"After 5 minutes, turn it over; 3 min more":                     "Turn it over | ",
		"Mix it. Add salt! Simmer for 5 min":                            "Simmer",
		"10 min":                                                        "",
		"10 min 5 min":                                                  " | ",
		"5 min per side":                                                "",
		"Bake 1 h 30 min - 2 h, then cool 10 min":                       "Bake | Cool",
		"Deixa-ho reposar durant uns 10 minuts":                         "Deixa-ho reposar",      // typos:ignore-line
		"Cou-ho al cap de mitja hora":                                   "Cou-ho",                // typos:ignore-line
		"Hornea durante 40 minutos y deja enfriar otros 10 min":         "Hornea | Deja enfriar", // typos:ignore-line
		"èpica, 10 min":                                                 "Èpica",                 // typos:ignore-line
		"Bake at 180 °C for 40 min":                                     "Bake at 180 °C",
		"Cook for approx. 10 min; 5 min approx. covered":                "Cook | Covered",
		"Toast, ca. 10 min. Fry aprox. 3 min":                           "Toast | Fry", // typos:ignore-line
		"Whisk, ~ 5 min, and then, or so, bake 10 min":                  "Whisk | Bake",
		"Mix. (For 3 min.) Rest":                                        "",
		"Marinate the   ribs, 2 h":                                      "Marinate the ribs",
	} {
		var whats []string
		for _, at := range Times(text) {
			whats = append(whats, at.What)
		}
		if got := strings.Join(whats, " | "); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
