package lists

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
)

// Section is lists, for the app.
func Section() web.Section {
	return web.Section{
		Name:      "lists",
		Templates: templates(),
		Pages: map[string]reflect.Type{
			"list":     reflect.TypeFor[listPage](),
			"name":     reflect.TypeFor[namePage](),
			"item":     reflect.TypeFor[itemPage](),
			"archived": reflect.TypeFor[archivedPage](),
		},
		Routes:   routes,
		Tabs:     []web.Tab{{Path: home, Label: "lists.title", Icon: "lists"}},
		Kept:     `^/lists(/[0-9]+)?$`,
		Messages: Messages,
		Kinds: []string{
			"list.add", "list.rename", "list.archive", "list.unarchive", "list.delete", "list.clear", "list.by_shop", "list.by_added",
			"item.add", "item.put", "item.tick", "item.untick", "item.bought", "item.unbought", "item.edit", "item.move", "item.remove", "lists.update",
		},
		Quiet:        []string{"item.tick", "item.untick"},
		Shopping:     Shopping,
		Export:       Export,
		Tools:        Tools,
		Instructions: instructions,
	}
}

//go:embed templates/*.html
var templateFS embed.FS

func templates() fs.FS {
	sub, _ := fs.Sub(templateFS, "templates")
	return sub
}

const home = "/lists"

type pages struct {
	*web.App
	*Store
}

func routes(a *web.App, mux web.Router) {
	p := &pages{App: a, Store: &Store{House: a.House, Stock: a.Stock()}}
	mux.HandleFunc("GET /lists", p.latest)
	mux.HandleFunc("GET /lists/new", p.newForm)
	mux.HandleFunc("POST /lists/new", p.newSave)
	mux.HandleFunc("GET /lists/archived", p.archived)
	mux.HandleFunc("GET /lists/{list}", p.list)
	mux.HandleFunc("GET /lists/{list}/name", p.nameForm)
	mux.HandleFunc("POST /lists/{list}/name", p.rename)
	mux.HandleFunc("POST /lists/{list}/archive", p.act((*Store).Archive, home))
	mux.HandleFunc("POST /lists/{list}/unarchive", p.act((*Store).Unarchive, ""))
	mux.HandleFunc("POST /lists/{list}/delete", p.act((*Store).Delete, home))
	mux.HandleFunc("POST /lists/{list}/clear", p.act((*Store).Clear, ""))
	mux.HandleFunc("POST /lists/{list}/order", p.order)
	mux.HandleFunc("POST /lists/{list}/items", p.add)
	mux.HandleFunc("POST /lists/{list}/put", p.put)
	mux.HandleFunc("GET /lists/{list}/items/{item}", p.itemForm)
	mux.HandleFunc("POST /lists/{list}/items/{item}", p.itemSave)
	mux.HandleFunc("POST /lists/{list}/items/{item}/tick", p.tick)
	mux.HandleFunc("POST /lists/{list}/items/{item}/remove", p.itemRemove)
}

func listURL(id int64) string { return home + "/" + strconv.FormatInt(id, 10) }

// ids are the list and the item an address names; 0, which is nobody's,
// for what isn't a number.
func ids(r *http.Request) (list, item int64) {
	list, _ = web.PathID(r, "list")
	item, _ = web.PathID(r, "item")
	return list, item
}

type listPage struct {
	Lists        []List // to switch to
	List         List   // the one shown; ID 0: there are none
	URL          string
	Open, Ticked []Item
}

// listCookie remembers which list this device had open last.
const listCookie = "list"

// latest is the list this device had open last, or else the first.
func (s *pages) latest(w http.ResponseWriter, r *http.Request) {
	all, err := s.Lists(r.Context(), false)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if len(all) == 0 {
		s.show(w, r, listPage{}, nil)
		return
	}
	id := all[0].ID
	if c, err := r.Cookie(listCookie); err == nil {
		was, _ := strconv.ParseInt(c.Value, 10, 64)
		if slices.ContainsFunc(all, func(l List) bool { return l.ID == was }) {
			id = was
		}
	}
	s.open(w, r, id, nil)
}

