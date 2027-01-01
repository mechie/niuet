package cooking

import (
	"crypto/rand"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/i18n"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/words"
)

const kitchenTab = "/cooking/kitchen"

// The kitchen's pages, by the last part of their address. The first is at
// kitchenTab too.
var kitchenParts = []string{"stock", "tastes", "equipment", "notes"}

// guestsPart is where guests' own forms go. They're shown with the tastes.
const guestsPart = "guests"

func (s *pages) kitchenRoutes(mux web.Router) {
	mux.HandleFunc("GET /cooking/kitchen", s.kitchen)
	mux.HandleFunc("GET /cooking/kitchen/{part}", s.kitchen)
	mux.HandleFunc("POST /cooking/kitchen/{part}", s.kitchenSave)
	mux.HandleFunc("GET /cooking/kitchen/{part}/item", s.kitchenItem)
	mux.HandleFunc("POST /cooking/kitchen/{part}/remove", s.kitchenRemove)
}

// kitchenPart is the part an address names, "" for none there is.
func kitchenPart(r *http.Request) string {
	part := r.PathValue("part")
	if part == "" {
		return kitchenParts[0]
	}
	if !slices.Contains(kitchenParts, part) && part != guestsPart {
		return ""
	}
	return part
}

// kitchenURL is the page that shows a part.
func kitchenURL(part string) string {
	switch part {
	case kitchenParts[0]:
		return kitchenTab
	case guestsPart:
		part = "tastes"
	}
	return kitchenTab + "/" + part
}

type kitchenPage struct {
	Parts  []filter
	Add    string
	Groups []kitchenGroup
	Icons  string // where those for recipes are, beside the tastes
}

type kitchenGroup struct {
	Name string
	who  whose // two people can go by one name
	Rows []kitchenRow
	More web.Link // to add another
}

// whose says in a form or an address who a taste is of: a person's ID, "g:"
// and a guest's name, or "0" or "" for everyone here.
type whose string

const guestMark = "g:"

func guestWhose(name string) whose { return whose(guestMark + name) }

// guest is the guest's name, if it's one's.
func (w whose) guest() (name string, is bool) {
	if name, is = strings.CutPrefix(string(w), guestMark); !is {
		return "", false
	}
	return name, true
}

func (w whose) user() int64 {
	id, _ := strconv.ParseInt(string(w), 10, 64)
	return id
}

// A kitchenRow is one thing: what it says, and what tapping it offers.
type kitchenRow struct {
	Name, Note string
	Text       string // of a house note
	Mark       string // beside the name
	Out        bool
	Who        whose
	Guest      web.Link // on a guest, to add a taste of theirs
	Theirs     bool     // it's of the guest above
	URL        string   // where its forms go
	Edit       string
	Field      string // what Choices are of; "": there are none
	Choices    []choice
	Stock      bool     // it can run out
	Put, On    web.Link // the list it can go on, or is on, once it has; "": none
}

type choice struct {
	Value, Label string
	On           bool
}

// choices are the values a field of part can have: a tier, a strength,
// whether it's there.
func choices(p *i18n.Printer, part, now string) (field string, out []choice) {
	var values []string
	switch part {
	case "stock":
		field, values = "tier", Tiers
	case "tastes":
		field, values = "strength", Strengths
	case "equipment":
		field, values = "have", []string{"yes", "no"}
	}
	for _, v := range values {
		out = append(out, choice{Value: v, Label: p.T("cooking." + field + "." + v), On: v == now})
	}
	return field, out
}

func yesNo(yes bool) string {
	if yes {
		return "yes"
	}
	return "no"
}

