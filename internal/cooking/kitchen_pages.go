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
	if !slices.Contains(kitchenParts, part) {
		return ""
	}
	return part
}

func kitchenURL(part string) string {
	if part == kitchenParts[0] {
		return kitchenTab
	}
	return kitchenTab + "/" + part
}

type kitchenPage struct {
	Parts  []filter
	Add    string
	Groups []kitchenGroup
}

type kitchenGroup struct {
	Name string
	who  int64 // whose tastes: two people can go by one name
	Rows []kitchenRow
}

// A kitchenRow is one thing: what it says, and what tapping it offers.
type kitchenRow struct {
	Name, Note string
	Text       string // of a house note
	Mark       string // beside the name
	Out        bool
	Who        int64  // whose taste
	URL        string // where its forms go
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
		for _, t := range k.Tastes {
			who := t.Who
			if t.User == 0 {
				who = p.T("cooking.household")
			}
			add(who, t.Strength, kitchenRow{Name: t.Subject, Note: t.Note, Who: t.User, Mark: p.T("cooking.strength." + t.Strength)})
		}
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

func itemURL(part, name string, who int64) string {
	u := url.Values{"name": {name}}
	if who != 0 {
		u.Set("who", strconv.FormatInt(who, 10))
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
	Who                        int64
	Name, Category, Note, Text string
	Field                      string
	Choices                    []choice
	Categories                 []string // there already
	People                     []house.User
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
	if d.People, err = s.House.Users(r.Context()); err != nil {
		s.Fail(w, r, err)
		return
	}
	d.URL, d.Key = kitchenTab+"/"+d.Part, rand.Text()
	d.Field, d.Choices = choices(p, d.Part, now)
	title := d.Was
	if title == "" {
		title = p.T("cooking.item.add." + d.Part)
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
	d := itemPage{Part: kitchenPart(r), Was: r.URL.Query().Get("name")}
	var err error
	if who := r.URL.Query().Get("who"); who != "" { // else everyone's
		d.Who, err = strconv.ParseInt(who, 10, 64)
	}
	d.Name = d.Was
	if d.Part == "" || err != nil {
		s.NotFound(w, r)
		return
	}
	if err = s.knows(r, r.URL.Query().Get("who")); err != nil {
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
		for _, t := range k.Tastes {
			if t.User == d.Who && is(t.Subject) {
				now, found, d.Note = t.Strength, true, t.Note
			}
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
	who, _ := strconv.ParseInt(f.Get("who"), 10, 64)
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
		return SetTaste{User: who, Subject: name, Rename: rename, Strength: f.Get("strength"), Note: field("note"), Only: only}, nil
	case "equipment":
		return SetEquipment{Name: name, Rename: rename, Have: yes("have"), Note: field("note"), Only: only}, nil
	}
	if f.Has("text") && text(f.Get("text")) == "" {
		return nil, invalid("text", "cooking.error.note")
	}
	return SetHouseNote{Topic: name, Rename: rename, Text: f.Get("text"), Was: field("shown_text"), Only: only}, nil
}

// knows is nil if who is one of the house's people, or the whole
// household.
func (s *pages) knows(r *http.Request, who string) error {
	if who == "" || who == "0" {
		return nil
	}
	people, err := s.House.Users(r.Context())
	if err == nil && !slices.ContainsFunc(people, func(u house.User) bool { return strconv.FormatInt(u.ID, 10) == who }) {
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
	if err := s.knows(r, r.PostForm.Get("who")); err != nil {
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
		d := itemPage{Part: part, Was: was, Shown: shown, Name: f.Get("name"), Category: f.Get("category"), Note: f.Get("note"), Text: f.Get("text")}
		d.Who, _ = strconv.ParseInt(f.Get("who"), 10, 64)
		field, _ := choices(s.Printer(r), part, "")
		s.itemForm(w, r, d, f.Get(field), err)
		return
	}
	s.kitchenDone(w, r, part, sent.Action, err)
}

func (s *pages) kitchenRemove(w http.ResponseWriter, r *http.Request) {
	part, name := kitchenPart(r), r.PostForm.Get("was")
	who, _ := strconv.ParseInt(r.PostForm.Get("who"), 10, 64)
	c := map[string]KitchenChange{
		"stock": RemoveStock{name}, "tastes": RemoveTaste{who, name}, "equipment": RemoveEquipment{name}, "notes": RemoveHouseNote{name},
	}[part]
	if c == nil {
		s.NotFound(w, r)
		return
	}
	if err := s.knows(r, r.PostForm.Get("who")); err != nil {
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
