package amount

import (
	"math"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/i18n/i18ntest"
)

func printer(t *testing.T, lang string) *i18n.Printer {
	t.Helper()
	b, err := i18n.Merge(Messages)
	if err != nil {
		t.Fatal(err)
	}
	return b.For(lang)
}

func TestMessages(t *testing.T) {
	i18ntest.Check(t, Messages)
	p := printer(t, "en")
	for _, u := range Units() {
		if !p.Has("unit." + u + ".one") {
			t.Errorf("%s has no message", u)
		}
	}
	if got, want := len(Messages["en"]), 2*len(Units()); got != want {
		t.Errorf("%d messages, want %d", got, want)
	}
	// What it shows it can read.
	for _, lang := range i18n.Locales() {
		p := printer(t, lang)
		for _, u := range Units() {
			for _, n := range []float64{1, 2} {
				if text := (Amount{Low: n, Unit: u}).Show(p); Parse(text).Unit != u || Parse(text).Low != n {
					t.Errorf("%s in %s is %+v, want %s", text, lang, Parse(text), u)
				}
			}
		}
	}
	// Every name finds its own unit: none is in two.
	for code, u := range units {
		for _, n := range u.names {
			if a := Parse("2 " + n); a.Unit != code {
				t.Errorf("2 %s is in %q, want %q", n, a.Unit, code)
			}
		}
	}
}

func TestParse(t *testing.T) {
	for text, want := range map[string]Amount{
		"":               {},
		"2":              {Low: 2},
		" 2  cups ":      {Low: 2, Unit: "cup"},
		"1½ cups":        {Low: 1.5, Unit: "cup"},
		"1 ½ cup":        {Low: 1.5, Unit: "cup"},
		"½":              {Low: .5},
		"⅔ C":            {Low: 2. / 3, Unit: "cup"},
		"1 1/2 tsp.":     {Low: 1.5, Unit: "tsp"},
		"1-1/2 tsp":      {Low: 1.5, Unit: "tsp"},
		"3/4 cup":        {Low: .75, Unit: "cup"},
		"1⁄4 cup":        {Low: .25, Unit: "cup"},
		"2-3 cloves":     {Low: 2, High: 3, Unit: "clove"},
		"2 – 3 cloves":   {Low: 2, High: 3, Unit: "clove"},
		"2 to 3":         {Low: 2, High: 3},
		"1/2 or 3/4 cup": {Low: .5, High: .75, Unit: "cup"},
		"2 a 3 grans":    {Low: 2, High: 3, Unit: "clove"},
		"250g":           {Low: 250, Unit: "g"},
		"0,5 l":          {Low: .5, Unit: "l"},
		"1.5 kg":         {Low: 1.5, Unit: "kg"},
		"1.250 kg":       {Low: 1.25, Unit: "kg"},
		"1,250 g":        {Low: 1250, Unit: "g"},
		"1.250 ml":       {Low: 1250, Unit: "ml"},
		"0.125 g":        {Low: .125, Unit: "g"},
		"12.50 g":        {Low: 12.5, Unit: "g"},
		"1,000,000 mg":   {Low: 1e6, Unit: "mg"},
		"1.234.567":      {}, // over the most
		"1.23.456":       {},
		"T":              {},
		"2 T":            {Low: 2, Unit: "tbsp"},
		"2 t":            {Low: 2, Unit: "tsp"},
		"2 TBSP":         {Low: 2, Unit: "tbsp"},
		"4 fl. oz":       {Low: 4, Unit: "fl_oz"},
		"4 fl oz":        {Low: 4, Unit: "fl_oz"},
		"1 mil·lilitre":  {Low: 1, Unit: "ml"},
		"a pinch":        {Low: 1, Unit: "pinch"},
		"Una tassa":      {Low: 1, Unit: "cup"},
		"a knob":         {},
		"a few":          {},
		"to taste":       {},
		"2 handfuls":     {Low: 2, Unit: "handful"},
		"2 glugs":        {}, // not a unit: part of it would be lost
		"3x":             {},
		"3-2 cups":       {},
		"2-2 cups":       {},
		"0 g":            {},
		"1/0 cup":        {},
		"0/0 cup":        {},
		"1 0/0 cup":      {},
		"-1 cup":         {},
		"about 2 cups":   {},
		"2 cups, packed": {},
	} {
		want.Text = strings.Join(strings.Fields(text), " ")
		if got := Parse(text); math.Abs(got.Low-want.Low) > 1e-9 || got.High != want.High || got.Unit != want.Unit || got.Text != want.Text {
			t.Errorf("%q: %+v, want %+v", text, got, want)
		}
	}
}

