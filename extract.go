package main

import (
	"errors"
	"slices"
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
	return boundedTreeAt(root, 0)
}
func boundedTreeAt(root *html.Node, depth int) bool {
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
	return check(root, depth)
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
	score, bestSize := 0, 0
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
			bestSize = size
			best = n
		}
		return size, links, paras
	}
	size, ln, p := walk(body)
	bodyWeight := size - 2*ln + 90*p
	if best != nil && bodyWeight > 0 && bestSize*100 >= size*35 && score >= bodyWeight*65/100 && (score >= 240 || best.Data == "article" || best.Data == "main") {
		return best
	}
	return body
}

var mdEscape = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]")
var mdDestination = strings.NewReplacer("<", "%3C", ">", "%3E", " ", "%20", "\n", "%0A", "\r", "%0D", "\t", "%09", "\\", "%5C")

func backticks(s string, minimum int) string {
	run := 0
	for _, r := range s {
		if r == '`' {
			run++
			minimum = max(minimum, run+1)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", minimum)
}

type writer struct {
	b                           strings.Builder
	breaks                      int
	space                       bool
	truncated                   bool
	prefix, marker, blankPrefix string
	md, exact, inLabel          bool
	p                           *page
}

func (w *writer) line(k int) {
	if w.marker != "" {
		return // No blank line between a list/quote marker and its first block.
	}
	if w.breaks < k {
		w.breaks = k
	}
	w.space = false
}
func (w *writer) put(s string) {
	if w.truncated {
		return
	}
	room := maxText - w.b.Len()
	if len(s) > room {
		w.truncated = true
		s = cut(s, room)
	}
	w.b.WriteString(s)
}
func (w *writer) write(s string) {
	if s == "" || w.truncated {
		return
	}
	if w.b.Len() > 0 {
		if w.breaks > 0 {
			for i := 0; i < w.breaks; i++ {
				w.put("\n")
				if i+1 < w.breaks {
					blank := w.prefix
					if w.marker != "" {
						blank = w.blankPrefix
					}
					w.put(strings.TrimRight(blank, " "))
				} else if w.marker == "" {
					w.put(w.prefix)
				}
			}
		} else if w.space {
			w.put(" ")
		}
	}
	if w.marker != "" {
		w.put(w.marker)
		w.marker = ""
	}
	w.breaks = 0
	w.space = false
	if w.prefix != "" {
		for {
			line, rest, ok := strings.Cut(s, "\n")
			if !ok || w.truncated {
				break
			}
			w.put(line)
			w.put("\n")
			w.put(w.prefix)
			s = rest
		}
	}
	w.put(s)
}
func (w *writer) node(n *html.Node) {
	if w.truncated {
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
	docMarkdown := w.p.Format == "doc-md"
	if tag == "table" && docMarkdown {
		if w.md {
			if formatted, ok := markdownTable(n, true); ok {
				w.line(2)
				w.write(formatted)
				w.line(2)
				return
			}
		}
		// A table inside a link label also falls through to plain text.
		w.p.warn("format_fallback")
		w.p.warn(tableStructureIncomplete)
	} else if tag == "table" && !w.inLabel && (w.p.Format == "json" || w.p.Format == "jsonl") {
		if !slices.Contains(w.p.Signals, tableStructureIncomplete) {
			if _, ok := markdownTable(n, false); !ok {
				w.p.warn(tableStructureIncomplete)
			}
		}
	}
	if w.md && docMarkdown && tag == "dl" {
		if formatted := markdownDefinitions(n); formatted != "" {
			w.line(2)
			w.write(formatted)
			w.line(2)
			return
		}
		w.p.warn("format_fallback")
	}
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
			fence := backticks(s, 3)
			lang := ""
			if w.p.Format == "doc-md" {
				lang = codeLanguage(n)
			}
			w.write(fence + lang + "\n" + s + "\n" + fence)
		} else {
			w.write(s)
		}
		w.line(2)
		return
	case "img":
		// JSON link labels traverse their children separately from the body.
		if w.p.ImageIndex && !w.inLabel && !w.p.indexImage(n) {
			w.p.ImagesOmitted++
		}
		w.write(flatten(attr(n, "alt")))
		return
	}
	if block > 0 {
		w.line(block)
	}
	var suffix string
	if tag == "a" && !w.inLabel && has(n, "href") && ((w.p.job.Links && len(w.p.result.Links) < 100) || w.md) {
		u, err := resolve(w.p.base, attr(n, "href"))
		if err == nil {
			// Render visible children as plain text so a card containing
			// headings/paragraphs stays a single Markdown link.
			labelWriter := writer{p: w.p, exact: w.exact, inLabel: true}
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				labelWriter.node(child)
			}
			label := flatten(labelWriter.b.String())
			if label != "" && w.p.job.Links && len(w.p.result.Links) < 100 {
				w.p.result.Links = append(w.p.result.Links, link{cut(label, 240), cut(u.String(), 2048)})
			}
			if w.md && label != "" {
				w.write("[" + mdEscape.Replace(label) + "](<" + mdDestination.Replace(u.String()) + ">)")
				w.truncated = w.truncated || labelWriter.truncated
				w.space = labelWriter.space
				return
			}
		}
	}
	parentPrefix, parentMarker := w.prefix, w.marker
	start := w.b.Len()
	if w.md {
		switch tag {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			w.write(strings.Repeat("#", int(tag[1]-'0')))
			w.space = true
		case "li", "blockquote":
			if w.marker == "" {
				w.blankPrefix = w.prefix
				w.marker = w.prefix
			}
			if tag == "li" {
				w.marker += "- "
				w.prefix += "  "
			} else {
				w.marker += "> "
				w.prefix += "> "
			}
		case "strong", "b", "em", "i":
			if plain(n) == "" {
				break
			}
			suffix = "*"
			if tag == "strong" || tag == "b" {
				suffix = "**"
			}
			w.write(suffix)
		case "code":
			s := flatten(rawText(n))
			if s != "" {
				fence := backticks(s, 1)
				if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
					s = " " + s + " "
				}
				w.write(fence + s + fence)
			}
			return
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.node(c)
	}
	if suffix != "" {
		space := w.space
		w.space = false
		w.write(suffix)
		w.space = space
	}
	if w.md && (tag == "li" || tag == "blockquote") {
		w.prefix = parentPrefix
		if start == w.b.Len() {
			w.marker = parentMarker
		}
	}
	if block > 0 {
		w.line(block)
	}
}
func (p *page) extract() error {
	if p.readingMode() {
		return p.extractReading()
	}
	w := writer{p: p, md: p.markdown(), exact: p.Select != ""}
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
	if w.truncated {
		p.warn("text_truncated")
	}
	if p.ImagesOmitted != 0 {
		p.warn(imageRefsOmitted)
	}
	p.Text = strings.TrimSpace(w.b.String())
	// Only the chosen static article, never the DOM, hidden text or a future
	// dynamic page. Read the writer bit even when the warning list is full.
	if p.ReportCoverage {
		p.Coverage = "unknown"
		if w.truncated {
			p.Coverage = "incomplete"
		} else if p.job.Mode == "static" && p.Select == "" && !p.markdown() &&
			p.Text != "" && !p.hasBodyWarnings() && !p.Interactive && p.Submit == "" {
			p.Coverage = "complete"
		}
	}
	return nil
}
