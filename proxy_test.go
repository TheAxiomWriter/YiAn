package main

import (
	"net/url"
	"testing"
)

func TestProxyEnvironment(t *testing.T) {
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy", "REQUEST_METHOD"} {
		t.Setenv(k, "")
	}
	t.Setenv("HTTPS_PROXY", "http://cloud-proxy.internal:8443")
	t.Setenv("http_proxy", "https://user:p%40ss%3Aword@10.3.4.5:4567/")
	t.Setenv("NO_PROXY", "demo.test,.skip.test,10.0.0.0/8")
	c := systemProxy()
	if proxyState(c.HTTPSProxy) != "configured" || proxyState(c.HTTPProxy) != "basic" {
		t.Fatal("proxy settings not read")
	}
	httpURL, e := parseProxy(c.HTTPProxy)
	if e != nil {
		t.Fatal(e)
	}
	if pw, _ := httpURL.User.Password(); pw != "p@ss:word" {
		t.Fatal("incorrect password decoding")
	}
	for _, item := range []struct {
		raw    string
		expect bool
	}{
		{"https://example.com/", true}, {"https://demo.test/", false}, {"http://cdn.skip.test/", false},
		{"http://10.1.2.3/", false}, {"http://example.com/", true},
	} {
		u, _ := url.Parse(item.raw)
		proxy, err := c.ProxyFunc()(u)
		if err != nil || (proxy != nil) != item.expect {
			t.Errorf("wrong proxy selection for %s", item.raw)
		}
	}
	t.Setenv("https_proxy", "http://lower.test:8999")
	if systemProxy().HTTPSProxy != "http://lower.test:8999" {
		t.Fatal("lowercase priority lost")
	}
}
func TestProxyEndpoint(t *testing.T) {
	for _, s := range []string{"proxy-gw.local:3128", "http://proxy:3128/", "https://user:pa%23ss@proxy.example.net", "http://[::1]:8888", "http://name:p%25@172.16.0.4:7890"} {
		if u, err := parseProxy(s); err != nil || u == nil {
			t.Error("rejected valid proxy configuration")
		}
	}
	for _, s := range []string{"http://", "  ", "http://a:0", "https://proxy:100000", "http://p/q", "ftp://host", "http://a%0d:x@proxy", "http://u:p%ZZ@host", "http://proxy?secret", "http://user:pa#ss@proxy", "http://user:pass@host:"} {
		if _, err := parseProxy(s); err != invalidProxy {
			t.Error("failed to reject malformed proxy")
		}
	}
}
func TestProxyTargets(t *testing.T) {
	for _, host := range []string{"localhost", "localhost.", "localhost.local", "foo.localhost", "foo.internal", "metadata.google.internal", "127.0.0.1", "[::1]", "10.1.2.3", "169.254.169.254", "127.1", "0177.0.0.1", "2130706433", "[::ffff:127.0.0.1]", "[fd00::1]"} {
		u, _ := url.Parse("https://" + host + "/")
		if publicProxyTarget(u) {
			t.Errorf("reserved destination %s", host)
		}
	}
	for _, host := range []string{"example.com", "www.example.org", "1.1.1.1", "测试.example"} {
		u, _ := url.Parse("https://" + host + "/")
		if !publicProxyTarget(u) {
			t.Errorf("public destination %s", host)
		}
	}
}
