package cooking

import (
	"slices"
	"strings"

	"github.com/mechie/niuet/internal/words"
)

// What an ingredient's name says is in it, in English and Catalan. The
// longest name counts: the butter in "peanut butter" isn't
// milk. It's only ever a suggestion, for a person to check, so it's better
// that it says too much than too little.
var meanings = []struct {
	icons string // "" has none of them
	names string
}{
	{"", "coconut milk, coconut cream, llet de coco, crema de coco, rice milk, llet d'arròs, cocoa butter, mantega de cacau, butter bean, butter lettuce, cream of tartar"},
	{"", "rice noodle, fideus d'arròs, glass noodle, fideus de vidre, rice flour, farina d'arròs, rice paper, corn flour, potato flour, farina de blat de moro, blat de moro, corn tortilla, chickpea flour, gram flour, farina de cigró, coconut flour, buckwheat flour, buckwheat noodle, farina de fajol, corn bread, corn pasta, rice pasta, rice vermicelli"},
	{"", "oyster mushroom, nou moscada, beef tomato, steak seasoning, veggie burger, water chestnut, all nou, mustard green"},
	{"gluten", "gluten, wheat, blat, flour, farina, bread, pa, breadcrumb, crumb, pa ratllat, toast, torrada, pasta, spaghetti, espagueti, macaroni, macarró, penne, fusilli, rigatoni, ziti, tagliatelle, fettuccine, linguine, lasagne, lasagna, lasanya, caneló, orzo, gnocchi, nyoqui, noodle, fideu, ramen, udon, couscous, cuscús, bulgur, semolina, sèmola, barley, ordi, rye, sègol, spelt, espelta, farro, oat, oatmeal, civada, granola, muesli, malt, seitan, panko, tortilla, pita, naan, baguette, brioche, croissant, pastry, pasta fullada, massa, dough, massa mare, sourdough, pizza, biscuit, cookie, galeta, cracker, cake, beer, cervesa, filo, phyllo, wonton, gyoza, dumpling, oat milk, llet de civada, bun, panet, burger bun, hamburger bun, wholewheat, wholemeal, durum, kamut, freekeh, soba, vermicelli, spaghettini, pappardelle, tagliolini, farfalle, rotini, bucatini, conchiglie, cannelloni, bagel, ciabatta, focaccia, pitta, chapati, roti, pretzel, crouton, crostó, breadstick, rusk, matzo, crumpet, muffin, scone, magdalena, tempura"},
	{"gluten egg", "egg noodle, fideus a l'ou, fresh pasta, pasta fresca, ravioli, tortellini"},
	{"milk", "milk, llet, dairy, lactis, butter, mantega, ghee, buttermilk, cream, nata, crema de llet, sour cream, crème fraîche, cheese, formatge, yoghurt, yogurt, iogurt, kefir, quark, parmesan, parmesà, parmigiano, pecorino, mozzarella, burrata, feta, ricotta, mascarpone, cheddar, gruyère, emmental, manchego, gorgonzola, roquefort, brie, camembert, halloumi, paneer, mató, recuit, whey, ice cream, gelat, condensed milk, dulce de leche, dolç de llet, milk chocolate, xocolata amb llet, white chocolate, xocolata blanca, gouda, stilton, edam, provolone, taleggio, asiago, comté, havarti, colby, monterey jack, grana padano, idiazabal, mahón, tetilla, garrotxa, reblochon, raclette, munster, queso, labneh, skyr, tzatziki, raita, lactose, lactosa, casein, caseïna"},
	{"milk gluten", "béchamel, beixamel, roux"},
	{"milk egg", "custard, crema catalana, hollandaise, holandesa"},
	{"milk egg gluten", "pancake, crêpe, crep, waffle, gofra"},
	{"egg", "egg, ou, yolk, rovell, clara d'ou, meringue, merenga, mayonnaise, mayo, maionesa, allioli, aioli, omelette, frittata"},
	{"peanuts", "peanut, cacauet, groundnut, peanut butter, mantega de cacauet, crema de cacauet, satay"},
	{"nuts", "nut, fruit sec, fruita seca, nut butter, almond, ametlla, almond milk, llet d'ametlla, almond flour, farina d'ametlla, almond butter, walnut, nous, hazelnut, avellana, cashew, anacard, cashew butter, pistachio, pistatxo, festuc, pecan, pacana, macadamia, macadàmia, chestnut, castanya, pine nut, pinyó, praline, praliné, marzipan, massapà, frangipane, romesco"},
	{"nuts milk", "pesto, nutella, gianduja"},
	{"soy", "soy, soya, soja, soybean, soy milk, soya milk, llet de soja, tofu, tempeh, edamame, miso, tamari, natto, bean curd"},
	{"soy gluten", "soy sauce, soya sauce, salsa de soja, shoyu, teriyaki, hoisin"},
	{"sesame", "sesame, sèsam, tahini, tahina, hummus, houmous, za'atar, dukkah, gomasio, halva, halvah, baba ganoush"},
	{"fish", "fish, peix, salmon, salmó, tuna, tuna steak, tonyina, cod, bacallà, hake, lluç, anchovy, anxova, seitó, sardine, sardina, mackerel, verat, trout, truita de riu, sea bass, llobarro, bream, orada, monkfish, sole, llenguado, halibut, haddock, bonito, dashi, caviar, roe, fish sauce, salsa de peix, worcestershire, salsa perrins, swordfish, catfish, rap, rajada, skate, snapper, grouper, mero, perch, tilapia, pollock, pollack, plaice, flounder, turbot, herring, arengada, kipper, whitebait, whiting, sprat, pilchard, eel, anguila, sturgeon, barramundi, bottarga, bonítol"},
	{"crustaceans", "crustacean, crustaci, prawn, shrimp, gamba, crab, cranc, lobster, llagosta, llagostí, llamàntol, langoustine, escamarlà, crayfish, crawfish, scampi, krill, cigala, nècora, percebe"},
	{"molluscs", "mollusc, mollusk, mol·lusc, mussel, musclo, clam, cloïssa, oyster, ostra, oyster sauce, salsa d'ostres, scallop, vieira, squid, calamar, cuttlefish, sípia, sèpia, octopus, pop, snail, cargol, cockle, escopinya, navalla, calamari, calamarsó, whelk, periwinkle, abalone, conch, escargot, tallarina"},
	{"crustaceans molluscs", "shellfish, marisc"},
	{"crustaceans molluscs fish", "seafood"},
	{"crustaceans fish", "surimi, crab stick"},
	{"celery", "celery, api, celeriac, api-rave, stock, broth, brou"},
	{"celery gluten", "stock cube, stock powder, bouillon, pastilla de brou, bouillon cube"},
	{"mustard", "mustard, mostassa, dijon"},
	{"lupin", "lupin, lupine, tramús, llobí"},
	{"sulphites", "sulphite, sulfite, sulfit, wine, vi, wine vinegar, vinagre de vi, sherry, xerès, cider, sidra, cava, prosecco, champagne, xampany, vermouth, vermut, raisin, pansa, sultana, dried apricot, orellana"},
	{"beef", "beef, vedella, veal, ox, oxtail, bou, brisket, steak, entrecot, bistec, bresaola, pastrami, corned beef, sirloin, ribeye, rump"},
	{"pork", "pork, porc, bacon, ham, pernil, cansalada, sausage, salsitxa, botifarra, chorizo, xoriço, salami, fuet, llonganissa, pancetta, prosciutto, guanciale, speck, lard, llard, sobrassada, mortadella, gelatine, gelatin, gelatina, gammon, lardon, pepperoni, frankfurter, hot dog, chipolata, nduja, coppa, jamón, salchichón, espetec, secallona, pig"},
	{"beef pork", "mince, minced meat, ground meat, carn picada, meatball, mandonguilla, burger, hamburger, hamburguesa"},
	{"poultry", "poultry, aviram, chicken, pollastre, turkey, gall dindi, indiot, duck, ànec, goose, oca, quail, guatlla, hen, gallina, chicken sausage, turkey bacon, turkey ham, pernil de gall dindi, chicken burger, turkey burger, turkey mince, capó, pheasant, faisà, foie, foie gras"},
	{"lamb", "lamb, xai, corder, mutton, moltó, lamb mince"},
	{"beef pork poultry lamb", "meat, carn"},
	// It says what it isn't.
	{notIn + "milk egg fish crustaceans molluscs beef pork poultry lamb", "vegan, vegà, vegana, plant based"},
	{notIn + "fish crustaceans molluscs beef pork poultry lamb", "vegetarian, vegetarià, vegetariana, veggie"},
}

