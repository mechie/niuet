package amount

import (
	"math"

	"github.com/mechie/niuet/internal/words"
)

type system int

const (
	none system = iota // a count: a clove, a dash
	metric
	us
)

type unit struct {
	system system
	volume bool
	size   float64 // in ml or g
	// How to round an amount in it that was scaled.
	scaled func(float64) float64
	names  []string // singular and plural, in English, Catalan and Spanish
}

// units are the units the app knows, by the code recipes keep. The cup
// and the spoons are the US ones. unit.CODE is each one's message.
var units = map[string]unit{
	"":       {scaled: spoons},
	"g":      {metric, false, 1, fine, []string{"g", "gr", "gram", "grams", "gramme", "grammes", "gramo", "gramos"}},
	"kg":     {metric, false, 1000, hundredths, []string{"kg", "kilo", "kilos", "kilogram", "kilograms", "quilo", "quilos", "quilogram", "quilograms", "kilogramo", "kilogramos"}},
	"mg":     {metric, false, .001, fine, []string{"mg", "milligram", "milligrams"}},
	"ml":     {metric, true, 1, fine, []string{"ml", "cc", "milliliter", "milliliters", "millilitre", "millilitres", "mililitro", "mililitros"}},
	"cl":     {metric, true, 10, hundredths, []string{"cl", "centiliter", "centiliters", "centilitre", "centilitres"}},
	"dl":     {metric, true, 100, hundredths, []string{"dl", "deciliter", "deciliters", "decilitre", "decilitres"}},
	"l":      {metric, true, 1000, hundredths, []string{"l", "liter", "liters", "litre", "litres", "litro", "litros"}},
	"tsp":    {us, true, cup / 48, spoons, []string{"tsp", "tsps", "t", "teaspoon", "teaspoons", "culleradeta", "culleradetes", "cullereta", "culleretes", "cucharadita", "cucharaditas"}},
	"tbsp":   {us, true, cup / 16, spoons, []string{"tbsp", "tbsps", "tbs", "tablespoon", "tablespoons", "cullerada", "cullerades", "cucharada", "cucharadas"}},
	"fl_oz":  {us, true, cup / 8, spoons, []string{"fl oz", "floz", "fl ounce", "fl ounces", "unca liquida", "unces liquides"}}, // typos:ignore-line
	"cup":    {us, true, cup, spoons, []string{"cup", "cups", "c", "tassa", "tasses", "taza", "tazas"}},
	"pint":   {us, true, 2 * cup, spoons, []string{"pint", "pints", "pt", "pinta", "pintes"}},
	"quart":  {us, true, 4 * cup, spoons, []string{"quart", "quarts", "qt", "qts", "quart de galo", "quarts de galo"}},
	"gallon": {us, true, 16 * cup, spoons, []string{"gallon", "gallons", "gal", "galo", "galons"}},
	"oz":     {us, false, 28.349523125, spoons, []string{"oz", "ounce", "ounces", "unca", "unces", "onza", "onzas"}},
	"lb":     {us, false, 453.59237, spoons, []string{"lb", "lbs", "pound", "pounds", "lliura", "lliures", "libra", "libras"}},

	"dash":    {scaled: spoons, names: []string{"dash", "dashes", "polsim", "polsims"}},
	"pinch":   {scaled: spoons, names: []string{"pinch", "pinches", "pessic", "pessics", "pizca", "pizcas"}},
	"drop":    {scaled: spoons, names: []string{"drop", "drops", "gota", "gotes", "gotas"}},
	"splash":  {scaled: spoons, names: []string{"splash", "splashes", "raig", "raigs", "rajoli", "chorrito", "chorritos"}},
	"handful": {scaled: spoons, names: []string{"handful", "handfuls", "grapat", "grapats", "punado", "punados"}},
	"clove":   {scaled: spoons, names: []string{"clove", "cloves", "gra", "grans", "diente", "dientes"}},
	"slice":   {scaled: spoons, names: []string{"slice", "slices", "llesca", "llesques", "rodanxa", "rodanxes", "rebanada", "rebanadas"}},
	"sprig":   {scaled: spoons, names: []string{"sprig", "sprigs", "branca", "branques", "brot", "brots", "ramita", "ramitas"}},
	"bunch":   {scaled: spoons, names: []string{"bunch", "bunches", "manat", "manats", "manojo", "manojos"}},
	"leaf":    {scaled: spoons, names: []string{"leaf", "leaves", "fulla", "fulles", "hoja", "hojas"}},
	"stalk":   {scaled: spoons, names: []string{"stalk", "stalks", "rib", "ribs", "tija", "tiges", "tallo", "tallos"}},
	"piece":   {scaled: spoons, names: []string{"piece", "pieces", "pc", "pcs", "tros", "trossos", "trozo", "trozos"}},
	"can":     {scaled: spoons, names: []string{"can", "cans", "tin", "tins", "llauna", "llaunes", "lata", "latas"}},
	"jar":     {scaled: spoons, names: []string{"jar", "jars", "pot", "pots", "tarro", "tarros"}},
	"packet":  {scaled: spoons, names: []string{"packet", "packets", "package", "packages", "pkg", "pack", "packs", "paquet", "paquets", "paquete", "paquetes"}},
	"stick":   {scaled: spoons, names: []string{"stick", "sticks", "barra", "barres"}},
}

