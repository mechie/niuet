package main

import "github.com/mechie/niuet/internal/i18n"

// messages are the demo site's landing page's.
var messages = i18n.Catalog{"en": en, "ca": ca}

var en = map[string]string{
	"site.title":       "Niuet: a home’s recipes, kitchen and lists",
	"site.heading":     "A home’s recipes, kitchen and lists",
	"site.lead":        "Every version of a recipe and how each cook of it went, what’s in the kitchen, and the notes and lists you share.",
	"site.where":       "Niuet runs on a machine of your own, for the people you live with. Here you can try it on an invented house.",
	"site.switch":      "Català", // typos:ignore-line
	"site.open":        "Open the demo",
	"site.downloading": "Downloading…",
	"site.starting":    "Opening…",
	"site.limits":      "It’s about %d MB. It runs inside your browser, and what you do in it stays there.",
	"site.failed":      "The demo couldn’t open. Try again, or in another browser: it may not work in a private window.",
	"site.noscript":    "The demo needs JavaScript, because the whole app runs inside the browser. The app itself doesn’t.",
	"site.recipe":      "Every change to a recipe is kept, with why.",
	"site.recipe.alt":  "A recipe’s page: a drawing of the dish, each person’s rating, and the ingredients of the version you cook now.",
	"site.cooking":     "Cook it step by step, with the screen on.",
	"site.cooking.alt": "One step of a recipe in large text, what goes in it and a timer.",
	"site.list":        "Tick off the shopping, with or without signal.",
	"site.list.alt":    "A shopping list, with some things ticked and others not.",
}