// notIn starts the icons that a name takes out of what the rest of it says.
const notIn = "- "

// kinds are the names of a whole icon. Without one of these, something has
// none of it; without "cream", it can still have milk.
const kinds = "gluten, milk, llet, dairy, lactis, egg, ou, peanut, cacauet, nut, fruit sec, fruita seca, soy, soya, soja, sesame, sèsam, fish, peix, crustacean, crustaci, mollusc, mollusk, mol·lusc, shellfish, marisc, seafood, celery, api, mustard, mostassa, lupin, lupine, tramús, sulphite, sulfite, sulfit, beef, vedella, pork, porc, poultry, aviram, lamb, xai, corder, meat, carn"

// A meaning is what a name, as its words, says is in something.
type meaning struct {
	name  []string
	icons []string
	not   bool
	kind  bool // it's one of kinds
}

// meant are the meanings by each form of the first word of their name.
var meant = func() map[string][]meaning {
	out, all := map[string][]meaning{}, strings.Split(kinds, ", ")
	for _, m := range meanings {
		icons, not := strings.CutPrefix(m.icons, notIn)
		for name := range strings.SplitSeq(m.names, ", ") {
			n := meaning{words.Of(name), strings.Fields(icons), not, slices.Contains(all, name)}
			for _, w := range words.Singulars(n.name[0]) {
				out[w] = append(out[w], n)
			}
		}
	}
	return out
}()