func (s *pages) list(w http.ResponseWriter, r *http.Request) {
	id, _ := ids(r)
	s.open(w, r, id, nil)
}

// open shows a list, with why what was typed under it was refused.
func (s *pages) open(w http.ResponseWriter, r *http.Request, id int64, refused error) {
	d := listPage{URL: listURL(id)}
	var all []Item
	var err error
	if d.List, all, err = s.List(r.Context(), id); err != nil {
		s.Fail(w, r, err)
		return
	}
	d.Open, d.Ticked = split(all)
	if d.Lists, err = s.Lists(r.Context(), false); err != nil {
		s.Fail(w, r, err)
		return
	}
	w.Header().Set("Niuet-Page", listURL(id))
	// Not when a script asks for it, to have it at hand.
	if m := r.Header.Get("Sec-Fetch-Mode"); m == "" || m == "navigate" {
		http.SetCookie(w, &http.Cookie{Name: listCookie, Value: strconv.FormatInt(id, 10), Path: home,
			MaxAge: 365 * 24 * 60 * 60, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	}
	s.show(w, r, d, refused)
}

func (s *pages) show(w http.ResponseWriter, r *http.Request, d listPage, refused error) {
	page := &web.Page{Title: d.List.Name, Tab: home, Data: d}
	if d.List.ID == 0 {
		page.Title = s.Printer(r).T("lists.title")
	}
	if refused != nil {
		s.FormError(w, r, refused, "lists/list", page)
		return
	}
	s.Render(w, r, http.StatusOK, "lists/list", page)
}

type archivedPage struct{ Lists []List }

func (s *pages) archived(w http.ResponseWriter, r *http.Request) {
	all, err := s.Lists(r.Context(), true)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	p := s.Printer(r)
	s.Render(w, r, http.StatusOK, "lists/archived", &web.Page{
		Title: p.T("lists.archived"), Tab: home, Back: &web.Link{URL: home, Label: p.T("lists.title")}, Data: archivedPage{all},
	})
}

// namePage is the form for a list's name.
type namePage struct{ URL, Name string }

func (s *pages) nameForm(w http.ResponseWriter, r *http.Request) {
	id, _ := ids(r)
	l, _, err := s.List(r.Context(), id)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.name(w, r, l, l.Name, nil)
}

func (s *pages) newForm(w http.ResponseWriter, r *http.Request) { s.name(w, r, List{}, "", nil) }

// name asks for l's name, or a new list's.
func (s *pages) name(w http.ResponseWriter, r *http.Request, l List, typed string, refused error) {
	p := s.Printer(r)
	page := &web.Page{Title: p.T("lists.new"), Tab: home, Back: &web.Link{URL: home, Label: p.T("lists.title")}, Data: namePage{URL: home + "/new", Name: typed}}
	if l.ID != 0 {
		page.Title, page.Back = p.T("lists.rename"), &web.Link{URL: listURL(l.ID), Label: l.Name}
		page.Data = namePage{URL: listURL(l.ID) + "/name", Name: typed}
	}
	if refused != nil {
		s.FormError(w, r, refused, "lists/name", page)
		return
	}
	s.Render(w, r, http.StatusOK, "lists/name", page)
}

func (s *pages) newSave(w http.ResponseWriter, r *http.Request) {
	id, action, err := s.NewList(r.Context(), s.By(r), r.PostForm.Get("name"))
	if err != nil {
		s.name(w, r, List{}, r.PostForm.Get("name"), err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, listURL(id))
}

func (s *pages) rename(w http.ResponseWriter, r *http.Request) {
	id, _ := ids(r)
	action, err := s.Rename(r.Context(), s.By(r), id, r.PostForm.Get("name"))
	if err != nil {
		l, _, _ := s.List(r.Context(), id)
		s.name(w, r, l, r.PostForm.Get("name"), err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, listURL(id))
}

// act does one thing to a list and goes to next, or "" for the list.
func (s *pages) act(do func(*Store, context.Context, house.By, int64) (int64, error), next string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _ := ids(r)
		action, err := do(s.Store, r.Context(), s.By(r), id)
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		s.Did(w, r, action)
		to := next
		if to == "" {
			to = listURL(id)
		}
		web.SeeOther(w, r, to)
	}
}

// order has a list go by the shop, or as things are added.
func (s *pages) order(w http.ResponseWriter, r *http.Request) {
	s.act(func(st *Store, ctx context.Context, by house.By, id int64) (int64, error) {
		return st.InShopOrder(ctx, by, id, r.PostForm.Get("by") == "shop")
	}, "")(w, r)
}

// add puts something on a list. That it's there is all there is to say.
func (s *pages) add(w http.ResponseWriter, r *http.Request) {
	id, _ := ids(r)
	if _, err := s.LateAdd(r.Context(), s.By(r), id, r.PostForm.Get("key"), r.PostForm.Get("text"), ago(r)); err != nil {
		s.open(w, r, id, err)
		return
	}
	web.SeeOther(w, r, listURL(id)+"#add")
}

// put is add for a thing another section names. Its toast says where it
// went, since the page it goes back to doesn't show the list.
func (s *pages) put(w http.ResponseWriter, r *http.Request) {
	id, _ := ids(r)
	action, err := s.PutItem(r.Context(), s.By(r), id, r.PostForm.Get("text"))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Did(w, r, action)
	web.Redirect(w, r, listURL(id))
}

// ago is how long a phone waited for signal before it could send a form.
func ago(r *http.Request) time.Duration {
	s, _ := strconv.ParseInt(r.PostForm.Get("ago"), 10, 32)
	return time.Duration(s) * time.Second
}

// tick ticks an item off or puts it back. It shows, so there's only more
// to say when the kitchen changed with it.
func (s *pages) tick(w http.ResponseWriter, r *http.Request) {
	id, it := ids(r)
	action, err := s.LateTick(r.Context(), s.By(r), id, it, r.PostForm.Get("on") == "yes", ago(r))
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if act, err := s.App.House.Action(r.Context(), action); err == nil && (act.Kind == "item.bought" || act.Kind == "item.unbought") {
		s.Toast(w, action, act.Kind, act.Subject)
	}
	web.SeeOther(w, r, listURL(id))
}

type itemPage struct {
	URL   string
	Text  string
	On    int64  // the list it's on
	Lists []List // those it can be on
}

func (s *pages) itemForm(w http.ResponseWriter, r *http.Request) {
	id, it := ids(r)
	i, err := s.Item(r.Context(), id, it)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.item(w, r, i, i.Text, id, nil)
}

func (s *pages) item(w http.ResponseWriter, r *http.Request, i Item, typed string, on int64, refused error) {
	l, _, err := s.List(r.Context(), i.List)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	d := itemPage{URL: listURL(i.List) + "/items/" + strconv.FormatInt(i.ID, 10), Text: typed, On: on}
	if d.Lists, err = s.Lists(r.Context(), false); err != nil {
		s.Fail(w, r, err)
		return
	}
	if l.Archived {
		d.Lists = append(d.Lists, l)
	}
	page := &web.Page{Title: i.Text, Tab: home, Back: &web.Link{URL: listURL(l.ID), Label: l.Name}, Data: d}
	if refused != nil {
		s.FormError(w, r, refused, "lists/item", page)
		return
	}
	s.Render(w, r, http.StatusOK, "lists/item", page)
}

func (s *pages) itemSave(w http.ResponseWriter, r *http.Request) {
	id, it := ids(r)
	to, err := strconv.ParseInt(r.PostForm.Get("list"), 10, 64)
	if err != nil {
		to = id
	}
	action, err := s.EditItem(r.Context(), s.By(r), id, it, r.PostForm.Get("text"), to)
	if err != nil {
		i, gone := s.Item(r.Context(), id, it)
		if gone != nil {
			s.Fail(w, r, gone)
			return
		}
		s.item(w, r, i, r.PostForm.Get("text"), to, err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, listURL(id))
}

func (s *pages) itemRemove(w http.ResponseWriter, r *http.Request) {
	id, it := ids(r)
	action, err := s.RemoveItem(r.Context(), s.By(r), id, it)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Did(w, r, action)
	web.SeeOther(w, r, listURL(id))
}
