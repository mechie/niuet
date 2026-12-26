package cooking

import (
	"fmt"
	"html/template"
	"math"
	"strings"
)

// A recipe's picture is drawn from its Dish: what it's served in, seen
// from above, filled with the food in its colour, with the toppings on it.
// Shapes sit on a 100-unit square.

type vessel struct {
	art  string
	area string // the path the food fills
	// Where toppings are strewn from, and how far.
	x, y, reach float64
}

const rim = "#f6f1e9"

var vessels = map[string]vessel{
	"plate": {`<circle cx="52" cy="55" r="42" fill="#d9cfc0"/><circle cx="50" cy="50" r="41" fill="#fffdf9" stroke="#cdbfac" stroke-width="2"/><circle cx="50" cy="50" r="33" fill="#e6dccd"/>`,
		"M50 19a31 31 0 1 0 0 62 31 31 0 1 0 0-62z", 50, 50, 1},
	"bowl": {`<circle cx="52" cy="55" r="40" fill="#b9ab98"/><circle cx="50" cy="50" r="40" fill="#7fb0ad"/><circle cx="50" cy="50" r="35" fill="` + rim + `"/>`,
		"M50 18a32 32 0 1 0 0 64 32 32 0 1 0 0-64z", 50, 50, 1},
	"pan": {`<path d="M78 78L95 95" stroke="#a9743f" stroke-width="11" stroke-linecap="round"/><circle cx="48" cy="52" r="39" fill="#b9ab98"/><circle cx="46" cy="47" r="39" fill="#3d3a39"/><circle cx="46" cy="47" r="34" fill="#57524f"/>`,
		"M46 16a31 31 0 1 0 0 62 31 31 0 1 0 0-62z", 46, 47, 1},
	"tray": {`<rect x="10" y="21" width="86" height="68" rx="15" fill="#b9ab98"/><rect x="7" y="16" width="86" height="68" rx="15" fill="#c56a4a"/><rect x="13" y="22" width="74" height="56" rx="10" fill="#8f452c"/>`,
		"M24 25H76a8 8 0 0 1 8 8V67a8 8 0 0 1-8 8H24a8 8 0 0 1-8-8V33a8 8 0 0 1 8-8z", 50, 50, 1},
	"glass": {`<path d="M25 12H79L72 88Q71 94 65 94H39Q33 94 32 88Z" fill="#d9cfc0"/><path d="M22 8H76L69 84Q68 90 62 90H36Q30 90 29 84Z" fill="#e3eeee"/>`,
		"M27.5 22H70.5L65 80Q64.5 85 60 85H38Q33.5 85 33 80Z", 49, 53, .6},
}

// colours are each a base and a darker shade for its marks.
var colours = map[string][2]string{
	"red": {"#b23a24", "#8c2a19"}, "orange": {"#d97a2b", "#b45f1b"}, "gold": {"#e8b445", "#c8922a"}, "brown": {"#96582a", "#6f3d1a"},
	"cream": {"#f3e3bf", "#dcc592"}, "green": {"#6d9a4f", "#4c7535"}, "pink": {"#d9798a", "#b85668"}, "cocoa": {"#5a3524", "#3f2317"},
}

