package main

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type formInfo struct {
	Method string   `json:"method"`
	Action string   `json:"action"`
	Fields []string `json:"fields"`
	Index  int      `json:"index"`
}

func element(tag string) *html.Node {
	return &html.Node{Type: html.ElementNode, Data: tag, DataAtom: atom.Lookup([]byte(tag))}
}
func textNode(s string) *html.Node { return &html.Node{Type: html.TextNode, Data: s} }
func attr(n *html.Node, k string) string {
	if n != nil {
		for _, a := range n.Attr {
			if a.Key == k {
				return a.Val
			}
		}
	}
	return ""
}
func has(n *html.Node, k string) bool {
	for _, a := range n.Attr {
		if a.Key == k {
			return true
		}
	}
	return false
}
func setAttr(n *html.Node, k, v string) {
	for i, a := range n.Attr {
		if a.Key == k {
			n.Attr[i].Val = v
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: k, Val: v})
}
func selector(s string) (cascadia.Selector, error) {
	if len(s) > 512 || strings.Count(s, ":") > 12 || strings.Count(s, ",") > 24 {
		return nil, errors.New("selector too complex")
	}
	return cascadia.Compile(s)
}
func query(n *html.Node, s string) []*html.Node {
	sel, err := selector(s)
	if n == nil || err != nil {
		return nil
	}
	return cascadia.QueryAll(n, sel)
}
func first(n *html.Node, s string) *html.Node {
	sel, err := selector(s)
	if n == nil || err != nil {
		return nil
	}
	return cascadia.Query(n, sel)
}
func boundedTree(root *html.Node) bool {
	count := 0
	var check func(*html.Node, int) bool
	check = func(n *html.Node, d int) bool {
		count++
		if count > maxNodes || d > maxDepth {
			return false
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if !check(c, d+1) {
				return false
			}
		}
		return true
	}
	return check(root, 0)
}
func cut(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if (unicode.IsControl(r) && r != '\n' && r != '\t') || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, s)
}
func flatten(s string) string { return strings.Join(strings.Fields(clean(s)), " ") }
func rawText(n *html.Node) string {
	var b strings.Builder
	var rec func(*html.Node)
	rec = func(cur *html.Node) {
		if cur == nil {
			return
		}
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return b.String()
}
func plain(n *html.Node) string { return flatten(rawText(n)) }
func hidden(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.Data {
	case "head", "script", "style", "template", "noscript", "svg", "canvas", "iframe", "object", "embed", "input", "textarea":
		return true
	}
	style := strings.ToLower(strings.Join(strings.Fields(attr(n, "style")), ""))
	return has(n, "hidden") || attr(n, "aria-hidden") == "true" || strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden")
}
func noise(n *html.Node) bool {
	if hidden(n) {
		return true
	}
	if n.Type != html.ElementNode {
		return false
	}
	switch n.Data {
	case "nav", "footer", "aside":
		return true
	}
	switch attr(n, "role") {
	case "navigation", "contentinfo", "banner":
		return true
	}
	for _, t := range strings.Fields(strings.ToLower(attr(n, "class") + " " + attr(n, "id"))) {
		switch t {
		case "sidebar", "breadcrumbs", "advertisement", "cookie-banner", "related-posts", "share-buttons":
			return true
		}
	}
	return false
}

// Prefer a semantic container. For unmarked prose, rank paragraphs and
// non-link text bottom-up. Keep the whole body for dispersed lists/cards.
func mainPart(root *html.Node) *html.Node {
	body := first(root, "body")
	if body == nil {
		return root
	}
	var best *html.Node
	score := 0
	var walk func(*html.Node) (int, int, int)
	walk = func(n *html.Node) (int, int, int) {
		if n.Type == html.TextNode {
			return len(strings.TrimSpace(n.Data)), 0, 0
		}
		if noise(n) {
			return 0, 0, 0
		}
		size, links, paras := 0, 0, 0
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			a, b, d := walk(c)
			size += a
			links += b
			paras += d
		}
		if n.Data == "a" {
			links = size
		}
		if n.Data == "p" && size > 30 {
			paras++
		}
		weight := size - 2*links + paras*90
		if n.Data == "main" || attr(n, "role") == "main" {
			weight += 300
		}
		if n.Data == "article" {
			weight += 220
		}
		if (n.Data == "main" || n.Data == "article" || n.Data == "section" || n.Data == "div" || attr(n, "role") == "main") && size > 0 && weight > score {
			score = weight
			best = n
		}
		return size, links, paras
	}
	size, ln, p := walk(body)
	if best != nil && score >= (size-2*ln+90*p)*65/100 && (score >= 240 || best.Data == "article" || best.Data == "main") {
		return best
	}
	return body
}

