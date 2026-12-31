package cooking

import "github.com/mechie/niuet/internal/web"

// Section is the section as the shell takes it.
func Section() web.Section {
	return web.Section{
		Name:      "cooking",
		Templates: templates(),
		Pages:     pageTypes,
		Funcs:     funcs,
		Routes:    routes,
		Tabs: []web.Tab{
			{Path: home, Label: "cooking.recipes", Icon: "recipes"},
			{Path: kitchenTab, Label: "cooking.kitchen", Icon: "kitchen"},
		},
		Share:    share,
		Messages: Messages,
		Kinds: []string{
			"recipe.add", "recipe.edit", "recipe.details", "recipe.archive", "recipe.unarchive", "recipe.restore", "recipe.check", "recipe.delete",
			"recipe.note", "recipe.note.edit", "recipe.note.delete",
			"cook.log", "cook.edit", "cook.rate", "cook.unrate", "cook.delete",
			"photo.add", "photo.edit", "photo.cover", "photo.remove",
			"stock.add", "stock.move", "stock.out", "stock.back", "stock.edit", "stock.remove",
			"taste.add", "taste.edit", "taste.remove", "guest.add", "guest.edit", "guest.remove", "equipment.add", "equipment.edit", "equipment.remove",
			"house_note.add", "house_note.edit", "house_note.remove", "icon.add", "icon.edit", "icon.remove", "icon.show", "kitchen.update",
			"cooking.import",
		},
		RunsOut:      []string{"stock.out"},
		Stock:        web.Stock{Got: Got, NotGot: NotGot},
		Export:       Export,
		Tools:        Tools,
		Instructions: instructions,
	}
}
