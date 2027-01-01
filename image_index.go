package main

import (
	"strings"

	"golang.org/x/net/html"
)

const imageRefsLimited = "image_limit"
const imageRefsOmitted = "image_refs_omitted"

// These are untrusted display references, never fetch targets. Work is bounded
// by the existing article traversal; only inspect immediate caption siblings.
type imageRef struct {
	ID         int    `json:"id"`
	DisplayURL string `json:"display_url"`
	Alt        string `json:"alt"`
	Context    string `json:"context"`
	Redacted   bool   `json:"redacted"`
}

func imageContext(n *html.Node) string {
	for side, s := range []*html.Node{n.NextSibling, n.PrevSibling} {
		for i := 0; i < 4 && s != nil; i++ {
			if s.Type == html.TextNode {
				if text := flatten(cut(s.Data, 384)); text != "" {
					return cut(text, 256)
				}
			} else if s.Type == html.ElementNode {
				if s.Data == "figcaption" && !hidden(s) && !noise(s) {
					// Avoid traversing hidden descendants or unbounded ancestor text.
					for t, j := s.FirstChild, 0; t != nil && j < 8; t, j = t.NextSibling, j+1 {
						if t.Type == html.TextNode {
							if text := flatten(cut(t.Data, 384)); text != "" {
								return cut(text, 256)
							}
						}
					}
				}
				break
			}
			if side == 0 {
				s = s.NextSibling
			} else {
				s = s.PrevSibling
			}
		}
	}
	return ""
}

func (p *page) indexImage(n *html.Node) bool {
	if len(p.Images) >= 20 {
		p.warn(imageRefsLimited)
		return false
	}
	src := strings.TrimSpace(attr(n, "src"))
	if src == "" || strings.HasPrefix(src, "#") || len(src) > 2048 || p.base == nil {
		return false
	}
	u, err := resolve(p.base, src)
	if err != nil || !publicProxyTarget(u) {
		return false
	}
	redacted := u.RawQuery != "" || u.Fragment != "" || u.ForceQuery
	u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = "", "", "", false
	display := u.String()
	if len(display) > 2048 {
		p.warn(imageRefsLimited)
		return false
	}
	p.Images = append(p.Images, imageRef{ID: len(p.Images) + 1, DisplayURL: display, Alt: cut(flatten(attr(n, "alt")), 320), Context: imageContext(n), Redacted: redacted})
	return true
}
