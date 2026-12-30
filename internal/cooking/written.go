package cooking

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/words"
)

// A written recipe is one as the form has it: each part as text, the
// ingredients a line each and the steps a paragraph each.
type written struct {
	Title, Makes, Active, Total      string
	Ingredients, Steps, Tips, Source string
	Tags                             string // with commas between
	Status                           Status
}

// write puts r's current version in words, in p's language.
func write(p *i18n.Printer, r Recipe) written {
	v := r.Version
	var tags []string
	for _, t := range r.Tags {
		tags = append(tags, t.Name)
	}
	return written{
		Title: r.Title, Makes: writeYield(p, v.Yield), Active: number(v.Active), Total: number(v.Total),
		Ingredients: writeIngredients(p, v.Ingredients), Steps: strings.Join(v.Steps, "\n\n"), Tips: v.Tips,
		Source: r.Source, Tags: strings.Join(tags, ", "), Status: r.Status,
	}
}

// read puts what t says in r. Whatever t has as write gave it stays
// exactly as r has it, even what the words don't tell.
func (t written) read(p *i18n.Printer, r *Recipe) error {
	c := &r.Version.Content
	r.Title, r.Source, r.Status, c.Tips = t.Title, t.Source, t.Status, t.Tips
	if t.Makes != writeYield(p, c.Yield) {
		var ok bool
		if c.Yield, ok = ParseYield(t.Makes); !ok {
			return invalid("yield", "cooking.error.yield")
		}
	}
	for _, f := range []struct {
		to   *int
		text string
	}{{&c.Active, t.Active}, {&c.Total, t.Total}} {
		n, err := strconv.Atoi(strings.TrimSpace(f.text))
		if err != nil && strings.TrimSpace(f.text) != "" {
			return invalid("time", "cooking.error.time")
		}
		*f.to = n
	}
	c.Ingredients = readIngredients(p, t.Ingredients, c.Ingredients)
	c.Steps = readSteps(t.Steps, c.Steps)
	r.Tags = readTags(t.Tags, r.Tags)
	return nil
}

// readTags reads tags written without their kinds, which had has.
func readTags(s string, had []Tag) []Tag {
	var tags []Tag
	for _, name := range strings.Split(s, ",") {
		tag := Tag{Name: line(name)}
		if tag.Name == "" {
			continue
		}
		if i := slices.IndexFunc(had, func(h Tag) bool { return words.Key(h.Name) == words.Key(tag.Name) }); i >= 0 {
			tag.Kind = had[i].Kind
		}
		tags = append(tags, tag)
	}
	return tags
}

// changed writes over a recipe's details, as they are by now, only those
// that t has otherwise than was, where it started: someone else may have
// changed the rest. It fails if they changed one of those too.
func (t written) changed(was written, now *Details) error {
	for _, f := range []struct {
		now      *string
		was, new string
	}{{&now.Title, was.Title, line(t.Title)}, {&now.Source, was.Source, line(t.Source)}, {(*string)(&now.Status), string(was.Status), string(t.Status)}} {
		if f.new == f.was {
			continue
		}
		if *f.now != f.was && *f.now != f.new {
			return house.ErrChanged
		}
		*f.now = f.new
	}
	if t.Tags != was.Tags {
		tags, keys := readTags(t.Tags, now.Tags), tagKeys(now.Tags)
		if !slices.Equal(keys, tagKeys(readTags(was.Tags, nil))) && !slices.Equal(keys, tagKeys(tags)) {
			return house.ErrChanged
		}
		now.Tags = tags
	}
	return nil
}

// over is t to be saved over a recipe that has changed since was, where t
// started, and is now as now says: what t changed, and the rest as now.
func (t written) over(was, now written) written {
	if t.Title == was.Title {
		t.Title = now.Title
	}
	if t.Source == was.Source {
		t.Source = now.Source
	}
	if t.Status == was.Status {
		t.Status = now.Status
	}
	if t.Tags == was.Tags {
		t.Tags = now.Tags
	}
	return t
}

