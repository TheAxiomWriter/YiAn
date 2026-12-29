package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func localJob(url string) job {
	return job{URL: url, Mode: "static", Local: true, Timeout: 3 * time.Second, JSBudget: time.Second, Bytes: 1 << 20}
}

func TestNavigationRedirectPolicy(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		io.WriteString(w, "destination")
	}))
	defer other.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/target", 302)
		case "/target":
			io.WriteString(w, "target")
		default:
			http.Redirect(w, r, other.URL, 307)
		}
	}))
	defer s.Close()
	j := localJob(s.URL)
	j.Mode = "js"
	if r := navigate(j); r.OK || r.Requests != 1 || r.Redirects != 0 || r.Scripts != 0 || hits.Load() != 0 || r.Detail != "cross-origin redirect refused" {
		t.Fatalf("JS navigation %+v", r)
	}
	j.Mode = "static"
	if r := navigate(j); !r.OK || r.Redirects != 1 || hits.Load() != 1 {
		t.Fatalf("static %+v", r)
	}
	j.URL = s.URL + "/start"
	j.Mode = "js"
	if r := navigate(j); !r.OK || r.Redirects != 1 || r.Text != "target" {
		t.Fatalf("same origin %+v", r)
	}
	j.NoRedirect = true
	if r := navigate(j); r.OK || r.Requests != 1 || r.Redirects != 0 || r.Detail != "redirect refused" {
		t.Fatalf("retry %+v", r)
	}
}

func TestAdditionalAddressPolicy(t *testing.T) {
	for _, host := range []string{"home.arpa", "home.arpa.", "x.home.arpa", "[fec0::1]", "[64:ff9b:1::1]", "[100::1]", "[2001:2::1]", "[2001:10::1]", "[2001:20::1]", "[::ffff:0:1:1]", "192.88.99.1", "168.63.129.16"} {
		u, err := url.Parse("https://" + host)
		if err != nil || publicProxyTarget(u) {
			t.Errorf("host %s: %v", host, err)
		}
	}
}

func TestCheckedFallback(t *testing.T) {
	// No real dialing or DNS. Only numeric, previously checked addresses
	// may be passed to the dialer, even when one family stalls.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ips := []netip.Addr{netip.MustParseAddr("::1"), netip.MustParseAddr("2606:4700:4700::1111"), netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("1.1.1.1")}
	stopped := make(chan struct{})
	won, peer := net.Pipe()
	defer peer.Close()
	defer won.Close()
	dial := func(ctx context.Context, n, a string) (net.Conn, error) {
		switch a {
		case "[2606:4700:4700::1111]:443":
			<-ctx.Done()
			close(stopped)
			return nil, ctx.Err()
		case "1.1.1.1:443":
			return won, nil
		default:
			t.Errorf("unexpected address %s", a)
			return nil, errors.New("unexpected address")
		}
	}
	got, e := dialChecked(ctx, "tcp", "443", ips, false, dial, time.Millisecond*5)
	if got != won || e != nil {
		t.Fatal(e)
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Error("losing dial not cancelled")
	}
	if _, e = dialChecked(ctx, "tcp", "443", ips[:1], false, dial, time.Millisecond); e == nil {
		t.Error("accepted loopback")
	}
}

func TestMediaAndText(t *testing.T) {
	for _, kind := range []string{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "application/notjson", "application/pdf"} {
		if textMediaType(kind) {
			t.Errorf("accepted %s", kind)
		}
	}
	for _, kind := range []string{"application/ld+json", "application/atom+xml", "application/json", "text/html", "application/javascript"} {
		if !textMediaType(kind) {
			t.Errorf("rejected %s", kind)
		}
	}
	for _, tc := range []struct{ input, ct, want string }{
		{"测试中文\xff后面还是中文", "text/html", "测试中文�后面还是中文"},
		{"\xd6\xd0\xce\xc4", "text/html; charset=gbk", "中文"},
		{"caf\xe9", "text/plain; charset=windows-1252", "café"},
		{"测试中文\xff后面还是中文", "text/html; charset=UTF-8", "测试中文�后面还是中文"},
	} {
		got, err := decodeText([]byte(tc.input), tc.ct, 200)
		if err != nil || string(got) != tc.want {
			t.Errorf("got %q, err %v", got, err)
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil
		io.WriteString(w, "PK\x03\x04example")
	}))
	defer s.Close()
	if r := navigate(localJob(s.URL)); r.OK || !strings.Contains(r.Detail, "unsupported content type") {
		t.Fatalf("%+v", r)
	}
}

func TestConservativeCSP(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Add("Content-Security-Policy", "frame-ancestors 'none'; img-src 'self'")
		switch r.URL.Path {
		case "/second":
			w.Header().Add("Content-Security-Policy", "script-src 'none'")
		case "/meta":
			io.WriteString(w, "<meta http-equiv=Content-Security-Policy content=\"default-src 'none'\">")
		case "/mixed":
			w.Header().Set("Content-Security-Policy", "font-src 'none', script-src 'self'")
		case "/unknown":
			w.Header().Set("Content-Security-Policy", "unknown-rule 'none'")
		}
		io.WriteString(w, "<main>page</main><script>document.title='checked'</script>")
	}))
	defer s.Close()
	for _, path := range []string{"/", "/second", "/meta", "/mixed", "/unknown"} {
		j := localJob(s.URL + path)
		j.Mode = "js"
		r := navigate(j)
		if path == "/" && (!r.OK || r.Title != "checked") || path != "/" && (r.OK || r.Scripts != 0 || r.Error != "javascript") {
			t.Fatalf("%s %+v", path, r)
		}
	}
}