// read is what an ingredient's name says is in it, of the icons every
// house has. Of two ("butter or vegan butter", "milk and vegan cream")
// it's what either has.
func read(name string) []string {
	var out []string
	var clauses [][]string // of the one it's at
	end := func() {
		for _, code := range readOne(clauses) {
			if !slices.Contains(out, code) {
				out = append(out, code)
			}
		}
		clauses = nil
	}
	for part := range strings.FieldsFuncSeq(name, func(r rune) bool { return strings.ContainsRune("/+&", r) }) {
		for clause := range strings.FieldsFuncSeq(part, func(r rune) bool { return strings.ContainsRune(",;:()", r) }) {
			var in []string
			for _, w := range words.Of(clause) {
				if slices.Contains(joins, w) {
					clauses = append(clauses, in)
					in = nil
					end()
					continue
				}
				in = append(in, w)
			}
			clauses = append(clauses, in)
		}
		end()
	}
	return out
}

// readOne is read for one thing. What a clause says it hasn't is so of all
// of it ("butter, vegan"), unless that's of a food the clause names itself
// ("beef, vegan mince").
func readOne(clauses [][]string) []string {
	var out, not []string
	sure := !slices.ContainsFunc(slices.Concat(clauses...), func(w string) bool { return slices.Contains(maybe, w) })
	for _, in := range clauses {
		has, hasNot := readClause(in)
		if len(has) == 0 {
			not = append(not, hasNot...)
		}
		out = append(out, slices.DeleteFunc(has, func(code string) bool { return sure && slices.Contains(hasNot, code) })...)
	}
	return slices.DeleteFunc(out, func(code string) bool { return sure && slices.Contains(not, code) })
}

func readClause(in []string) (has, not []string) {
	for i := 0; i < len(in); {
		n := 1
		if m := meaningAt(in[i:]); m != nil {
			n = len(m.name)
			switch {
			case m.not:
				if !slices.ContainsFunc(in[:i], func(w string) bool { return slices.Contains(without, w) }) { // "non-vegan"
					not = append(not, m.icons...)
				}
			case (i > 0 && slices.Contains(without, in[i-1])) != (i+n < len(in) && slices.Contains(free, in[i+n])): // both: "non-gluten-free"
				if m.kind {
					not = append(not, m.icons...)
				}
			default:
				has = append(has, m.icons...)
			}
		}
		i += n
	}
	return has, not
}

// "Without milk", "non-dairy", "gluten-free".
var (
	without = []string{"without", "sense", "no", "non"}
	free    = []string{"free", "lliure"}
	// joins come between two foods. Here and below, words are as words.Of has them.
	joins = []string{"or", "o", "and", "i", "with", "amb", "plus", "mes", "but", "pero", "instead", "rather", "lloc"}
	// "Gluten-free if needed", "not vegan": what it hasn't isn't sure.
	maybe = []string{"if", "si", "not", "for", "per", "can", "pot", "optional", "optionally", "opcional", "isn", "aren", "almost", "mostly", "quasi"}
)

// meaningAt is the longest name that in starts with, or nil.
func meaningAt(in []string) (longest *meaning) {
	for _, w := range words.Singulars(in[0]) {
		for i, m := range meant[w] {
			if (longest == nil || len(m.name) > len(longest.name)) && startsWith(in, m.name) {
				longest = &meant[w][i]
			}
		}
	}
	return longest
}

func startsWith(in, name []string) bool {
	if len(name) > len(in) {
		return false
	}
	for i, w := range name {
		if !words.Named(w, in[i:i+1]) {
			return false
		}
	}
	return true
}

// names is whether an ingredient's words have what an icon of the house's
// own is looked for by.
func (i Icon) names(in []string) bool {
	return slices.ContainsFunc(append([]string{i.Name}, i.Words...), func(name string) bool {
		of := words.Of(name)
		for at := range in {
			if len(of) > 0 && startsWith(in[at:], of) {
				return true
			}
		}
		return false
	})
}
