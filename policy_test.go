package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func TestAddressPolicy(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "::1", "10.1.2.3", "192.168.1.2", "100.64.1.2", "::ffff:127.0.0.1", "169.254.169.254", "fd00::1", "fe80::1", "198.18.0.1", "0.0.0.0", "255.255.255.255"} {
		if allowed(netip.MustParseAddr(s), false) {
			t.Errorf("permitted %s", s)
		}
	}
	if !allowed(netip.MustParseAddr("127.0.0.1"), true) || allowed(netip.MustParseAddr("1.1.1.1"), true) {
		t.Error("loopback policy")
	}
	for _, raw := range []string{"ftp://host/", "https://user:secret@example.org", "file:///etc/hosts", "data:,foo", "http://", "http://example.com/\r\n"} {
		if _, err := parseURL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	u, _ := url.Parse("https://Example.com:443/a")
	if origin(u) != "https://example.com" {
		t.Error(origin(u))
	}
}
func TestSessionBindingAndLock(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0700)
	t.Setenv("YIAN_STATE_DIR", dir)
	u, _ := url.Parse("https://example.org/account/room")
	wrong, _ := url.Parse("https://other.example.org/account/room")
	j, e := startSession("unit", u)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := startSession("unit", u); e == nil {
		t.Fatal("concurrent access")
	}
	j.SetCookies(u, []*http.Cookie{{Name: "theme", Value: "paper", HttpOnly: true, Secure: true}})
	if len(j.Cookies(wrong)) != 0 {
		t.Fatal("cross origin")
	}
	if e := j.finish(); e != nil {
		t.Fatal(e)
	}
	if _, e := startSession("unit", wrong); e == nil {
		t.Fatal("unbound")
	}
	outside, _ := url.Parse("https://example.org/news")
	j, e = startSession("unit", outside)
	if e != nil {
		t.Fatal(e)
	}
	defer j.finish()
	if len(j.Cookies(outside)) != 0 || len(j.Cookies(u)) != 1 {
		t.Error("path default changed")
	}
	if _, e = startSession("../other", u); e == nil {
		t.Fatal("invalid session name allowed")
	}
}
func TestFormGuard(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<form><input type=hidden name=x value=token><input name=q type=password></form>`))
	f := first(doc, "form")
	for _, v := range []map[string]string{{"x": "changed"}, {"absent": "value"}} {
		if _, e := formValues(f, v, true); e == nil {
			t.Fatal("invalid override")
		}
	}
	if _, e := formValues(f, map[string]string{"q": "secret"}, false); e == nil {
		t.Fatal("password over GET")
	}
}
func TestDynamicInterfaces(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<title>test</title><main><button id="open" onclick="document.getElementById('area').textContent='shown'">open</button><div id=area></div></main><script>
        const el=document.querySelector('main');
        let f=document.createDocumentFragment();
        const x=document.createElement('p');x.classList.add('first');x.append('01');f.appendChild(x);
        el.appendChild(f);document.title = el.querySelector('.first').innerText;
        if (typeof process !== "undefined" || typeof require !== "undefined" || typeof document.cookie !== "undefined") throw Error("unexpected API");
        let t=setInterval(()=>{document.title+="A";clearInterval(t)},10);
        </script>`))
	})
	s := httptest.NewServer(h)
	defer s.Close()
	r := navigate(job{URL: s.URL, Mode: "js", Click: "#open", Select: "#area", Expect: "shown", Local: true, Bytes: 1 << 20, Timeout: time.Second * 3, JSBudget: time.Second, Wait: time.Second / 4})
	if !r.OK || r.Title != "01A" || r.Scripts != 1 || len(r.Signals) > 0 {
		t.Fatalf("%+v", r)
	}
}
func TestVerificationText(t *testing.T) {
	n, _ := html.Parse(strings.NewReader(`<main>请完成人机验证</main><script>throw 1</script>`))
	p := page{root: n, result: &result{Status: 200}}
	if p.challenge() != "manual_required" {
		t.Error("must stop")
	}
}
func TestLiteralDataAndBounds(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"page":"<script>throw 1</script>"}`))
	}))
	defer s.Close()
	p := page{ctx: context.Background(), result: &result{}, job: job{Local: true, Bytes: 1024}}
	p.setup(nil)
	defer p.client.CloseIdleConnections()
	u, _ := url.Parse(s.URL)
	if e := p.load(u, "", false, false); e != nil {
		t.Fatal(e)
	}
	if first(p.root, "script") != nil {
		t.Fatal("interpreted JSON as HTML")
	}
	_ = p.extract()
	if !strings.Contains(p.Text, "throw 1") {
		t.Fatal(p.Text)
	}
	if cut("五月", 4) != "五" {
		t.Fatal("broken UTF-8")
	}
	if b, e := limited(strings.NewReader("12"), 1); b != nil || e == nil {
		t.Fatal("unbounded read")
	}
}