func number(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func writeYield(p *i18n.Printer, y Yield) string {
	if y.Low == 0 {
		return ""
	}
	s := amount.Number(p, y.Low)
	if y.High > 0 {
		s += "–" + amount.Number(p, y.High)
	}
	return strings.TrimSpace(s + " " + y.Unit)
}

// writeIngredients gives each ingredient a line, "300 g lentils, rinsed
// (optional)", and each group one before it, "Sauce:". A lone ":" ends the
// groups.
func writeIngredients(p *i18n.Printer, in []Ingredient) string {
	var lines []string
	section := ""
	for _, g := range in {
		if g.Section != section {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			section = g.Section
			lines = append(lines, section+":")
		}
		lines = append(lines, writeIngredient(p, g))
	}
	return strings.Join(lines, "\n")
}

func writeIngredient(p *i18n.Printer, g Ingredient) string {
	much := g.Amount.Text
	if much == "" {
		much = g.Amount.Show(p)
	}
	s := g.Name
	if g.Amount.Low > 0 {
		s = much + " " + s
	} else if much != "" { // salt, to taste
		s += ", " + much
	}
	if g.Note != "" {
		s += ", " + g.Note
	}
	if g.Optional {
		s += " (" + p.T("cooking.optional") + ")"
	}
	if g.WhyFixed != "" {
		s += " (" + p.T("cooking.fixed", g.WhyFixed) + ")"
	} else if g.Fixed {
		s += " (" + p.T("cooking.fixed_no_why") + ")"
	}
	return s
}

// bullet is what a pasted list has before each line.
var bullet = regexp.MustCompile(`^(?:[-–—*•·▢☐] ?)+`)

// readIngredients is writeIngredients back. A line that was's ingredients
// would have is that ingredient, but for one that also names a group of
// theirs from outside it: that's where the group starts. One moved to
// another group is what the lines still in theirs leave.
func readIngredients(p *i18n.Printer, s string, was []Ingredient) []Ingredient {
	if len(was) > 0 && strings.ReplaceAll(s, "\r\n", "\n") == writeIngredients(p, was) {
		return was // whatever they're called
	}
	var out []Ingredient
	type kept struct {
		Ingredient
		line string
	}
	var left []kept
	for _, g := range was {
		left = append(left, kept{g, line(writeIngredient(p, g))})
	}
	moved := map[int]string{} // the lines of those in out that may have been
	section := ""
	for _, l := range strings.Split(s, "\n") {
		if l = line(l); l == "" {
			continue
		}
		same := func(g kept) bool { return g.line == l }
		i := slices.IndexFunc(left, func(g kept) bool { return g.Section == section && same(g) })
		group := func(g Ingredient) bool { return g.Section+":" == l }
		var g Ingredient
		if i >= 0 {
			g = left[i].Ingredient
			left = slices.Delete(left, i, i+1)
		} else if !slices.ContainsFunc(was, group) && slices.ContainsFunc(left, same) {
			moved[len(out)] = l
		} else if name, ok := strings.CutSuffix(l, ":"); ok {
			if section = line(name); !slices.ContainsFunc(was, group) {
				section = bullet.ReplaceAllString(section, "")
			}
			continue
		} else {
			g = readIngredient(p, l)
		}
		g.Section = section
		out = append(out, g)
	}
	for n := range out {
		l, ok := moved[n]
		if !ok {
			continue
		}
		g := readIngredient(p, l)
		if i := slices.IndexFunc(left, func(g kept) bool { return g.line == l }); i >= 0 {
			g = left[i].Ingredient
			left = slices.Delete(left, i, i+1)
		}
		g.Section = out[n].Section
		out[n] = g
	}
	return out
}

// lastParens is where the parentheses that l ends with open, or -1. They
// may have others inside.
func lastParens(l string) int {
	if !strings.HasSuffix(l, ")") {
		return -1
	}
	deep := 0
	for i := len(l) - 1; i >= 0; i-- {
		switch l[i] {
		case ')':
			deep++
		case '(':
			if deep--; deep == 0 {
				return i
			}
		}
	}
	return -1
}

func readIngredient(p *i18n.Printer, l string) Ingredient {
	var g Ingredient
	l = bullet.ReplaceAllString(l, "")
	optional, always, why := p.T("cooking.optional"), p.T("cooking.fixed_no_why"), p.T("cooking.fixed", "")
	for {
		open := lastParens(l)
		if open < 0 {
			break
		}
		said := l[open+1 : len(l)-1]
		if strings.EqualFold(said, optional) {
			g.Optional = true
		} else if strings.EqualFold(said, always) {
			g.Fixed = true
		} else if w, ok := strings.CutPrefix(said, why); ok {
			g.Fixed, g.WhyFixed = true, line(w)
		} else {
			break
		}
		l = strings.TrimSpace(l[:open])
	}
	g.Amount, l = amount.Cut(l)
	g.Name, g.Note, _ = strings.Cut(l, ",")
	g.Name, g.Note = line(g.Name), line(g.Note)
	return g
}

var (
	numbered = regexp.MustCompile(`^\d{1,3}[.)]\s+`)
	blank    = regexp.MustCompile(`\n\s*\n`)
)

// readSteps splits steps at the blank lines, or at every line when there
// are none, and drops their numbers. Text that is was's steps is them, and
// one of them with lines of its own stays whole.
func readSteps(s string, was []string) []string {
	if s = text(s); s == strings.Join(was, "\n\n") {
		return was
	}
	var steps []string
	whole := len(was) == 1 && strings.Contains(was[0], "\n")
	for s != "" {
		step, rest := s, ""
		if at := blank.FindStringIndex(s); at != nil {
			step, rest = s[:at[0]], s[at[1]:]
		}
		for _, w := range was {
			if after, ok := strings.CutPrefix(s, w); ok && len(w) > len(step) && (after == "" || strings.HasPrefix(after, "\n\n")) {
				step, rest = w, strings.TrimSpace(after)
			}
			whole = whole || step == w && strings.Contains(w, "\n")
		}
		steps, s = append(steps, step), rest
	}
	if len(steps) == 1 && !whole {
		steps = strings.Split(steps[0], "\n")
	}
	for i, step := range steps {
		if step = strings.TrimSpace(step); !slices.Contains(was, step) {
			step = numbered.ReplaceAllString(step, "")
		}
		steps[i] = step
	}
	return steps
}
