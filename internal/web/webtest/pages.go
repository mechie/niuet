package webtest

import (
	"fmt"
	"html/template"
	"maps"
	"path"
	"reflect"
	"slices"
	"testing"
	"text/template/parse"

	"github.com/mechie/niuet/internal/i18n/i18ntest"
	"github.com/mechie/niuet/internal/web"
)

// CheckPages reads the templates of every page the app and its sections
// have, from the layout down through each partial they call, and checks
// that every field they name exists on the type it is named on, starting
// from the page's Data as its section's Pages gives it. Rendering finds a
// mistyped field only on the branch it takes; this finds it on all of
// them. A message they name must exist too, and in every language.
func CheckPages(t *testing.T, app *web.App) {
	t.Helper()
	funcs := map[string]template.FuncMap{} // a section's, by its pages
	for _, s := range app.Sections {
		for name := range s.Pages {
			funcs[path.Join(s.Name, name)] = web.Funcs(app.English(), &s)
		}
		for _, p := range i18ntest.Problems(s.Messages) {
			t.Errorf("%s: %s", s.Name, p)
		}
	}
	shells := web.Funcs(app.English(), nil)
	pages, types := app.Pages(), app.PageTypes()
	for _, name := range slices.Sorted(maps.Keys(pages)) {
		fm := funcs[name]
		if fm == nil {
			fm = shells
		}
		for _, e := range pageErrors(pages[name], fm, types[name], app.English().Has) {
			t.Errorf("%s: %s", name, e)
		}
	}
}

func pageErrors(set *template.Template, funcs template.FuncMap, data reflect.Type, message func(string) bool) []string {
	c := &dataCheck{set: set, funcs: funcs, data: data, message: message, seen: map[string]bool{}}
	c.template("layout", reflect.TypeFor[*web.Page]())
	return c.errs
}

// dataCheck follows the static types through one page's templates. A nil
// reflect.Type is one it can't know (a dict, an interface), past which
// nothing is checked.
type dataCheck struct {
	set   *template.Template
	funcs template.FuncMap
	data  reflect.Type // the page's Data; nil for none
	// message says whether a message ID exists.
	message func(string) bool
	seen    map[string]bool
	tree    *parse.Tree
	errs    []string
}

type dataScope struct {
	dot  reflect.Type
	vars map[string]reflect.Type // those declared in it
	up   *dataScope
}

func (s *dataScope) child(dot reflect.Type) *dataScope {
	return &dataScope{dot: dot, vars: map[string]reflect.Type{}, up: s}
}

// of is the scope that has a variable: s for a new one.
func (s *dataScope) of(name string) *dataScope {
	for in := s; in != nil; in = in.up {
		if _, ok := in.vars[name]; ok {
			return in
		}
	}
	return s
}

// set gives p's variable i a type, where it is with =, here with :=.
func (s *dataScope) set(p *parse.PipeNode, i int, t reflect.Type) {
	name := p.Decl[i].Ident[0]
	if p.IsAssign {
		s = s.of(name)
	}
	s.vars[name] = t
}

func (c *dataCheck) errorf(n parse.Node, format string, args ...any) {
	loc, _ := c.tree.ErrorContext(n)
	c.errs = append(c.errs, loc+": "+fmt.Sprintf(format, args...))
}

func (c *dataCheck) template(name string, dot reflect.Type) {
	key := fmt.Sprint(name, " ", dot)
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	t := c.set.Lookup(name)
	if t == nil || t.Tree == nil {
		return
	}
	outer := c.tree
	c.tree = t.Tree
	c.walk(t.Tree.Root, &dataScope{dot: dot, vars: map[string]reflect.Type{"$": dot}})
	c.tree = outer
}

func (c *dataCheck) walk(n parse.Node, s *dataScope) {
	switch n := n.(type) {
	case *parse.ListNode:
		if n == nil {
			return
		}
		for _, m := range n.Nodes {
			c.walk(m, s)
		}
	case *parse.ActionNode:
		c.pipe(n.Pipe, s)
	case *parse.IfNode:
		in := s.child(s.dot)
		c.pipe(n.Pipe, in)
		c.walk(n.List, in.child(s.dot))
		c.walk(n.ElseList, in.child(s.dot))
	case *parse.WithNode:
		in := s.child(s.dot)
		t := c.pipe(n.Pipe, in)
		c.walk(n.List, in.child(t))
		c.walk(n.ElseList, in.child(s.dot))
	case *parse.RangeNode:
		in := s.child(s.dot)
		key, elem := rangeTypes(c.pipe(n.Pipe, in))
		c.walk(n.ElseList, in.child(s.dot)) // where its variables are all of it
		each := in.child(elem)
		switch len(n.Pipe.Decl) {
		case 1:
			each.set(n.Pipe, 0, elem)
		case 2:
			each.set(n.Pipe, 0, key)
			each.set(n.Pipe, 1, elem)
		}
		c.walk(n.List, each)
	case *parse.TemplateNode:
		c.template(n.Name, c.pipe(n.Pipe, s))
	}
}

// pipe returns the type a pipeline gives, setting its variables.
func (c *dataCheck) pipe(p *parse.PipeNode, s *dataScope) reflect.Type {
	if p == nil {
		return nil
	}
	var t reflect.Type
	for i, cmd := range p.Cmds {
		if i == 0 {
			t = c.command(cmd, s, nil)
		} else {
			t = c.command(cmd, s, p.Cmds[i-1], t)
		}
	}
	for i := range p.Decl {
		s.set(p, i, t)
	}
	return t
}