var mdEscape = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]")

type writer struct {
	b         strings.Builder
	breaks    int
	space     bool
	md, exact bool
	p         *page
}

func (w *writer) line(k int) {
	if w.breaks < k {
		w.breaks = k
	}
	w.space = false
}
func (w *writer) write(s string) {
	if s == "" || w.b.Len() >= maxText {
		return
	}
	if w.b.Len() > 0 {
		if w.breaks > 0 {
			w.b.WriteString(strings.Repeat("\n", w.breaks))
		} else if w.space {
			w.b.WriteByte(' ')
		}
	}
	w.breaks = 0
	w.space = false
	w.b.WriteString(cut(s, maxText))
}
func (w *writer) node(n *html.Node) {
	if w.b.Len() >= maxText {
		return
	}
	if n.Type == html.TextNode {
		s := n.Data
		if len(s) == 0 {
			return
		}
		a, _ := utf8.DecodeRuneInString(s)
		z, _ := utf8.DecodeLastRuneInString(s)
		if unicode.IsSpace(a) {
			w.space = true
		}
		t := flatten(s)
		if w.md {
			t = mdEscape.Replace(t)
		}
		w.write(t)
		if unicode.IsSpace(z) {
			w.space = true
		}
		return
	}
	if hidden(n) || (!w.exact && noise(n)) || (n.Type != html.ElementNode && n.Type != html.DocumentNode) {
		return
	}
	tag := n.Data
	block := 0
	switch tag {
	case "h1", "h2", "h3", "h4", "h5", "h6", "p", "article", "section", "blockquote", "ul", "ol", "table", "hr":
		block = 2
	case "br", "div", "tr", "li", "dl", "dt", "dd", "header", "main":
		block = 1
	case "td", "th":
		if n.PrevSibling != nil {
			w.space = true
		}
	case "pre":
		w.line(2)
		s := strings.Trim(clean(rawText(n)), "\n")
		if w.md {
			fence := "```"
			for strings.Contains(s, fence) && len(fence) < 20 {
				fence += "`"
			}
			w.write(fence + "\n" + s + "\n" + fence)
		} else {
			w.write(s)
		}
		w.line(2)
		return
	case "img":
		w.write(flatten(attr(n, "alt")))
		return
	}
	if block > 0 {
		w.line(block)
	}
	var suffix string
	if tag == "a" && has(n, "href") && (w.p.job.Links || w.md) {
		u, err := resolve(w.p.base, attr(n, "href"))
		if err == nil {
			label := cut(plain(n), 240)
			if label != "" && w.p.job.Links && len(w.p.result.Links) < 100 {
				w.p.result.Links = append(w.p.result.Links, link{label, cut(u.String(), 2048)})
			}
			if w.md && label != "" {
				w.write("[")
				suffix = "](<" + u.String() + ">)"
			}
		}
	}
	if w.md {
		switch tag {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			w.write(strings.Repeat("#", int(tag[1]-'0')))
			w.space = true
		case "li":
			w.write("-")
			w.space = true
		case "blockquote":
			w.write(">")
			w.space = true
		case "strong", "b":
			w.write("**")
			suffix = "**"
		case "em", "i":
			w.write("*")
			suffix = "*"
		case "code":
			w.write("`")
			suffix = "`"
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.node(c)
	}
	if suffix != "" {
		w.space = false
		w.write(suffix)
	}
	if block > 0 {
		w.line(block)
	}
}
func (p *page) extract() error {
	w := writer{p: p, md: p.Format == "md", exact: p.Select != ""}
	p.Title = cut(plain(first(p.root, "title")), 400)
	if p.Select != "" {
		sel, err := selector(p.Select)
		if err != nil {
			return errors.New("invalid CSS selector")
		}
		matches := cascadia.QueryAll(p.root, sel)
		if len(matches) == 0 {
			return errors.New("selector did not match")
		}
		for _, n := range matches {
			w.line(2)
			w.node(n)
		}
	} else {
		w.node(mainPart(p.root))
	}
	if w.b.Len() >= maxText {
		p.warn("text_truncated")
	}
	p.Text = strings.TrimSpace(cut(w.b.String(), maxText))
	return nil
}
