package cooking

var en = map[string]string{
	"act.recipe.add":         "Added %s",
	"act.recipe.edit":        "Changed %s",
	"act.recipe.details":     "Changed the details of %s",
	"act.recipe.archive":     "Archived %s",
	"act.recipe.unarchive":   "Took %s out of the archive",
	"act.recipe.restore":     "Went back to an earlier %s",
	"act.recipe.delete":      "Deleted %s",
	"act.recipe.note":        "Added a note to %s",
	"act.recipe.note.edit":   "Changed a note on %s",
	"act.recipe.note.delete": "Removed a note from %s",
	"act.cook.log":           "Cooked %s",
	"act.cook.edit":          "Changed a cook of %s",
	"act.cook.rate":          "Rated %s",
	"act.cook.unrate":        "Took back a rating of %s",
	"act.cook.delete":        "Removed a cook of %s",

	"cooking.error.title":      "A recipe needs a title.",
	"cooking.error.dish":       "That dish can't be drawn: pick from the words it knows.",
	"cooking.error.yield":      "How much it makes has to be a number, or a range that goes up.",
	"cooking.error.time":       "The time has to be in minutes, and the active part no longer than the total.",
	"cooking.error.ingredient": "Every ingredient needs a name.",
	"cooking.error.note":       "Write something first.",
	"cooking.error.date":       "That isn't a date.",
	"cooking.error.rating":     "Ratings go from half a star to five, one per person.",
}
