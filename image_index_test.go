package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOptInImageIndex(t *testing.T) {
	var hits atomic.Int32
	src := `<main><article>Reading text.<figure><img alt="例子" src="https://example.org/a.png?secret#frag"> <figcaption>第一张<span hidden>private</span></figcaption></figure><img src="data:,x"><img src="https://user@example.org/a"><img src="http://127.0.0.1/a"><div hidden><img src="https://example.org/h"></div></article></main>`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(src))
	}))
	defer s.Close()
	j := localJob(s.URL)
	j.Format = "json"
	a := navigate(j)
	j.ImageIndex = true
	b := navigate(j)
	if !a.OK || !b.OK || len(a.Images) != 0 || a.Text != b.Text || len(b.Images) != 1 || b.Requests != 1 || hits.Load() != 2 {
		t.Fatalf("%+v %+v", a, b)
	}
	x := b.Images[0]
	if x.DisplayURL != "https://example.org/a.png" || x.Alt != "例子" || !x.Redacted || x.Context != "第一张" {
		t.Fatal(x)
	}
	raw, _ := json.Marshal(b.Images)
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "private") {
		t.Fatal("metadata")
	}
	j.Expect = "not present"
	if r := navigate(j); r.OK || len(r.Images) != 0 {
		t.Fatal("failed response exposed index")
	}
	p := auditPage(t, "<article>Text"+strings.Repeat(`<img alt="n" src="https://example.org/a.jpg">`, 21)+"</article>")
	p.ImageIndex = true
	if err := p.extract(); err != nil || len(p.Images) != 20 || len(p.Signals) == 0 || p.Signals[0] != "image_limit" {
		t.Fatal(err, len(p.Images), p.Signals)
	}
}
