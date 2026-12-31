package cooking

import "github.com/mechie/niuet/internal/web"

// Section is the section as the shell takes it.
func Section() web.Section {
	return web.Section{
		Name:     "cooking",
		Messages: Messages,
		Kinds: []string{
			"recipe.add", "recipe.edit", "recipe.details", "recipe.archive", "recipe.unarchive", "recipe.restore", "recipe.delete",
			"recipe.note", "recipe.note.edit", "recipe.note.delete",
			"cook.log", "cook.edit", "cook.rate", "cook.unrate", "cook.delete",
		},
	}
}
