package amount

import (
	"math"
	"strconv"

	"github.com/mechie/niuet/internal/i18n"
)

// Show is a in p's language: "1½ cups", "250 ml", "2–3"; as written when
// it has no number.
func (a Amount) Show(p *i18n.Printer) string {
	if a.Low == 0 {
		return a.Text
	}
	n := show(p, a.Low, a.Unit)
	last := a.Low
	if a.High > 0 {
		last = a.High
		// Two ends so close that they show the same are one number.
		if to := show(p, a.High, a.Unit); to != n {
			n += "–" + to
		}
	}
	if a.Unit == "" {
		return n
	}
	form := ".other"
	if math.Round(last*100) <= 100 { // it shows as 1, or less
		form = ".one"
	}
	return n + " " + p.T("unit."+a.Unit+form)
}

// Number shows n as a count is shown, such as servings.
func Number(p *i18n.Printer, n float64) string { return show(p, n, "") }

var glyphs = []struct {
	v float64
	s string
}{
	{0, ""}, {1. / 8, "⅛"}, {1. / 4, "¼"}, {1. / 3, "⅓"}, {3. / 8, "⅜"}, {1. / 2, "½"},
	{5. / 8, "⅝"}, {2. / 3, "⅔"}, {3. / 4, "¾"}, {7. / 8, "⅞"},
}

// show writes metric amounts with decimals, and the others with the
// fraction when there's one.
func show(p *i18n.Printer, v float64, unit string) string {
	if units[unit].system != metric {
		whole, part := math.Modf(v)
		for _, g := range glyphs {
			if math.Abs(part-g.v) > .005 || whole == 0 && g.s == "" {
				continue
			}
			if whole == 0 {
				return g.s
			}
			return strconv.Itoa(int(whole)) + g.s
		}
	}
	// Two decimals, or as many as it takes to show some of a little.
	tens := 100.
	for v > 0 && math.Round(v*tens) == 0 {
		tens *= 10
	}
	return p.Number(math.Round(v*tens) / tens)
}
