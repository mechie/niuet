package amount

import "github.com/mechie/niuet/internal/i18n"

// Messages are the units, as shown after a number.
var Messages = i18n.Catalog{
	"en": forms([][3]string{
		{"g", "g", "g"}, {"kg", "kg", "kg"}, {"mg", "mg", "mg"},
		{"ml", "ml", "ml"}, {"cl", "cl", "cl"}, {"dl", "dl", "dl"}, {"l", "l", "l"},
		{"tsp", "tsp", "tsp"}, {"tbsp", "tbsp", "tbsp"}, {"fl_oz", "fl oz", "fl oz"}, {"cup", "cup", "cups"},
		{"pint", "pint", "pints"}, {"quart", "quart", "quarts"}, {"gallon", "gallon", "gallons"},
		{"oz", "oz", "oz"}, {"lb", "lb", "lb"},
		{"dash", "dash", "dashes"}, {"pinch", "pinch", "pinches"}, {"drop", "drop", "drops"},
		{"splash", "splash", "splashes"}, {"handful", "handful", "handfuls"}, {"clove", "clove", "cloves"},
		{"slice", "slice", "slices"}, {"sprig", "sprig", "sprigs"}, {"bunch", "bunch", "bunches"},
		{"leaf", "leaf", "leaves"}, {"stalk", "stalk", "stalks"}, {"piece", "piece", "pieces"},
		{"can", "can", "cans"}, {"jar", "jar", "jars"}, {"packet", "packet", "packets"}, {"stick", "stick", "sticks"},
	}),
	"ca": forms([][3]string{
		{"g", "g", "g"}, {"kg", "kg", "kg"}, {"mg", "mg", "mg"},
		{"ml", "ml", "ml"}, {"cl", "cl", "cl"}, {"dl", "dl", "dl"}, {"l", "l", "l"},
		{"tsp", "culleradeta", "culleradetes"}, {"tbsp", "cullerada", "cullerades"}, {"fl_oz", "unça líquida", "unces líquides"},
		{"cup", "tassa", "tasses"}, {"pint", "pinta", "pintes"}, {"quart", "quart de galó", "quarts de galó"},
		{"gallon", "galó", "galons"}, {"oz", "unça", "unces"}, {"lb", "lliura", "lliures"},
		{"dash", "polsim", "polsims"}, {"pinch", "pessic", "pessics"}, {"drop", "gota", "gotes"},
		{"splash", "raig", "raigs"}, {"handful", "grapat", "grapats"}, {"clove", "gra", "grans"},
		{"slice", "llesca", "llesques"}, {"sprig", "branca", "branques"}, {"bunch", "manat", "manats"},
		{"leaf", "fulla", "fulles"}, {"stalk", "tija", "tiges"}, {"piece", "tros", "trossos"},
		{"can", "llauna", "llaunes"}, {"jar", "pot", "pots"}, {"packet", "paquet", "paquets"}, {"stick", "barra", "barres"},
	}),
}

func forms(units [][3]string) map[string]string {
	m := map[string]string{}
	for _, u := range units {
		m["unit."+u[0]+".one"], m["unit."+u[0]+".other"] = u[1], u[2]
	}
	return m
}