func TestCut(t *testing.T) {
	for line, want := range map[string][3]string{
		"2 tbsp soy sauce":        {"2 tbsp", "tbsp", "soy sauce"},
		"2 cups of  rice":         {"2 cups", "cup", "rice"},
		"3 grans d'all":           {"3 grans", "clove", "all"},
		"100 g de farina":         {"100 g", "g", "farina"},
		"2 large eggs":            {"2", "", "large eggs"},
		"2 de cada":               {"2", "", "de cada"},
		"1½ onions":               {"1½", "", "onions"},
		"a pinch of salt":         {"a pinch", "pinch", "salt"},
		"a chicken":               {"", "", "a chicken"},
		"Salt, to taste":          {"", "", "Salt, to taste"},
		"15-bean soup mix":        {"", "", "15-bean soup mix"},
		"7up":                     {"", "", "7up"},
		"4 cloves":                {"4", "", "cloves"},
		"2-3 ribs, sliced":        {"2-3", "", "ribs, sliced"},
		"300 g, sifted":           {"300 g", "g", ", sifted"},
		"4 cloves garlic, minced": {"4 cloves", "clove", "garlic, minced"},
		"":                        {"", "", ""},
		// Reading the first piece would leave the rest as it was when the
		// amount is scaled.
		"1 cup + 2 tbsp flour":           {"", "", "1 cup + 2 tbsp flour"},
		"1 cup plus 2 tbsp flour":        {"", "", "1 cup plus 2 tbsp flour"},
		"1 cup plus a tablespoon flour":  {"", "", "1 cup plus a tablespoon flour"},
		"1 tassa i una cullerada de mel": {"", "", "1 tassa i una cullerada de mel"},
		"1 cup and another":              {"1 cup", "cup", "and another"},
		"1 kg-2 kg beef":                 {"", "", "1 kg-2 kg beef"},
		"1 kg - 2 kg beef":               {"", "", "1 kg - 2 kg beef"},
		"2 cups/480 ml milk":             {"", "", "2 cups/480 ml milk"},
		"2 T-bone steaks":                {"", "", "2 T-bone steaks"},
		"a T-bone steak":                 {"", "", "a T-bone steak"},
		"un quart de litre de llet":      {"", "", "un quart de litre de llet"},
		"2 quarts of milk":               {"2 quarts", "quart", "milk"},
		"2 cups, packed, of spinach":     {"2 cups", "cup", ", packed, of spinach"},
		"1 lb 4 oz beef":                 {"", "", "1 lb 4 oz beef"},
		"1 lb 2-4 oz beef":               {"", "", "1 lb 2-4 oz beef"},
		"1 cup 2% milk":                  {"1 cup", "cup", "2% milk"},
		"1 can 2-4 oz tuna":              {"1 can", "can", "2-4 oz tuna"},
		"1 kg 200 g de patates":          {"", "", "1 kg 200 g de patates"},
		"10 g / 2 tsp salt":              {"", "", "10 g / 2 tsp salt"},
		"1 tassa i mitja de farina":      {"", "", "1 tassa i mitja de farina"},
		"1 kg i mig de farina":           {"", "", "1 kg i mig de farina"},
		"1 taza y media de harina":       {"", "", "1 taza y media de harina"},
		"1 cup oz-shaped things":         {"1 cup", "cup", "oz-shaped things"},
		"1 can 400 g tomatoes":           {"1 can", "can", "400 g tomatoes"},
		"2 cups (480 ml) milk":           {"2 cups", "cup", "(480 ml) milk"},
		"1 l 2% milk":                    {"1 l", "l", "2% milk"},
		"2 unces líquides de llet":       {"2 unces líquides", "fl_oz", "llet"},
		"1 quart de galó de llet":        {"1 quart de galó", "quart", "llet"},
		"2 galons d'aigua":               {"2 galons", "gallon", "aigua"},
		"1 cup plus-size olives":         {"1 cup", "cup", "plus-size olives"},
	} {
		a, rest := Cut(line)
		if got := [3]string{a.Text, a.Unit, rest}; got != want || (a.Text == "") != (a.Low == 0) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

func TestShow(t *testing.T) {
	en, ca := printer(t, "en"), printer(t, "ca")
	for text, want := range map[string][2]string{
		"1 cup":           {"1 cup", "1 tassa"},
		"1/2 cup":         {"½ cup", "½ tassa"},
		"1.5 cups":        {"1½ cups", "1½ tasses"},
		"1 to 2 cups":     {"1–2 cups", "1–2 tasses"},
		"1/2 to 1 cup":    {"½–1 cup", "½–1 tassa"},
		"2,5 kg":          {"2.5 kg", "2,5 kg"},
		"1/200":           {"0.01", "0,01"},
		"0.333 cup":       {"⅓ cup", "⅓ tassa"},
		"1.1 tbsp":        {"1.1 tbsp", "1,1 cullerades"},
		"3 eggs, or more": {"3 eggs, or more", "3 eggs, or more"},
		"12":              {"12", "12"},
		"0.625":           {"⅝", "⅝"},
		"0.375 l":         {"0.38 l", "0,38 l"},
		"0.004 kg":        {"0.004 kg", "0,004 kg"},
		"0.0004 kg":       {"0.0004 kg", "0,0004 kg"},
		"0.004 tsp":       {"0.004 tsp", "0,004 culleradeta"},
		"2.004 tsp":       {"2 tsp", "2 culleradetes"},
		"1-1.001 kg":      {"1 kg", "1 kg"},
		"1.001-1.002 cup": {"1 cup", "1 tassa"},
		"1.99-2.001 cups": {"1.99–2 cups", "1,99–2 tasses"},
	} {
		a := Parse(text)
		if got := [2]string{a.Show(en), a.Show(ca)}; got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if got := Number(en, 0); got != "0" {
		t.Errorf("nothing: %s", got)
	}
	if got := Number(en, 4.5); got != "4½" {
		t.Errorf("number %s", got)
	}
	// Every fraction with a character reads as itself, and is shown by it
	// where a kitchen has a measure for it.
	for glyph, text := range map[string]string{
		"½": "1/2", "⅓": "1/3", "⅔": "2/3", "¼": "1/4", "¾": "3/4", "⅛": "1/8", "⅜": "3/8", "⅝": "5/8", "⅞": "7/8",
		"⅕": "1/5", "⅖": "2/5", "⅗": "3/5", "⅘": "4/5", "⅙": "1/6", "⅚": "5/6",
	} {
		if a, b := Parse("2"+glyph), Parse("2 "+text); a.Low != b.Low || a.Low <= 2 || a.Low >= 3 {
			t.Errorf("2%s is %g, 2 %s is %g", glyph, a.Low, text, b.Low)
		}
		if got := Parse(text).Show(en); got != glyph && !strings.ContainsAny(glyph, "⅕⅖⅗⅘⅙⅚") {
			t.Errorf("%s shows as %s, want %s", text, got, glyph)
		}
	}
	if got := Parse("3/4").Scale(5).Show(en); got != "3¾" {
		t.Errorf("3¾: %s", got)
	}
}

func TestScale(t *testing.T) {
	p := printer(t, "en")
	for _, tc := range []struct {
		text   string
		factor float64
		want   string
	}{
		{"1 cup", 1, "1 cup"},
		{"1.1 cup", 1, "1.1 cups"}, // as entered
		{"1 cup", .5, "½ cup"},
		{"1 cup", 1.5, "1½ cups"},
		{"1/3 cup", 2, "⅔ cup"},
		{"1/3 cup", 3, "1 cup"},
		{"3 large eggs", 2, "3 large eggs"},
		{"3", .5, "1½"},
		{"1", .33, "⅓"},
		{"1", .01, "⅛"},
		{"1", 1.95, "2"},
		{"19", .5, "9½"},
		{"21", .5, "11"},
		{"20", .5, "10"},
		{"2-3 cloves", 2, "4–6 cloves"},
		{"9-10 g", .06, "0.55–0.6 g"},
		{"7 g", .5, "3.5 g"},
		{"35 g", .5, "18 g"},
		{"225 g", 1.5, "338 g"},
		{"1 g", .1, "0.1 g"},
		{"0.1 g", 2, "0.2 g"}, // saffron
		{"0.5 g", .5, "0.25 g"},
		{"0.1 g", .1, "0.05 g"},
		{"2.5 g", .5, "1.3 g"},
		{"2 g", .5, "1 g"},
		{"6 g", .52, "3 g"},
		{"9.7 g", 1.04, "10 g"},
		{"20 g", .5, "10 g"},
		{"1 kg", 1. / 3, "0.33 kg"},
		{"0.01 kg", .1, "0.01 kg"},
		{"to taste", 2, "to taste"},
		{"", 2, ""},
	} {
		if got := Parse(tc.text).Scale(tc.factor).Show(p); got != tc.want {
			t.Errorf("%q × %g: %q, want %q", tc.text, tc.factor, got, tc.want)
		}
	}
	if a := Parse("2 cups").Scale(2); a.Text != "" {
		t.Errorf("a scaled amount still says %q", a.Text)
	}
}

func TestConvert(t *testing.T) {
	p := printer(t, "en")
	for text, want := range map[string]string{
		"1 cup":        "240 ml",
		"1-1000 tbsp":  "15–14790 ml",
		"1/4 cup":      "60 ml",
		"1/3 cup":      "80 ml",
		"1/2 cup":      "120 ml",
		"1 tsp":        "5 ml",
		"1/4 tsp":      "1 ml",
		"1/8 tsp":      "0.5 ml",
		"1/2 tsp":      "2.5 ml",
		"1 tbsp":       "15 ml",
		"2 tbsp":       "30 ml",
		"8 fl oz":      "240 ml",
		"1 pint":       "470 ml",
		"1 quart":      "950 ml",
		"4 1/4 cups":   "1 l",
		"6 cups":       "1.4 l",
		"1 gallon":     "3.8 l",
		"1-2 cups":     "240–470 ml",
		"4-5 cups":     "0.95–1.2 l",
		"1 oz":         "30 g",
		"1/2 oz":       "14 g",
		"8 oz":         "230 g",
		"1 lb":         "450 g",
		"2.2 lb":       "1 kg",
		"3 lb":         "1.35 kg",
		"5 ml":         "1 tsp",
		"10 ml":        "2 tsp",
		"15 ml":        "1 tbsp",
		"13 ml":        "2⅔ tsp",
		"50 ml":        "3½ tbsp",
		"60 ml":        "¼ cup",
		"100 ml":       "7 tbsp",
		"100-120 ml":   "½ cup",
		"1-100 ml":     "¼–20 tsp",
		"1/16-5 cups":  "15–1180 ml",
		"10 g-1 kg":    "10 g-1 kg",
		"10-1000 g":    "⅓–35 oz",
		"120 ml":       "½ cup",
		"240 ml":       "1 cup",
		"240-241 ml":   "1 cup",
		"2 dl":         "13½ tbsp",
		"25 cl":        "1 cup",
		"1 l":          "4¼ cups",
		"3 l":          "3 quarts",
		"20 g":         "⅔ oz",
		"6.9 g":        "6.9 g",
		"7 g":          "¼ oz",
		"100 g":        "3½ oz",
		"200 g":        "7 oz",
		"450 g":        "16 oz",
		"500 g":        "1⅛ lb",
		"1 kg":         "2¼ lb",
		"1 mg":         "1 mg",
		"2 cloves":     "2 cloves",
		"1 dash":       "1 dash",
		"2":            "2",
		"to taste":     "to taste",
		"2 lb or more": "2 lb or more",
	} {
		a := Parse(text)
		if got := a.Convert().Show(p); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
		if a.Converts() != (a.Convert() != a) {
			t.Errorf("%q converts: %v", text, a.Converts())
		}
	}
	// Worked out from what's stored, after scaling.
	if got := Parse("1 cup").Scale(.5).Convert().Show(p); got != "120 ml" {
		t.Errorf("half a cup: %s", got)
	}
}

func TestTemperatures(t *testing.T) {
	for text, want := range map[string]string{
		"":                                   "",
		"Bake 20 min":                        "Bake 20 min",
		"Bake at 350 °F, then rest.":         "Bake at [350 °F|180 °C], then rest.",
		"400F":                               "[400F|200 °C]",
		"375 degrees F":                      "[375 degrees F|190 °C]",
		"425 - 450ºF":                        "[425 - 450ºF|220–230 °C]",
		"Forn a 180 graus C":                 "Forn a [180 graus C|350 °F]",
		"200°C or 150 °C":                    "[200°C|400 °F] or [150 °C|300 °F]",
		"until 165°F inside":                 "until [165°F|74 °C] inside",
		"299 °F":                             "[299 °F|148 °C]",
		"300 °F":                             "[300 °F|150 °C]",
		"118 °C":                             "[118 °C|244 °F]",
		"149 °C":                             "[149 °C|300 °F]",
		"63 °C":                              "[63 °C|145 °F]",
		"350–355 °F":                         "[350–355 °F|180 °C]",
		"30 C":                               "30 C",
		"Bake at 180 to 200 °C":              "Bake at [180 to 200 °C|350–400 °F]",
		"Forn de 180 a 200 °C":               "Forn de [180 a 200 °C|350–400 °F]",
		"between 350 and 375 °F":             "between [350 and 375 °F|180–190 °C]",
		"between -20 and -18 °C":             "between [-20 and -18 °C|-4–0 °F]",
		"between 100 and 200 °C":             "between [100 and 200 °C|212–400 °F]",
		"Entre 180 i 200 °C":                 "Entre [180 i 200 °C|350–400 °F]",
		"for 40, between 1 and 200 °C":       "for 40, between 1 and [200 °C|400 °F]",
		"Set 2 of 4 and 200 °C":              "Set 2 of 4 and [200 °C|400 °F]",
		"Steps 1 to 180 °C, or 20 to 180 °C": "Steps 1 to [180 °C|350 °F], or 20 to [180 °C|350 °F]",
		"At 180 °C (350 °F), covered":        "At 180 °C (350 °F), covered",
		"180°C/350°F, then 200 °C":           "180°C/350°F, then [200 °C|400 °F]",
		"180 °C (165 °F inside)":             "[180 °C|350 °F] ([165 °F|74 °C] inside)",
		"425 °F (190 °C with a fan)":         "[425 °F|220 °C] ([190 °C|375 °F] with a fan)",
		"180 °C or 350 °F":                   "180 °C or 350 °F",
		"180 °C (200 °C without a fan)":      "[180 °C|350 °F] ([200 °C|400 °F] without a fan)",
		"180 °C, then until 160 °F":          "[180 °C|350 °F], then until [160 °F|71 °C]",
		"100.25 °C":                          "[100.25 °C|212 °F]",
		"54,5 °C":                            "[54,5 °C|130 °F]",
		"98.6F":                              "98.6F",
		"1.250 °C, .25 °C or 200,250 °C":     "1.250 °C, .25 °C or 200,250 °C",
		"Freeze at -18 °C.":                  "Freeze at [-18 °C|0 °F].",
		"−20–-18 °C":                         "[−20–-18 °C|-4–0 °F]",
		"Oven-180 to 200 °C":                 "Oven-[180 to 200 °C|350–400 °F]",
		"Step2-180 to 200 °C":                "Step2-[180 to 200 °C|350–400 °F]",
		"Keep between -20 and -18 °C":        "Keep between [-20 and -18 °C|-4–0 °F]",
		"180–200 °C (350–500 °F)":            "[180–200 °C|350–400 °F] ([350–500 °F|180–260 °C])",
		"180–200 °C (350–400 °F)":            "180–200 °C (350–400 °F)",
		"180 °C (350–400 °F)":                "180 °C (350–400 °F)",
		"180–200 °C (350 °F)":                "180–200 °C (350 °F)",
		"110 °C (255 °F)":                    "110 °C (255 °F)",
		"-20–00 °F (-29–50 °C)":              "[-20–00 °F|-29–-18 °C] ([-29–50 °C|-20–122 °F])",
		"Oven-180 °C, oven – 180 °C":         "Oven-[180 °C|350 °F], oven – [180 °C|350 °F]",
		"180°C,350°F,75°C and ,75°C":         "180°C,350°F,[75°C|167 °F] and ,75°C",
		"Freeze at - 18 °C, or − 18 °C":      "Freeze at - 18 °C, or − 18 °C",
		"Oven - 180 °C, inside – 63 °C":      "Oven - [180 °C|350 °F], inside – [63 °C|145 °F]",
		"149.9–150 °C, 150–149.9 °C":         "[149.9–150 °C|300 °F], [150–149.9 °C|300 °F]",
		",75°C":                              ",75°C",
		"x350F,75°C":                         "x350F,75°C",
		"-180C and x350F":                    "[-180C|-292 °F] and x350F",
		"5-10 °C, 100-1000 °F":               "5-10 °C, 100-1000 °F",
		"100 g of 70% cacao, 200 Cals, 5 °C": "100 g of 70% cacao, 200 Cals, 5 °C",
	} {
		var got, back strings.Builder
		for _, p := range Temperatures(text) {
			back.WriteString(p.Text)
			if p.Other == "" {
				got.WriteString(p.Text)
			} else {
				got.WriteString("[" + p.Text + "|" + p.Other + "]")
			}
		}
		if got.String() != want || back.String() != text {
			t.Errorf("%q: %q, want %q", text, got.String(), want)
		}
	}
}

func TestCutNumber(t *testing.T) {
	for s, want := range map[string]struct {
		n    float64
		rest string
	}{
		"12 muffins": {12, "muffins"}, "2 pots of jam": {2, "pots of jam"}, "1-2 cans": {1, "cans"},
		"a jar": {1, "jar"}, "Un pot": {1, "pot"}, "a chicken": {0, "a chicken"},
		"2 T-bone steaks": {2, "T-bone steaks"}, "2 rib-eye steaks": {2, "rib-eye steaks"}, "a T-bone steak": {1, "T-bone steak"}, "1 kg-2 kg": {0, "1 kg-2 kg"},
	} {
		if a, rest := CutNumber(s); a.Low != want.n || a.Unit != "" || rest != want.rest {
			t.Errorf("%q: %+v, %q", s, a, rest)
		}
	}
}