func fill(food, base, shade string) string {
	const whole = `<path d="M0 0H100V100H0Z" fill="` // more than any dish holds, which clips it
	all := whole + base + `"/>`
	var b strings.Builder
	switch food {
	case "soup":
		return all + `<path d="M27 40q12-16 30-15M62 74q8-3 11-11" fill="none" stroke="` + shade + `" stroke-width="4" stroke-linecap="round" opacity=".55"/>`
	case "rice":
		return all + `<path d="M0 0H36Q58 50 38 100H0Z" fill="#fffaf0"/><path d="M24 36l3 1M31 52l3-1M22 60l3 1M34 68l3 1M33 30l3 1" stroke="#e2d6c0" stroke-width="2.6" stroke-linecap="round"/>`
	case "noodles":
		for y := 18; y < 92; y += 10 {
			fmt.Fprintf(&b, "M8 %dq10.5-9 21 0t21 0 21 0 21 0", y)
		}
		return all + `<path d="` + b.String() + `" fill="none" stroke="` + shade + `" stroke-width="3.2" stroke-linecap="round" opacity=".7"/>`
	case "pieces":
		return whole + `#fffaf0"/>` +
			`<path d="M28 42l22-6M56 33l18-1M26 56l20-5M52 49l24-4M30 69l18-6M55 63l20-5M46 78l16-4" stroke="` + shade + `" stroke-width="9.5" stroke-linecap="round"/>` +
			`<path d="M28 41l22-6M56 32l18-1M26 55l20-5M52 48l24-4M30 68l18-6M55 62l20-5M46 77l16-4" stroke="` + base + `" stroke-width="6.5" stroke-linecap="round"/>`
	case "bake":
		return all + `<path d="M-10 60L60-10M6 84L84 6M30 100L110 20M-10 30L70 110M14 14L94 94M46 6L110 70" stroke="` + shade + `" stroke-width="4.5" opacity=".6"/>`
	}
	// Leaves.
	for _, at := range [][3]int{{30, 34, 20}, {56, 28, -30}, {74, 48, 60}, {48, 52, 10}, {28, 62, -50}, {62, 72, 25}, {44, 78, -10}} {
		fmt.Fprintf(&b, `<path transform="translate(%d %d) rotate(%d)" d="M-13 0Q-8-12 0-9 9-13 13 0 8 12 0 8-9 12-13 0Z" fill="%s" opacity=".75"/>`, at[0], at[1], at[2], shade)
	}
	return all + b.String()
}

// toppings are drawn around 0,0.
var toppings = map[string]string{
	"carrot":   `<circle r="4.8" fill="#ec8a35"/><circle r="2" fill="#f7b063"/>`,
	"potato":   `<rect x="-5" y="-4.5" width="10" height="9" rx="1.8" fill="#f0cf94"/>`,
	"beans":    `<path d="M-5 1c0-6 10-6 10 0 0 4-3.5 3-5 1.5-1.5 1.5-5 2.5-5-1.5z" fill="#6b231b"/>`,
	"peas":     `<circle cx="-3" cy="1" r="3" fill="#7cb342"/><circle cx="3" cy="-1" r="3" fill="#5f9e2b"/>`,
	"herbs":    `<path d="M-6 0q6-7 12 0-6 7-12 0z" fill="#3f7d42"/>`,
	"mushroom": `<path d="M-6.5 0a6.5 6 0 0 1 13 0zM-2 0h4v4.5h-4z" fill="#ead9c0"/><path d="M-6.5 0a6.5 6 0 0 1 13 0z" fill="#a07a58"/>`,
	"egg":      `<ellipse rx="8" ry="6.8" fill="#fffdf6"/><circle r="3.5" fill="#f4b52e"/>`,
	"tomato":   `<circle r="5.3" fill="#d8412f"/><circle r="3" fill="#f07a5f"/>`,
	"cheese":   `<path d="M-6 4L6 4 6-1-3-5z" fill="#ffd24d"/><circle cx="2" cy="1.5" r="1.3" fill="#e0a92a"/>`,
	"chilli":   `<path d="M-6-3q3 8 12 5-8-1-9-6z" fill="#e0281c" stroke="#e0281c" stroke-width="1.5" stroke-linejoin="round"/>`,
	"seeds":    `<path d="M-5-2l1.5 1M2-4l1 1.5M-1 3l1.5-.5M5 2l1-1" stroke="#fff4dc" stroke-width="2.3" stroke-linecap="round"/>`,
	"berries":  `<circle cx="-3" cy="1" r="3.6" fill="#4b5fa6"/><circle cx="3.5" cy="-1.5" r="3.6" fill="#7a3f7d"/>`,
}