func (s *pages) kitchen(w http.ResponseWriter, r *http.Request) {
	p, part := s.Printer(r), kitchenPart(r)
	if part == guestsPart {
		web.Redirect(w, r, kitchenURL(part))
		return
	}
	if part == "" {
		s.NotFound(w, r)
		return
	}
	k, err := s.Kitchen(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d := kitchenPage{Add: kitchenTab + "/" + part + "/item"}
	for _, other := range kitchenParts {
		d.Parts = append(d.Parts, filter{Label: p.T("cooking.kitchen." + other), URL: kitchenURL(other), On: other == part})
	}
	// add puts a row in the group it goes in, the last or a new one.
	add := func(group, now string, row kitchenRow) {
		if n := len(d.Groups); n == 0 || d.Groups[n-1].Name != group || d.Groups[n-1].who != row.Who {
			d.Groups = append(d.Groups, kitchenGroup{Name: group, who: row.Who})
		}
		row.URL, row.Edit = kitchenTab+"/"+part, itemURL(part, row.Name, row.Who)
		row.Field, row.Choices = choices(p, part, now)
		rows := &d.Groups[len(d.Groups)-1].Rows
		*rows = append(*rows, row)
	}
	switch part {
	case "stock":
		shopping, err := s.Shopping(r.Context())
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		for _, i := range k.Stock {
			note := i.Category
			if note != "" && i.Note != "" {
				note += " · "
			}
			row := kitchenRow{Name: i.Name, Note: note + i.Note, Out: i.Out, Stock: true}
			if i.Out {
				if row.On = shopping.On(i.Name); row.On.URL == "" {
					row.Put = shopping.To
				}
			}
			add(p.T("cooking.tier."+i.Tier), i.Tier, row)
		}
	case "tastes":
		d.Icons = iconsURL
		for _, t := range k.Tastes {
			who := t.Who
			if t.User == 0 {
				who = p.T("cooking.household")
			}
			var of whose
			if t.User != 0 {
				of = whose(strconv.FormatInt(t.User, 10))
			}
			add(who, t.Strength, kitchenRow{Name: t.Subject, Note: t.Note, Who: of, Mark: p.T("cooking.strength." + t.Strength)})
		}
		if len(d.Groups)+len(k.Guests) == 0 {
			break // there's nothing, and one place to add it is enough
		}
		visit := kitchenGroup{Name: p.T("cooking.guests"), More: web.Link{URL: itemURL(part, "", guestWhose("")), Label: p.T("cooking.guests.add")}}
		for _, g := range k.Guests {
			visit.Rows = append(visit.Rows, kitchenRow{Name: g.Name, URL: kitchenTab + "/" + guestsPart, Edit: itemURL(guestsPart, g.Name, ""),
				Guest: web.Link{URL: itemURL(part, "", guestWhose(g.Name)), Label: p.T("cooking.item.add.tastes")}})
			for _, t := range g.Tastes {
				of := guestWhose(g.Name)
				row := kitchenRow{Name: t.Subject, Note: t.Note, Who: of, Theirs: true, Mark: p.T("cooking.strength." + t.Strength), URL: kitchenTab + "/" + part, Edit: itemURL(part, t.Subject, of)}
				row.Field, row.Choices = choices(p, part, t.Strength)
				visit.Rows = append(visit.Rows, row)
			}
		}
		d.Groups = append(d.Groups, visit)
	case "equipment":
		for _, e := range k.Equipment {
			add(p.T("cooking.have."+yesNo(e.Have)), yesNo(e.Have), kitchenRow{Name: e.Name, Note: e.Note})
		}
	case "notes":
		for _, n := range k.Notes {
			add("", "", kitchenRow{Name: n.Topic, Text: n.Text})
		}
	}
	s.Render(w, r, http.StatusOK, "cooking/kitchen", &web.Page{Title: p.T("cooking.kitchen"), Tab: kitchenTab, Data: d})
}

func itemURL(part, name string, who whose) string {
	u := url.Values{}
	if name != "" {
		u.Set("name", name)
	}
	if who != "" {
		u.Set("who", string(who))
	}
	return kitchenTab + "/" + part + "/item?" + u.Encode()
}

// itemPage is the form for one thing in the kitchen.
type itemPage struct {
	Part, URL string
	Key       string // tells the form from another, for web.SentForms
	// Was is what it's called, "" for a new one: its place in the kitchen,
	// along with Who.
	Was                        string
	Who                        whose
	NewGuest                   string // who visits, typed
	Name, Category, Note, Text string
	Field                      string
	Choices                    []choice
	Categories                 []string // there already
	People                     []choice // whose a new taste can be
	// Shown is what it said when the form was opened, by field: a field
	// still saying it isn't a change. Empty for a new one.
	Shown map[string]string
}

// shownFields are the fields a form says what it showed of.
var shownFields = []string{"tier", "strength", "have", "category", "note", "text"}

func (s *pages) itemForm(w http.ResponseWriter, r *http.Request, d itemPage, now string, refused error) {
	p := s.Printer(r)
	k, err := s.Kitchen(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	for _, i := range k.Stock {
		if i.Category != "" && !slices.Contains(d.Categories, i.Category) {
			d.Categories = append(d.Categories, i.Category)
		}
	}
	slices.Sort(d.Categories)
	people, err := s.House.Users(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d.People = []choice{{Value: "0", Label: p.T("cooking.household")}}
	for _, u := range people {
		d.People = append(d.People, choice{Value: strconv.FormatInt(u.ID, 10), Label: u.Name})
	}
	for _, g := range k.Guests {
		d.People = append(d.People, choice{Value: string(guestWhose(g.Name)), Label: p.T("cooking.guests.named", g.Name)})
	}
	d.People = append(d.People, choice{Value: guestMark, Label: p.T("cooking.guests.new")})
	on := slices.IndexFunc(d.People, func(c choice) bool { return c.Value == string(d.Who) })
	if name, guest := d.Who.guest(); guest && on == -1 { // removed since: their taste mustn't pass to everyone
		on, d.NewGuest = len(d.People)-1, name
	}
	d.People[max(on, 0)].On = true
	d.URL, d.Key = kitchenTab+"/"+d.Part, rand.Text()
	d.Field, d.Choices = choices(p, d.Part, now)
	title := d.Was
	if title == "" {
		title = p.T("cooking.item.add." + d.Part)
		if d.Who == guestMark {
			title = p.T("cooking.guests.add")
		}
	}
	page := &web.Page{Title: title, Tab: kitchenTab, Data: d, Back: &web.Link{URL: kitchenURL(d.Part), Label: p.T("cooking.kitchen")}}
	if refused != nil {
		s.FormError(w, r, refused, "cooking/item", page)
		return
	}
	s.Render(w, r, http.StatusOK, "cooking/item", page)
}

// kitchenItem is the form for a new thing, or with ?name= the one there is.
func (s *pages) kitchenItem(w http.ResponseWriter, r *http.Request) {
	d := itemPage{Part: kitchenPart(r), Was: r.URL.Query().Get("name"), Who: whose(r.URL.Query().Get("who"))}
	d.Name = d.Was
	if d.Part == "" {
		s.NotFound(w, r)
		return
	}
	if err := s.knows(r, d.Who); err != nil {
		s.Fail(w, r, err)
		return
	}
	if d.Was == "" {
		_, all := choices(s.Printer(r), d.Part, "")
		now := ""
		if len(all) > 0 {
			now = all[0].Value
		}
		s.itemForm(w, r, d, now, nil)
		return
	}
	k, err := s.Kitchen(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	now, found := "", false
	// is reports whether name is what the address says, which may have
	// been respelled since, and takes it as it's kept.
	is := func(name string) bool {
		if words.Key(name) != words.Key(d.Was) {
			return false
		}
		d.Was, d.Name = name, name
		return true
	}
	switch d.Part {
	case "stock":
		for _, i := range k.Stock {
			if is(i.Name) {
				now, found, d.Category, d.Note = i.Tier, true, i.Category, i.Note
			}
		}
	case "tastes":
		all := k.Tastes
		if name, visits := d.Who.guest(); visits {
			all = nil
			for _, g := range k.Guests {
				if words.Key(g.Name) == words.Key(name) {
					all, d.Who = g.Tastes, guestWhose(g.Name)
				}
			}
		}
		for _, t := range all {
			if t.User == d.Who.user() && is(t.Subject) {
				now, found, d.Note = t.Strength, true, t.Note
			}
		}
	case guestsPart:
		for _, g := range k.Guests {
			found = found || is(g.Name)
		}
	case "equipment":
		for _, e := range k.Equipment {
			if is(e.Name) {
				now, found, d.Note = yesNo(e.Have), true, e.Note
			}
		}
	case "notes":
		for _, n := range k.Notes {
			if is(n.Topic) {
				found, d.Text = true, n.Text
			}
		}
	}
	if !found {
		s.NotFound(w, r)
		return
	}
	d.Shown = map[string]string{"note": d.Note}
	switch field, _ := choices(s.Printer(r), d.Part, now); d.Part {
	case "stock":
		d.Shown[field], d.Shown["category"] = now, d.Category
	case "notes":
		d.Shown = map[string]string{"text": d.Text}
	case guestsPart:
		d.Shown = nil
	default:
		d.Shown[field] = now
	}
	s.itemForm(w, r, d, now, nil)
}

// kitchenSent is the change a form asks for: was names what it changes,
// and what the form doesn't have, or has as it was shown, stays as it is,
// whatever someone else has made of it since.
func kitchenSent(part string, f url.Values) (KitchenChange, error) {
	f = maps.Clone(f)
	lines := strings.NewReplacer("\r\n", "\n")
	for _, k := range shownFields {
		if f.Has("shown_"+k) && lines.Replace(f.Get(k)) == lines.Replace(f.Get("shown_"+k)) {
			f.Del(k)
		}
	}
	who := whose(f.Get("who"))
	name, rename := f.Get("was"), f.Get("name")
	isNew, only := name == "", OnlyOld
	switch {
	case isNew:
		name, rename, only = rename, "", OnlyNew
	case name == rename:
		rename = ""
	case f.Has("name") && line(rename) == "":
		return nil, invalid("name", "cooking.error.name")
	}
	field := func(k string) *string {
		if v := f.Get(k); f.Has(k) {
			return &v
		}
		return nil
	}
	for _, k := range []string{"out", "have"} {
		if f.Has(k) && f.Get(k) != "yes" && f.Get(k) != "no" {
			return nil, invalid(k, "error.choice")
		}
	}
	yes := func(k string) *bool {
		if !f.Has(k) {
			return nil
		}
		v := f.Get(k) == "yes"
		return &v
	}
	switch part {
	case "stock":
		return SetStock{Name: name, Rename: rename, Tier: f.Get("tier"), Category: field("category"), Note: field("note"), Out: yes("out"), Only: only}, nil
	case "tastes":
		guest, is := who.guest()
		if is && guest == "" {
			if guest = line(f.Get("guest")); guest == "" {
				return nil, invalid("guest", "cooking.error.guest")
			}
		}
		return SetTaste{User: who.user(), Guest: guest, Subject: name, Rename: rename, Strength: f.Get("strength"), Note: field("note"), Only: only}, nil
	case guestsPart:
		return SetGuest{Name: name, Rename: rename, Only: only}, nil
	case "equipment":
		return SetEquipment{Name: name, Rename: rename, Have: yes("have"), Note: field("note"), Only: only}, nil
	}
	if f.Has("text") && text(f.Get("text")) == "" {
		return nil, invalid("text", "cooking.error.note")
	}
	return SetHouseNote{Topic: name, Rename: rename, Text: f.Get("text"), Was: field("shown_text"), Only: only}, nil
}

// knows is nil if who is one of the house's people, or the whole
// household. Guests are the store's to find.
func (s *pages) knows(r *http.Request, who whose) error {
	if _, guest := who.guest(); guest || who == "" || who == "0" {
		return nil
	}
	people, err := s.House.Users(r.Context())
	if err == nil && !slices.ContainsFunc(people, func(u house.User) bool { return strconv.FormatInt(u.ID, 10) == string(who) }) {
		err = house.ErrNotFound
	}
	return err
}

func (s *pages) kitchenSave(w http.ResponseWriter, r *http.Request) {
	f, part := r.PostForm, kitchenPart(r)
	if part == "" {
		s.NotFound(w, r)
		return
	}
	who := whose(f.Get("who"))
	if err := s.knows(r, who); err != nil {
		s.Fail(w, r, err)
		return
	}
	sent := s.sent.Of(r)
	sent.Lock()
	defer sent.Unlock()
	if sent.Saved {
		s.kitchenDone(w, r, part, sent.Action, nil)
		return
	}
	c, err := kitchenSent(part, f)
	if err == nil {
		_, sent.Action, err = s.UpdateKitchen(r.Context(), s.By(r), c)
		sent.Saved = err == nil
	}
	shown, was := map[string]string{}, f.Get("was")
	for _, k := range shownFields {
		if f.Has("shown_" + k) {
			shown[k] = f.Get("shown_" + k)
		}
	}
	if gone := (*UnknownError)(nil); errors.As(err, &gone) && f.Has("name") {
		shown, was, err = nil, "", invalid("name", "cooking.error.gone", f.Get("was"))
	}
	if other := (*RewrittenError)(nil); errors.As(err, &other) {
		shown["text"], err = other.Now, invalid("text", "cooking.error.rewritten", other.Now)
	}
	if v := (*house.ValidationError)(nil); errors.As(err, &v) && f.Has("name") {
		d := itemPage{Part: part, Was: was, Shown: shown, Name: f.Get("name"), Category: f.Get("category"), Note: f.Get("note"), Text: f.Get("text"), Who: who, NewGuest: f.Get("guest")}
		field, _ := choices(s.Printer(r), part, "")
		s.itemForm(w, r, d, f.Get(field), err)
		return
	}
	s.kitchenDone(w, r, part, sent.Action, err)
}

func (s *pages) kitchenRemove(w http.ResponseWriter, r *http.Request) {
	part, name := kitchenPart(r), r.PostForm.Get("was")
	who := whose(r.PostForm.Get("who"))
	guest, _ := who.guest()
	c := map[string]KitchenChange{
		"stock": RemoveStock{name}, "tastes": RemoveTaste{User: who.user(), Guest: guest, Subject: name}, guestsPart: RemoveGuest{name}, "equipment": RemoveEquipment{name}, "notes": RemoveHouseNote{name},
	}[part]
	if c == nil {
		s.NotFound(w, r)
		return
	}
	if err := s.knows(r, who); err != nil {
		s.Fail(w, r, err)
		return
	}
	_, action, err := s.UpdateKitchen(r.Context(), s.By(r), c)
	s.kitchenDone(w, r, part, action, err)
}

func (s *pages) kitchenDone(w http.ResponseWriter, r *http.Request, part string, action int64, err error) {
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, kitchenURL(part))
}
