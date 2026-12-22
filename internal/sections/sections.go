// Package sections lists the parts of the app, for each of the commands
// that runs it. Sections meet here and in the shell (internal/web), never
// in each other.
package sections

import (
	"github.com/mechie/niuet/internal/cooking"
	"github.com/mechie/niuet/internal/lists"
	"github.com/mechie/niuet/internal/notes"
	"github.com/mechie/niuet/internal/web"
)

// All are the sections, in the order of their tabs.
func All() []web.Section {
	return []web.Section{cooking.Section(), lists.Section(), notes.Section()}
}
