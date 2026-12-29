package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestAuditMainList(t *testing.T) {
	p := auditPage(t, `<div class=feed><ul>`+strings.Repeat(`<li><a href="/news">Headline Article Entry Number</a></li>`, 40)+`</ul></div><div class=legal>`+strings.Repeat("Copyright ", 32)+`</div>`)
	if err := p.extract(); err != nil {
		t.Fatal(err)
	}
	if strings.Count(p.Text, "Headline") != 40 {
		t.Fatalf("lost list: %q", p.Text)
	}
}

func TestAuditTextLimit(t *testing.T) {
	for _, tc := range []struct {
		src       string
		size      int
		truncated bool
	}{
		{"A" + strings.Repeat("中", maxText/3), maxText - 2, true},
		{strings.Repeat("a", maxText), maxText, false},
		{strings.Repeat("a", maxText) + "<p>extra</p>", maxText, true},
		{strings.Repeat("a", maxText-1) + "<p>extra</p>", maxText - 1, true},
	} {
		p := auditPage(t, "<main>"+tc.src+"</main>")
		if err := p.extract(); err != nil {
			t.Fatal(err)
		}
		truncated := len(p.Signals) == 1 && p.Signals[0] == "text_truncated"
		if !utf8.ValidString(p.Text) || len(p.Text) != tc.size || truncated != tc.truncated {
			t.Fatalf("size %d, warnings %v", len(p.Text), p.Signals)
		}
	}
}

func TestAuditScriptlessLongPage(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte("<main>A" + strings.Repeat("中", maxText/3) + "</main>"))
	}))
	defer s.Close()
	r := navigate(job{URL: s.URL, Mode: "js", Local: true, Bytes: 1 << 20, Timeout: 5 * time.Second, JSBudget: time.Second})
	if !r.OK || r.Scripts != 0 || len(r.Signals) != 1 || r.Signals[0] != "text_truncated" {
		t.Fatalf("ok=%v error=%q detail=%q scripts=%d warnings=%v", r.OK, r.Error, r.Detail, r.Scripts, r.Signals)
	}
}

func TestAuditMarkdown(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`<ul><li><p>first</p><p>next</p></li><li>last</li></ul>`, "- first\n\n  next\n\n- last"},
		{`<blockquote><p>one</p><p>two</p></blockquote>`, "> one\n>\n> two"},
		{`<blockquote><ul><li><p>one</p></li><li>two</li></ul></blockquote>`, "> - one\n>\n> - two"},
		{`<a href="/card"><h2>title</h2><p>body</p><p hidden>secret</p></a>`, "[title body](<https://example.invalid/card>)"},
		{`<a href="/?x=1&gt;)[other](https://other.invalid">link</a>`, "[link](<https://example.invalid/?x=1%3E)[other](https://other.invalid>)"},
		{`Hello <strong>world </strong>again<em></em>`, "Hello **world** again"},
		{"Inline <code>a ` b</code> code", "Inline ``a ` b`` code"},
	} {
		p := auditPage(t, "<main>"+tc.src+"</main>")
		p.Format = "md"
		if err := p.extract(); err != nil {
			t.Fatal(err)
		}
		if p.Text != tc.want {
			t.Errorf("got %q, want %q", p.Text, tc.want)
		}
	}
}
