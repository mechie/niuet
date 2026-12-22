package cooking

var ca = map[string]string{
	"act.recipe.add":         "%s: recepta afegida",
	"act.recipe.edit":        "%s: recepta canviada",
	"act.recipe.details":     "%s: detalls canviats",
	"act.recipe.archive":     "%s: recepta arxivada",
	"act.recipe.unarchive":   "%s: recepta treta de l'arxiu",
	"act.recipe.restore":     "%s: versió anterior recuperada",
	"act.recipe.delete":      "%s: recepta eliminada",
	"act.recipe.note":        "%s: nota afegida",
	"act.recipe.note.edit":   "%s: nota canviada",
	"act.recipe.note.delete": "%s: nota treta",
	"act.cook.log":           "%s: s'ha cuinat",
	"act.cook.edit":          "%s: cuinada canviada",
	"act.cook.rate":          "%s: valoració afegida",
	"act.cook.unrate":        "%s: valoració treta",
	"act.cook.delete":        "%s: cuinada treta",

	"cooking.error.title":      "La recepta necessita un títol.",
	"cooking.error.dish":       "Aquest plat no es pot dibuixar: tria entre les paraules que coneix.",
	"cooking.error.yield":      "La quantitat que en surt ha de ser un número, o un interval que vagi pujant.",
	"cooking.error.time":       "El temps ha de ser en minuts, i la part activa no pot ser més llarga que el total.",
	"cooking.error.ingredient": "Cada ingredient necessita un nom.",
	"cooking.error.note":       "Primer escriu alguna cosa.",
	"cooking.error.date":       "Això no és una data.",
	"cooking.error.rating":     "Les valoracions van de mitja estrella a cinc, una per persona.",
}