// Draw is the dish as an image; a plain one is an empty plate. id names
// it, once in a page. What it shows is in the recipe, so it says nothing
// to a screen reader.
func (d Dish) Draw(id string) template.HTML {
	v, ok := vessels[d.Vessel]
	if !ok {
		v = vessels["plate"]
	}
	var b strings.Builder
	b.WriteString(`<svg class="dish" viewBox="4 4 96 96" aria-hidden="true" focusable="false">` + v.art)
	if c, ok := colours[d.Colour]; ok {
		fmt.Fprintf(&b, `<clipPath id="%[1]s"><path d="%[2]s"/></clipPath><g clip-path="url(#%[1]s)">%[3]s</g>`, template.HTMLEscapeString(id), v.area, fill(d.Food, c[0], c[1]))
	}
	// Three of each, in a spiral that spreads any number evenly.
	const each = 3
	n := len(d.Toppings)
	for i, t := range d.Toppings {
		for j := range each {
			slot := j*n + i
			turn := (float64(slot)*137.5 + 25) * math.Pi / 180
			out := (6 + 20*math.Sqrt((float64(slot)+.5)/float64(n*each))) * v.reach
			fmt.Fprintf(&b, `<g transform="translate(%.1f %.1f) rotate(%d) scale(1.05)">%s</g>`,
				v.x+out*math.Cos(turn), v.y+out*math.Sin(turn), slot*67%70-35, toppings[t])
		}
	}
	b.WriteString("</svg>")
	return template.HTML(b.String()) // #nosec G203 -- built from the constants above; id is escaped
}

// drawTopping is one of a topping, to pick it by.
func drawTopping(name string) template.HTML {
	return template.HTML(`<svg viewBox="-10 -10 20 20" aria-hidden="true" focusable="false">` + toppings[name] + `</svg>`) // #nosec G203 -- constants
}

// drawColour is a dot of a food's colour, to pick it by.
func drawColour(name string) template.HTML {
	return template.HTML(`<svg viewBox="0 0 30 30" aria-hidden="true" focusable="false"><circle cx="15" cy="15" r="15" fill="` + colours[name][0] + `"/></svg>`) // #nosec G203 -- constants
}

const (
	star     = "M12 2.6l2.9 6 6.6.9-4.8 4.6 1.2 6.5L12 17.5l-5.9 3.1 1.2-6.5L2.5 9.5l6.6-.9z"
	starHalf = "M12 2.6V17.5l-5.9 3.1 1.2-6.5L2.5 9.5l6.6-.9z"
)

// drawHalf is the half of a star that takes a score to s.
func drawHalf(s Score) template.HTML {
	// The left one goes a little under the right, or a line shows between.
	left, d := 0, "M12 2.6l.4.8v13.9l-.4.2-5.9 3.1 1.2-6.5L2.5 9.5l6.6-.9z"
	if s%2 == 0 {
		left, d = 12, "M12 2.6l2.9 6 6.6.9-4.8 4.6 1.2 6.5L12 17.5z"
	}
	return template.HTML(fmt.Sprintf(`<svg viewBox="%d 0 12 24" aria-hidden="true" focusable="false"><path d="%s"/></svg>`, left, d)) // #nosec G203 -- constants
}

// drawStars is a score as five stars, called label.
func drawStars(s Score, label string) template.HTML {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="stars" viewBox="0 0 120 24" role="img" aria-label="%s" focusable="false">`, template.HTMLEscapeString(label))
	for i := range Score(5) {
		at := fmt.Sprintf(`<path transform="translate(%d 0)" `, i*24)
		if s < 2*i+2 {
			b.WriteString(at + `class="off" d="` + star + `"/>`)
		}
		if s >= 2*i+2 {
			b.WriteString(at + `d="` + star + `"/>`)
		} else if s == 2*i+1 {
			b.WriteString(at + `d="` + starHalf + `"/>`)
		}
	}
	b.WriteString("</svg>")
	return template.HTML(b.String()) // #nosec G203 -- constants; label is escaped
}
