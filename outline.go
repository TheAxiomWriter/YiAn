package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"unicode"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

const maxOutlineItems = 100
const maxHeadingBytes = 240

type outlineItem struct {
	Index int    `json:"index"`
	Level int    `json:"level"`
	Title string `json:"title"`
}

func (j job) readingMode() bool { return j.WantOutline || j.Section != 0 }

func (j *job) setSection(s string) error {
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n == 0 || n > maxOutlineItems {
		return errors.New("section must be a decimal index from 1 to 100")
	}
	j.Section = int(n)
	return nil
}
func (j *job) setContentHash(s string) error {
	if len(s) == sha256.Size*2 {
		if _, err := hex.DecodeString(s); err == nil {
			j.IfContentSHA256 = strings.ToLower(s)
			return nil
		}
	}
	return errors.New("expected a 64-digit hexadecimal SHA-256")
}

func (j job) checkReadingMode() string {
	switch {
	case j.WantOutline && j.Section != 0:
		return "choose --outline or --section"
	case j.WantOutline && j.Format != "json" && j.Format != "jsonl":
		return "--outline requires json or jsonl"
	case j.WantOutline && (j.Expect != "" || j.Links):
		return "--outline cannot use --expect or --links"
	case j.IfContentSHA256 != "" && j.Section == 0:
		return "--if-content-sha256 requires --section"
	case j.readingMode() && (j.Interactive || j.Submit != ""):
		return "reading modes cannot use --interactive or --submit"
	}
	return ""
}

func (r *result) redactSources() {
	r.URL, _, _ = strings.Cut(r.URL, "#")
	r.URL, _, _ = strings.Cut(r.URL, "?")
	r.Final, _, _ = strings.Cut(r.Final, "#")
	r.Final, _, _ = strings.Cut(r.Final, "?")
}

// Unlike ordinary --select, a section index has exactly one visible scope.
// Use the whole body to avoid dropping headings in dispersed documentation.
func (p *page) readingScope() (*html.Node, error) {
	scope := first(p.root, "body")
	if p.Select != "" {
		sel, err := selector(p.Select)
		if err != nil {
			return nil, errors.New("invalid CSS selector")
		}
		nodes := cascadia.QueryAll(p.root, sel)
		if len(nodes) != 1 {
			return nil, errors.New("reading requires exactly one CSS match")
		}
		scope = nodes[0]
	}
	for n := scope; n != nil; n = n.Parent {
		if noise(n) {
			return nil, errors.New("scope is hidden or excluded")
		}
	}
	if scope == nil {
		return nil, errors.New("no document body")
	}
	return scope, nil
}

// Sample only the displayed label. The digest still covers all text.
func headingName(n *html.Node) (string, bool) {
	var b strings.Builder
	space := false
	var visit func(*html.Node)
	visit = func(el *html.Node) {
		if b.Len() > maxHeadingBytes || noise(el) {
			return
		}
		var s string
		switch {
		case el.Type == html.TextNode:
			s = el.Data
		case el.Data == "img":
			s = attr(el, "alt")
		case el.Data == "br":
			s = " "
		default:
			for c := el.FirstChild; c != nil; c = c.NextSibling {
				visit(c)
			}
			return
		}
		for _, r := range clean(s) {
			if unicode.IsSpace(r) {
				if b.Len() > 0 {
					space = true
				}
				continue
			}
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteRune(r)
			if b.Len() > maxHeadingBytes {
				return
			}
		}
	}
	visit(n)
	return strings.TrimSpace(cut(b.String(), maxHeadingBytes)), b.Len() > maxHeadingBytes
}

// Hash framed fields of the filtered DOM, not response bytes or truncated
// output. Copy only the requested range, pruning excluded descendants even
// inside pre/code. Section boundaries can cross nested container boundaries.
func (p *page) extractReading() error {
	scope, err := p.readingScope()
	if err != nil {
		return err
	}
	h := sha256.New()
	var header [9]byte
	field := func(kind byte, s string) {
		header[0] = kind
		binary.BigEndian.PutUint64(header[1:], uint64(len(s)))
		h.Write(header[:])
		h.Write([]byte(s))
	}
	field('v', "yian-reading-v1")
	field('u', p.current.String())
	field('b', p.base.String())
	field('s', p.Select)
	part := &html.Node{Type: html.DocumentNode}
	count, active := 0, 0
	found := false
	var walk func(*html.Node, *html.Node)
	walk = func(n, parent *html.Node) {
		if n.Type == html.TextNode {
			field('t', n.Data)
			if active != 0 {
				parent.AppendChild(textNode(n.Data))
			}
			return
		}
		if n.Type != html.ElementNode || noise(n) {
			return
		}
		field('<', n.Data)
		switch n.Data {
		case "pre", "code":
			field('c', attr(n, "class"))
		case "th", "td":
			if has(n, "colspan") {
				field('x', attr(n, "colspan"))
			}
			if has(n, "rowspan") {
				field('y', attr(n, "rowspan"))
			}
		case "a":
			if has(n, "href") {
				field('a', attr(n, "href"))
			}
		case "img":
			field('i', attr(n, "alt"))
		case "h1", "h2", "h3":
			title, short := headingName(n)
			if title != "" {
				level := int(n.Data[1] - '0')
				count++
				if p.WantOutline {
					if count <= maxOutlineItems {
						p.Outline = append(p.Outline, outlineItem{count, level, title})
					}
					if short || count > maxOutlineItems {
						p.OutlineTruncated = true
					}
				}
				if level <= active {
					active = 0
				}
				if count == p.Section {
					active = level
					found = true
				}
			}
		}
		if active != 0 {
			el := &html.Node{Type: n.Type, Data: n.Data, DataAtom: n.DataAtom, Attr: n.Attr, Namespace: n.Namespace}
			parent.AppendChild(el)
			parent = el
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, parent)
		}
		field('>', "")
	}
	walk(scope, part)
	p.ContentSHA256 = hex.EncodeToString(h.Sum(nil))
	if p.IfContentSHA256 != "" && p.IfContentSHA256 != p.ContentSHA256 {
		return errors.New("content changed; request a fresh outline")
	}
	if count == 0 {
		return errors.New("no visible h1-h3 headings")
	}
	if p.WantOutline {
		p.StructuredData = structuredHints(p.root)
		return nil
	}
	if !found {
		return errors.New("section index not found")
	}
	w := writer{p: p, md: p.markdown()}
	w.node(part)
	if w.truncated {
		p.warn("text_truncated")
	}
	p.Text = strings.TrimSpace(w.b.String())
	return nil
}