// cup is the US cup, in ml.
const cup = 236.5882365

// named finds a unit's code by any of its names.
var named = func() map[string]string {
	m := map[string]string{}
	for code, u := range units {
		for _, n := range u.names {
			m[words.Fold(n)] = code
		}
	}
	return m
}()

// Units are the codes a recipe can keep.
func Units() []string {
	var out []string
	for code := range units {
		if code != "" {
			out = append(out, code)
		}
	}
	return out
}

// fractions are the parts of a spoon, a cup or an egg people measure.
var fractions = []float64{0, 1. / 8, 1. / 4, 1. / 3, 1. / 2, 2. / 3, 3. / 4, 1}

// spoons rounds to a fraction someone can measure, and to a whole one
// from ten up. Nothing rounds to nothing.
func spoons(v float64) float64 {
	if v >= 10 {
		return math.Round(v)
	}
	whole, part := math.Modf(v)
	best := fractions[0]
	for _, f := range fractions {
		if math.Abs(part-f) < math.Abs(part-best) {
			best = f
		}
	}
	return atLeast(whole+best, v, fractions[1])
}

// fine rounds grams and millilitres: to halves under ten, and as close as
// a scale for spices goes where a half would be a good part of it.
func fine(v float64) float64 {
	switch {
	case v < 1:
		return atLeast(math.Round(v*20)/20, v, .05)
	case v < 3:
		return math.Round(v*10) / 10
	case v < 10:
		return math.Round(v*2) / 2
	}
	return math.Round(v)
}

func hundredths(v float64) float64 { return atLeast(math.Round(v*100)/100, v, .01) }

// atLeast keeps some of what there was some of.
func atLeast(rounded, v, least float64) float64 {
	if rounded == 0 && v > 0 {
		return least
	}
	return rounded
}

// Converts reports whether a can be shown in the other system: a cup in
// millilitres, but not a clove, nor a few grams, which no one weighs in
// ounces.
func (a Amount) Converts() bool {
	u := units[a.Unit]
	return a.Low > 0 && u.system != none && (u.system == us || u.volume || a.Low*u.size >= 7)
}

// Convert is a in the other system, US or metric, rounded to what someone
// can measure. A volume stays a volume and a weight a weight, since going
// between them takes knowing what it's of. One that doesn't convert comes
// back as it was.
func (a Amount) Convert() Amount {
	if !a.Converts() {
		return a
	}
	from := units[a.Unit]
	low, high := a.Low*from.size, a.High*from.size
	to, round := from.other(max(low, high))
	size := units[to].size
	// What the end of a range takes can be too big to measure its start.
	if math.Abs(round(low/size)*size-low) > low/2 {
		to, round = from.other(low)
		size = units[to].size
	}
	return between(round(low/size), round(high/size), to)
}

// other picks the unit of the other system to measure v ml or g with, and
// how to round in it.
func (u unit) other(v float64) (string, func(float64) float64) {
	switch {
	case u.system == us:
		return toMetric(v, u.volume)
	case u.volume:
		return toUSVolume(v)
	case v < units["lb"].size:
		return "oz", ounces
	}
	return "lb", spoons
}

func toMetric(v float64, volume bool) (string, func(float64) float64) {
	small, big := "g", "kg"
	if volume {
		small, big = "ml", "l"
	}
	// 1000 of the small, once rounded.
	if v >= 995 {
		return big, func(v float64) float64 { return math.Round(v*20) / 20 }
	}
	return small, scale
}

// scale rounds to the marks of a kitchen scale or a measuring jug.
func scale(v float64) float64 {
	step := 1.
	switch {
	case v >= 100:
		step = 10
	case v >= 20:
		step = 5
	}
	if v < 3 {
		return atLeast(math.Round(v*2)/2, v, .5)
	}
	return math.Round(v/step) * step
}

// ounces rounds to a fraction, and to whole ones from four up.
func ounces(v float64) float64 {
	if v >= 4 {
		return math.Round(v)
	}
	return spoons(v)
}

// toUSVolume picks what someone would measure v millilitres with: cups
// only where a fraction of one comes close, as 100 ml is far from both
// ⅓ and ½ cup.
func toUSVolume(v float64) (string, func(float64) float64) {
	cups := v / cup
	switch {
	case v < 14:
		return "tsp", spoons
	case v < 55:
		return "tbsp", halves
	case cups < 1 && math.Abs(spoons(cups)-cups) > .05*cups:
		return "tbsp", halves
	case cups < 10:
		return "cup", spoons
	}
	return "quart", halves
}

func halves(v float64) float64 { return math.Round(v*2) / 2 }
