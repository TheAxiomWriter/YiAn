package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestReadingFlags(t *testing.T) {
	var j job
	for _, s := range []string{"0", "-1", "101", "1.0", "0x1", ""} {
		if j.setSection(s) == nil {
			t.Errorf("accepted section %q", s)
		}
	}
	for _, s := range []string{"", strings.Repeat("a", 63), strings.Repeat("Z", 64)} {
		if j.setContentHash(s) == nil {
			t.Errorf("accepted hash %q", s)
		}
	}
	if j.setSection("100") != nil || j.setContentHash(strings.Repeat("F", 64)) != nil || j.IfContentSHA256 != strings.Repeat("f", 64) || j.checkReadingMode() != "" {
		t.Fatal("valid section rejected")
	}
	for _, bad := range []job{{WantOutline: true, Section: 2, Format: "json"}, {WantOutline: true, Format: "text"}, {WantOutline: true, Format: "json", Links: true}, {WantOutline: true, Format: "json", Expect: "x"}, {IfContentSHA256: "abc"}, {Section: 1, Interactive: true}, {Section: 1, Submit: "#f"}} {
		if bad.checkReadingMode() == "" {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestReadingSections(t *testing.T) {
	const doc = `<body><nav><h1>nav-hidden</h1></nav><div hidden><h1>hidden</h1></div>
 <main><h1>API</h1><section><h2>Same <span>name</span><span hidden>hidden</span></h2><p>first</p>
 <h3>Nested</h3><pre>example<span hidden>hidden</span></pre></section><p>outside</p>
 <h2 style="display: none">hidden</h2><h2>  </h2><p>still included</p>
 <div><h2>Same name</h2><p>second</p></div></main><h1>end</h1></body>`
	p := auditPage(t, doc)
	p.WantOutline = true
	if err := p.extract(); err != nil || len(p.Outline) != 5 || p.Text != "" || p.Outline[1] != (outlineItem{2, 2, "Same name"}) || p.Outline[3] != (outlineItem{4, 2, "Same name"}) {
		t.Fatalf("%v %+v", err, p.result)
	}
	for _, tc := range []struct {
		i    int
		want string
	}{
		{2, "Same name\n\nfirst\n\nNested\n\nexample\n\noutside\n\nstill included"},
		{3, "Nested\n\nexample\n\noutside\n\nstill included"},
		{4, "Same name\n\nsecond"},
	} {
		q := auditPage(t, doc)
		q.Section = tc.i
		q.IfContentSHA256 = p.ContentSHA256
		if err := q.extract(); err != nil || q.Text != tc.want || len(q.Outline) > 0 {
			t.Errorf("section %d: %v got %q", tc.i, err, q.Text)
		}
	}
	for _, sel := range []string{"h2", "nav", "[hidden] h1", "#missing", "!bad"} {
		q := auditPage(t, doc)
		q.WantOutline = true
		q.Select = sel
		if q.extract() == nil {
			t.Errorf("accepted scope %q", sel)
		}
	}
	q := auditPage(t, doc)
	q.WantOutline = true
	q.Select = "main"
	if err := q.extract(); err != nil || len(q.Outline) != 4 || q.ContentSHA256 == p.ContentSHA256 {
		t.Fatal("selector scope", err)
	}
	for _, src := range []string{"<main>no heading</main>", doc} {
		q := auditPage(t, src)
		q.Section = 50
		if q.extract() == nil || q.Text != "" {
			t.Fatal("missing section should fail")
		}
	}
}

func TestReadingLimits(t *testing.T) {
	for _, s := range []string{"<h1>A" + strings.Repeat("中", 100) + "</h1>", strings.Repeat("<h2>Entry</h2>", 101)} {
		p := auditPage(t, s)
		p.WantOutline = true
		if err := p.extract(); err != nil || !p.OutlineTruncated || len(p.Outline) != min(strings.Count(s, "</h"), 100) {
			t.Fatal(err, p.OutlineTruncated, len(p.Outline))
		}
		for _, item := range p.Outline {
			if len(item.Title) > 240 || !utf8.ValidString(item.Title) {
				t.Fatal(item)
			}
		}
	}
}

func TestReadingHash(t *testing.T) {
	doc := "<h1>One</h1><h2>Two</h2>" + strings.Repeat("a", maxText+100) + `<a href="/a">tail</a>`
	p := auditPage(t, doc)
	p.WantOutline = true
	if err := p.extract(); err != nil || len(p.ContentSHA256) != 64 {
		t.Fatal(err)
	}
	for _, change := range []string{"base", "url", "selector", "href", "text", "level"} {
		src := doc
		switch change {
		case "href":
			src = strings.Replace(doc, "/a\"", "/b\"", 1)
		case "text":
			src = doc + "!"
		case "level":
			src = strings.ReplaceAll(doc, "h2", "h3")
		}
		q := auditPage(t, src)
		q.Section = 1
		q.IfContentSHA256 = p.ContentSHA256
		switch change {
		case "base":
			q.base, _ = parseURL("https://example.invalid/else/")
		case "url":
			q.current, _ = parseURL("https://example.invalid/else")
		case "selector":
			q.Select = "body"
		}
		if err := q.extract(); err == nil || !strings.Contains(err.Error(), "content changed") || q.Text != "" || len(q.result.Links) != 0 {
			t.Fatal("stale index", change, err)
		}
	}
}

func TestReadingEvidence(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<form action="/secret"><input name="secret"></form><nav><h1>secret</h1></nav>`)
		for i := 1; i <= 30; i++ {
			fmt.Fprintf(w, "<h2>API %d</h2><p>Fact %d. %s</p>", i, i, strings.Repeat("background ", 80))
		}
	}))
	defer s.Close()
	j := job{URL: s.URL + "/?secret=1#secret", Mode: "static", Format: "json", Bytes: 1 << 20, Timeout: 5 * time.Second, Local: true}
	full := navigate(j)
	j.WantOutline = true
	o := navigate(j)
	j.WantOutline = false
	j.Section = 21
	j.IfContentSHA256 = o.ContentSHA256
	one := navigate(j)
	if !o.OK || !one.OK || !full.OK || o.Text != "" || len(o.Outline) != 30 || !strings.Contains(one.Text, "Fact 21.") || strings.Contains(one.Text, "Fact 22.") || !strings.Contains(full.Text, one.Text) {
		t.Fatal(o, one)
	}
	a, _ := json.Marshal(o)
	b, _ := json.Marshal(one)
	c, _ := json.Marshal(full)
	if strings.Contains(string(a)+string(b), "secret") || len(a)+len(b) >= len(c) {
		t.Fatal("unexpected output")
	}
	t.Logf("JSON bytes: full=%d outline=%d section=%d", len(c), len(a), len(b))
}
