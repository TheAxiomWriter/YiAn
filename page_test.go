package main

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStatic(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "ok", Value: "1", Path: "/"})
			http.Redirect(w, r, "/read", 302)
			return
		}
		if _, err := r.Cookie("ok"); err != nil {
			http.Error(w, "no cookie", 403)
			return
		}
		w.Write([]byte(`<html><title>易安</title><nav>NOISE</nav><main><h1>书房</h1><p>你好，<a href="/more">读者</a>。</p><p hidden>HIDE</p><script>throw Error("oops")</script></main>`))
	}))
	defer s.Close()
	j, _ := cookiejar.New(nil)
	p := page{job: job{Local: true, Format: "md", Bytes: 1 << 20, Links: true}, ctx: context.Background(), result: &result{}}
	p.setup(j)
	defer p.client.CloseIdleConnections()
	u, _ := parseURL(s.URL)
	if err := p.load(u, "", false, false); err != nil {
		t.Fatal(err)
	}
	if err := p.extract(); err != nil {
		t.Fatal(err)
	}
	if p.Status != 200 || p.Requests != 2 || p.Title != "易安" || len(p.result.Links) != 1 || !strings.Contains(p.Text, "# 书房") || !strings.Contains(p.Text, "[读者](<"+s.URL+"/more>)") || strings.Contains(p.Text, "NOISE") || strings.Contains(p.Text, "HIDE") {
		t.Fatal(p.Text)
	}
}
