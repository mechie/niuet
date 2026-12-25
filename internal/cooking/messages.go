package cooking

import (
	"maps"

	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/i18n"
)

// Messages are the section's texts, with the units.
var Messages = func() i18n.Catalog {
	c := i18n.Catalog{"en": en, "ca": ca}
	for lang, units := range amount.Messages {
		maps.Copy(c[lang], units)
	}
	return c
}()
