package main

import (
	"strings"

	"golang.org/x/net/html"
)

func (j job) markdown() bool { return j.Format == "md" || j.Format == "doc-md" }

// Only advertise recognizable inline containers. Never decode their payloads.
func structuredHints(root *html.Node) []string {
	ld, next := false, false
	for n := range root.Descendants() {
		if n.Type != html.ElementNode || n.Data != "script" || has(n, "src") {
			continue
		}
		kind, _, _ := strings.Cut(attr(n, "type"), ";")
		kind = strings.TrimSpace(kind)
		ld = ld || strings.EqualFold(kind, "application/ld+json")
		next = next || (attr(n, "id") == "__NEXT_DATA__" && strings.EqualFold(kind, "application/json"))
		if ld && next {
			break
		}
	}
	var hints []string
	if ld {
		hints = append(hints, "json-ld")
	}
	if next {
		hints = append(hints, "next-data")
	}
	return hints
}

func codeLanguage(pre *html.Node) string {
	for _, el := range []*html.Node{pre.FirstChild, pre} {
		if el == nil || el.Type != html.ElementNode || (el != pre && el.Data != "code") {
			continue
		}
		class := attr(el, "class")
		if len(class) > 1024 {
			continue
		}
		for _, name := range strings.Fields(class) {
			lang, ok := strings.CutPrefix(name, "language-")
			if !ok {
				lang, ok = strings.CutPrefix(name, "lang-")
			}
			if !ok || len(lang) == 0 || len(lang) > 32 {
				continue
			}
			for _, r := range lang {
				if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("+#_.-", r)) {
					return ""
				}
			}
			return lang
		}
	}
	return ""
}

// Keep speculative formatting small and atomic. Complex structures, links,
// hidden cells and spans fall through to the existing document renderer.
var cellEscape = strings.NewReplacer("\\", "\\\\", "|", "\\|", "[", "\\[", "]", "\\]", "`", "\\`", "*", "\\*", "_", "\\_", "<", "&lt;", ">", "&gt;", "&", "&amp;")

func cellText(n *html.Node) (string, bool) {
	if noise(n) || has(n, "rowspan") || has(n, "colspan") {
		return "", false
	}
	size := 0
	for el := range n.Descendants() {
		if el.Type == html.TextNode {
			size += len(el.Data)
			if size > 2048 {
				return "", false
			}
			continue
		}
		if el.Type != html.ElementNode || noise(el) {
			return "", false
		}
		switch el.Data {
		case "code", "span", "em", "strong", "b", "i":
		default:
			return "", false
		}
	}
	return cellEscape.Replace(plain(n)), true
}

func whitespaceNode(n *html.Node) bool {
	return n.Type == html.CommentNode || (n.Type == html.TextNode && strings.TrimSpace(n.Data) == "")
}

const tableStructureIncomplete = "table_structure_incomplete"
const maxFormattedTable = 32 << 10

// Validate the same table for JSON and doc-md. JSON only needs the outcome
// and does not retain a rendered block.
func markdownTable(table *html.Node, render bool) (string, bool) {
	var b strings.Builder
	size := 0
	write := func(s string) {
		size += len(s)
		if render && size <= maxFormattedTable {
			b.WriteString(s)
		}
	}
	rows, cols := 0, 0
	row := func(tr *html.Node) bool {
		if tr.Type != html.ElementNode || tr.Data != "tr" || noise(tr) || rows >= 100 {
			return false
		}
		if rows > 0 {
			write("\n")
		}
		write("|")
		count := 0
		for cell := tr.FirstChild; cell != nil; cell = cell.NextSibling {
			if whitespaceNode(cell) {
				continue
			}
			if cell.Type != html.ElementNode || (rows == 0 && cell.Data != "th") || (rows != 0 && cell.Data != "td") || count >= 16 {
				return false
			}
			s, ok := cellText(cell)
			if !ok || (rows == 0 && s == "") {
				return false
			}
			write(" ")
			write(s)
			write(" |")
			if size > maxFormattedTable {
				return false
			}
			count++
		}
		if rows == 0 {
			cols = count
			write("\n|" + strings.Repeat(" --- |", cols))
		}
		rows++
		return cols > 0 && count == cols && size <= maxFormattedTable
	}
	for n := table.FirstChild; n != nil; n = n.NextSibling {
		if whitespaceNode(n) {
			continue
		}
		if n.Type != html.ElementNode || noise(n) {
			return "", false
		}
		switch n.Data {
		case "thead", "tbody":
			for tr := n.FirstChild; tr != nil; tr = tr.NextSibling {
				if !whitespaceNode(tr) && !row(tr) {
					return "", false
				}
			}
		case "tr":
			if !row(n) {
				return "", false
			}
		default:
			return "", false
		}
	}
	if rows < 2 {
		return "", false
	}
	return b.String(), true
}

func markdownDefinitions(dl *html.Node) string {
	var b strings.Builder
	term := ""
	for n := dl.FirstChild; n != nil; n = n.NextSibling {
		if whitespaceNode(n) {
			continue
		}
		if n.Type != html.ElementNode || (term == "" && n.Data != "dt") || (term != "" && n.Data != "dd") {
			return ""
		}
		s, ok := cellText(n)
		if !ok || s == "" {
			return ""
		}
		if term == "" {
			term = s
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("- **" + term + "**: " + s)
		if b.Len() > 32<<10 {
			return ""
		}
		term = ""
	}
	if term != "" {
		return ""
	}
	return b.String()
}
