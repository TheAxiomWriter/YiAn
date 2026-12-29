package main

import (
	"encoding/json"
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

type dom struct {
	p                  *page
	vm                 *goja.Runtime
	ids                map[*html.Node]int
	nodes              []*html.Node
	current            *html.Node
	writeCursor        *html.Node
	mutations, written int
}

func (d *dom) raise(msg string) { panic(d.vm.NewTypeError(msg)) }
func (d *dom) id(n *html.Node) int {
	if n == nil {
		return 0
	}
	if i, ok := d.ids[n]; ok {
		return i
	}
	if len(d.nodes) > maxNodes {
		d.raise("DOM handle limit")
	}
	i := len(d.nodes)
	d.nodes = append(d.nodes, n)
	d.ids[n] = i
	return i
}
func (d *dom) get(i int) *html.Node {
	if i < 1 || i >= len(d.nodes) {
		d.raise("invalid node")
	}
	return d.nodes[i]
}
func (d *dom) change(n int) {
	d.mutations++
	d.written += n
	if d.mutations > 12000 || d.written > 5<<20 {
		d.raise("DOM mutation limit")
	}
}
func clear(n *html.Node) {
	for n.FirstChild != nil {
		n.RemoveChild(n.FirstChild)
	}
}

// Depth is measured in edges, as in boundedTree. Validate before detaching
// anything, including when building a subtree outside the document.
func (d *dom) childDepth(n, child *html.Node) int {
	if n.Type != html.ElementNode && n.Type != html.DocumentNode {
		d.raise("invalid parent")
	}
	depth := 0
	for a := n; a != nil; a = a.Parent {
		depth++
		if a == child || depth > maxDepth {
			d.raise("DOM cycle/depth")
		}
	}
	return depth
}
func (d *dom) fragment(n *html.Node, src string, before *html.Node, replace bool) {
	d.change(len(src))
	depth := d.childDepth(n, nil)
	kids, err := html.ParseFragment(strings.NewReader(src), n)
	if err != nil {
		d.raise("invalid HTML fragment")
	}
	for _, child := range kids {
		if !boundedTreeAt(child, depth) {
			d.raise("DOM size/depth limit")
		}
	}
	if replace {
		clear(n)
	}
	for _, child := range kids {
		n.InsertBefore(child, before)
	}
	if !boundedTree(d.p.root) {
		d.raise("DOM size limit")
	}
}
func (d *dom) handles(a []*html.Node) goja.Value {
	ids := make([]int, 0, len(a))
	for _, el := range a {
		ids = append(ids, d.id(el))
	}
	b, _ := json.Marshal(ids)
	return d.vm.ToValue(string(b))
}
func (d *dom) bridge(c goja.FunctionCall) goja.Value {
	op := c.Argument(0).String()
	n := d.get(int(c.Argument(1).ToInteger()))
	arg := func() string { return c.Argument(2).String() }
	val := d.vm.ToValue
	switch op {
	case "new":
		name := strings.ToLower(arg())
		if len(name) == 0 || len(name) > 128 || strings.ContainsAny(name, "<>\n\t /") {
			d.raise("invalid tag")
		}
		d.change(len(name))
		return val(d.id(element(name)))
	case "text":
		s := arg()
		d.change(len(s))
		return val(d.id(textNode(s)))
	case "frag":
		d.change(0)
		return val(d.id(&html.Node{Type: html.DocumentNode, Data: "#fragment"}))
	case "name":
		if n.Type == html.TextNode {
			return val("#text")
		}
		if n.Type == html.CommentNode {
			return val("#comment")
		}
		if n.Type == html.DocumentNode && n == d.p.root {
			return val("#document")
		}
		if n.Type == html.DocumentNode {
			return val("#document-fragment")
		}
		return val(strings.ToUpper(n.Data))
	case "type":
		switch n.Type {
		case html.ElementNode:
			return val(1)
		case html.TextNode:
			return val(3)
		case html.CommentNode:
			return val(8)
		case html.DocumentNode:
			if n == d.p.root {
				return val(9)
			}
			return val(11)
		}
		return val(10)
	case "parent":
		return val(d.id(n.Parent))
	case "next":
		return val(d.id(n.NextSibling))
	case "prev":
		return val(d.id(n.PrevSibling))
	case "first":
		return val(d.id(n.FirstChild))
	case "last":
		return val(d.id(n.LastChild))
	case "current":
		return val(d.id(d.current))
	case "children":
		var a []*html.Node
		for t := n.FirstChild; t != nil; t = t.NextSibling {
			if !c.Argument(2).ToBoolean() || t.Type == html.ElementNode {
				a = append(a, t)
			}
		}
		return d.handles(a)
	case "byid":
		s := arg()
		if s == "" {
			return val(0)
		}
		for node := range n.Descendants() {
			if node.Type == html.ElementNode && attr(node, "id") == s {
				return val(d.id(node))
			}
		}
		return val(0)
	case "byclass":
		s := arg()
		if len(s) > 512 {
			d.raise("class query too long")
		}
		space := func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }
		// Stamp each requested token with the last matching element so
		// duplicate names count once, without a new map per descendant.
		want := make(map[string]*html.Node)
		for _, name := range strings.FieldsFunc(s, space) {
			want[name] = nil
		}
		var matches []*html.Node
		if len(want) != 0 {
			for el := range n.Descendants() {
				if el.Type != html.ElementNode {
					continue
				}
				count := 0
				for _, name := range strings.FieldsFunc(attr(el, "class"), space) {
					if last, ok := want[name]; ok && last != el {
						want[name] = el
						count++
					}
				}
				if count == len(want) {
					matches = append(matches, el)
				}
			}
		}
		return d.handles(matches)
	case "one", "all", "match":
		sel, err := selector(arg())
		if err != nil {
			d.raise("invalid selector")
		}
		if op == "one" {
			return val(d.id(cascadia.Query(n, sel)))
		}
		if op == "all" {
			return d.handles(cascadia.QueryAll(n, sel))
		}
		return val(sel.Match(n))
	case "get":
		k := strings.ToLower(arg())
		if !has(n, k) {
			return goja.Null()
		}
		return val(attr(n, k))
	case "set":
		k, v := strings.ToLower(arg()), c.Argument(3).String()
		d.change(len(k) + len(v))
		if len(n.Attr) > 128 {
			d.raise("attribute limit")
		}
		setAttr(n, k, v)
	case "del":
		key := strings.ToLower(arg())
		for i, a := range n.Attr {
			if a.Key == key {
				n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
				break
			}
		}
	case "attrs":
		attrs := map[string]string{}
		for _, a := range n.Attr {
			attrs[a.Key] = a.Val
		}
		b, _ := json.Marshal(attrs)
		return val(string(b))
	case "content":
		if n == d.p.root || n.Type == html.DoctypeNode {
			return goja.Null()
		}
		if n.Type == html.CommentNode {
			return val(n.Data)
		}
		return val(rawText(n))
	case "setContent":
		if n == d.p.root || n.Type == html.DoctypeNode {
			break
		}
		s := arg()
		d.change(len(s))
		if n.Type == html.TextNode || n.Type == html.CommentNode {
			n.Data = s
			break
		}
		if s != "" {
			d.childDepth(n, nil)
		}
		clear(n)
		if s != "" {
			n.AppendChild(textNode(s))
		}
	case "html", "outer":
		var b strings.Builder
		if op == "outer" {
			html.Render(&b, n)
		} else {
			for t := n.FirstChild; t != nil; t = t.NextSibling {
				html.Render(&b, t)
			}
		}
		return val(b.String())
	case "setHTML", "appendHTML":
		d.fragment(n, arg(), nil, op == "setHTML")
	case "prependHTML":
		d.fragment(n, arg(), n.FirstChild, false)
	case "beforeHTML", "afterHTML":
		if n.Parent == nil || n.Parent.Type != html.ElementNode {
			d.raise("invalid adjacent parent")
		}
		before := n
		if op == "afterHTML" {
			before = n.NextSibling
		}
		d.fragment(n.Parent, arg(), before, false)
	case "write":
		host := first(d.p.root, "body")
		var before *html.Node
		if d.current != nil && d.current.Parent != nil && d.current.Parent.Data != "head" {
			host = d.current.Parent
			before = d.current.NextSibling
			if d.writeCursor != nil && d.writeCursor.Parent == host {
				before = d.writeCursor.NextSibling
			}
		}
		if host == nil {
			d.raise("document has no body")
		}
		d.fragment(host, arg(), before, false)
		if d.current != nil {
			d.writeCursor = host.LastChild
			if before != nil {
				d.writeCursor = before.PrevSibling
			}
		}
	case "insert":
		child := d.get(int(c.Argument(2).ToInteger()))
		var before *html.Node
		if i := int(c.Argument(3).ToInteger()); i > 0 {
			before = d.get(i)
			if before.Parent != n {
				d.raise("reference node is not a child")
			}
		}
		if child == before {
			break
		}
		if child == d.p.root {
			d.raise("invalid parent or child")
		}
		depth := d.childDepth(n, child)
		if child.Type == html.DocumentNode {
			depth-- // The fragment itself is not inserted.
		}
		if !boundedTreeAt(child, depth) {
			d.raise("DOM size/depth limit")
		}
		d.change(0)
		if child.Type == html.DocumentNode {
			for child.FirstChild != nil {
				t := child.FirstChild
				child.RemoveChild(t)
				n.InsertBefore(t, before)
			}
		} else {
			if child.Parent != nil {
				child.Parent.RemoveChild(child)
			}
			n.InsertBefore(child, before)
		}
	case "remove":
		d.change(0)
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
	case "url":
		u, e := resolve(d.p.base, arg())
		if e != nil {
			return val("")
		}
		return val(u.String())
	default:
		d.raise("unknown DOM operation")
	}
	return goja.Undefined()
}
