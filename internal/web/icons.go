package web

import (
	"fmt"
	"html/template"
)

// icons are the interface's line icons: 24-unit paths drawn with a 2px
// round stroke in the text colour (app.css, svg.icon). An icon is
// decoration: the button or link around it carries the label.
var icons = map[string]string{
	"back":     "M14.5 5.5L8 12l6.5 6.5",
	"chevron":  "M9.5 5.5L16 12l-6.5 6.5",
	"recipes":  "M4 10.500h16v5.500a4 4 0 0 1-4 4H8a4 4 0 0 1-4-4zM2 12.500h2M20 12.500h2M8.500 7c0-1.500 1-1.500 1-3M14 7c0-1.500 1-1.500 1-3",
	"search":   "M11 4.500a6.500 6.500 0 1 0 0 13 6.500 6.500 0 0 0 0-13zM20 20l-4.300-4.300",
	"arrow":    "M5 12h14M13 6l6 6-6 6",
	"minus":    "M5 12h14",
	"plus":     "M12 5v14M5 12h14",
	"settings": "M10.300 3h3.400l.6 2.600 1.900 1.100 2.500-.8 1.700 2.900-1.900 1.900v2.600l1.900 1.900-1.700 2.900-2.500-.8-1.900 1.100-.6 2.600h-3.400l-.6-2.600-1.900-1.100-2.500.8-1.700-2.900 1.900-1.900v-2.600L3.600 8.800l1.700-2.900 2.500.8 1.900-1.100zM12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z",
	"close":    "M6 6l12 12M18 6L6 18",
	"share":    "M12 14.5V3.5M8 7.5l4-4 4 4M6 11H5v9.5h14V11h-1",
	"link":     "M10 14a4 4 0 0 0 6 .400l3-3a4 4 0 0 0-5.700-5.700l-1.300 1.300M14 10a4 4 0 0 0-6-.400l-3 3a4 4 0 0 0 5.700 5.700l1.300-1.300",
	"copy":     "M9 9h10v10H9zM5 15V5h10",
	"bell":     "M6.500 16.500V11a5.500 5.500 0 0 1 11 0v5.500l1.500 1.500H5zM10.500 21h3",
	"check":    "M5 12.5l4.500 4.500L19 7.500",
	"history":  "M4 12a8 8 0 1 0 2.600-5.900M4 4.500v4h4M12 8v4.300l2.800 1.700",
	"edit":     "M4 20l1-4L16 5l3 3L8 19zM14 7l3 3",
	"trash":    "M4.500 7h15M9 7V4.500h6V7M6.500 7l1 12.500h9l1-12.500M10.500 11v5M13.500 11v5",
	"archive":  "M4 5h16v4H4zM5.500 9v10h13V9M10 13h4",
	"more":     "M5.500 12h.01M12 12h.01M18.500 12h.01",
	"kitchen":  "M8 3h8v3.500H8zM7 6.500h10a2 2 0 0 1 2 2V19a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V8.500a2 2 0 0 1 2-2zM5 13h14",
	"out":      "M8 3h8v3.500H8zM7 6.500h10a2 2 0 0 1 2 2V19a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V8.500a2 2 0 0 1 2-2zM9.500 11.500l5 5M14.500 11.500l-5 5",
	"lists":    "M4 7l1.700 1.700L9 5.400M4 16.500l1.700 1.700L9 14.900M13 7.500h7M13 17h7",
	"notes":    "M5 4h14v10.500L13.500 20H5zM19 14.500h-5.500V20M8.500 8.500h7M8.500 12h4",
	"pin":      "M9 4h6l-1 6 3 3.500H7L10 10zM12 13.500V20",
	"timer":    "M12 6a7.500 7.500 0 1 0 0 15 7.500 7.500 0 0 0 0-15zM12 10v3.500l2.300 1.500M9.500 2.800h5",
	"camera":   "M4 8h3.500L9 5.500h6L16.500 8H20v11H4zM12 10.200a3 3 0 1 0 0 6 3 3 0 0 0 0-6z",
	"download": "M12 4v11M7.500 10.500L12 15l4.500-4.500M5 19.500h14",
	"undo":     "M8.500 5L4 9.500 8.500 14M4 9.500h10a5 5 0 0 1 0 10h-3",
}

// icon draws one of icons, or fails the page on an unknown name.
func icon(name string) (template.HTML, error) {
	d, ok := icons[name]
	if !ok {
		return "", fmt.Errorf("no icon %q", name)
	}
	// #nosec G203 -- d comes from the constant table above.
	return template.HTML(`<svg class="icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><path d="` + d + `"/></svg>`), nil
}