// command returns the type a command gives. After a | the last argument is
// what came before, from the command before.
func (c *dataCheck) command(cmd *parse.CommandNode, s *dataScope, before *parse.CommandNode, last ...reflect.Type) reflect.Type {
	var args []reflect.Type
	for _, a := range cmd.Args[1:] {
		args = append(args, c.arg(a, s))
	}
	args = append(args, last...)
	id, ok := cmd.Args[0].(*parse.IdentifierNode)
	if !ok {
		return c.arg(cmd.Args[0], s)
	}
	msg, ok := "", false
	if len(cmd.Args) > 1 {
		msg, ok = literal(cmd.Args[1])
	} else if before != nil {
		msg, ok = literal(before)
	}
	switch {
	case !ok:
	case id.Ident == "t" && !c.message(msg):
		c.errorf(cmd, "no message %s", msg)
	case id.Ident == "tn" && !(c.message(msg+".one") && c.message(msg+".other")):
		c.errorf(cmd, "no plural message %s", msg)
	}
	switch id.Ident {
	case "not", "eq", "ne", "lt", "le", "gt", "ge":
		return reflect.TypeFor[bool]()
	case "len":
		return reflect.TypeFor[int]()
	case "print", "printf", "println", "html", "js", "urlquery":
		return reflect.TypeFor[string]()
	case "index":
		t := firstOf(args)
		for range args[min(1, len(args)):] {
			_, t = rangeTypes(t)
		}
		return t
	case "slice":
		return firstOf(args)
	}
	return c.funcResult(id.Ident)
}

// literal is the string a node is, if it's nothing but one.
func literal(n parse.Node) (string, bool) {
	switch n := n.(type) {
	case *parse.StringNode:
		return n.Text, true
	case *parse.PipeNode:
		if len(n.Cmds) == 1 {
			return literal(n.Cmds[0])
		}
	case *parse.CommandNode:
		if len(n.Args) == 1 {
			return literal(n.Args[0])
		}
	}
	return "", false
}

func firstOf(ts []reflect.Type) reflect.Type {
	if len(ts) == 0 {
		return nil
	}
	return ts[0]
}

func (c *dataCheck) funcResult(name string) reflect.Type {
	f, ok := c.funcs[name]
	if !ok {
		return nil
	}
	ft := reflect.TypeOf(f)
	if ft.NumOut() == 0 {
		return nil
	}
	return known(ft.Out(0))
}

func (c *dataCheck) arg(n parse.Node, s *dataScope) reflect.Type {
	switch n := n.(type) {
	case *parse.FieldNode:
		return c.fields(n, s.dot, n.Ident)
	case *parse.ChainNode:
		return c.fields(n, c.arg(n.Node, s), n.Field)
	case *parse.VariableNode:
		return c.fields(n, s.of(n.Ident[0]).vars[n.Ident[0]], n.Ident[1:])
	case *parse.PipeNode:
		return c.pipe(n, s.child(s.dot))
	case *parse.DotNode:
		return s.dot
	case *parse.IdentifierNode:
		return c.funcResult(n.Ident)
	case *parse.StringNode:
		return reflect.TypeFor[string]()
	case *parse.BoolNode:
		return reflect.TypeFor[bool]()
	}
	return nil
}

func (c *dataCheck) fields(n parse.Node, t reflect.Type, names []string) reflect.Type {
	for _, name := range names {
		if t = c.field(n, t, name); t == nil {
			return nil
		}
	}
	return t
}

// field is what text/template finds for .name on a value of type t: a
// method, else a struct's field, else a map's entry.
func (c *dataCheck) field(n parse.Node, t reflect.Type, name string) reflect.Type {
	if t == nil {
		return nil
	}
	if t == reflect.TypeFor[*web.Page]() && name == "Data" {
		if c.data == nil {
			c.errorf(n, "the page has no Data")
		}
		return c.data
	}
	for _, mt := range []reflect.Type{t, reflect.PointerTo(t)} {
		if m, ok := mt.MethodByName(name); ok {
			if m.Type.NumOut() == 0 {
				return nil
			}
			return known(m.Type.Out(0))
		}
	}
	base := t
	if base.Kind() == reflect.Pointer {
		base = base.Elem()
	}
	switch base.Kind() {
	case reflect.Struct:
		if f, ok := base.FieldByName(name); ok && f.IsExported() {
			return known(f.Type)
		}
	case reflect.Map:
		if base.Key().Kind() == reflect.String {
			return known(base.Elem())
		}
	case reflect.Interface:
		return nil
	}
	c.errorf(n, "no field %s in %v", name, t)
	return nil
}

// known is t, or nil when t says nothing about what it will hold.
func known(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Interface && t.NumMethod() == 0 {
		return nil
	}
	return t
}

// rangeTypes are the key and element of ranging over t.
func rangeTypes(t reflect.Type) (key, elem reflect.Type) {
	if t == nil {
		return nil, nil
	}
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		return reflect.TypeFor[int](), known(t.Elem())
	case reflect.Map:
		return known(t.Key()), known(t.Elem())
	case reflect.Chan:
		return nil, known(t.Elem())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return t, t
	}
	return nil, nil
}
