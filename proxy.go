package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/http/httpproxy"
	"golang.org/x/net/idna"
)

// Only these settings are transferred to the single-page worker via its private
// input pipe. They must never be marshalled into a result or a diagnostic.
type proxySettings = httpproxy.Config

func systemProxy() proxySettings { return *httpproxy.FromEnvironment() }

type proxyFailure struct{ code, message string }

func (e *proxyFailure) Error() string { return e.message }

var (
	invalidProxy = &proxyFailure{"proxy_config", "invalid system proxy URL; use http:// or https:// with URL-encoded credentials"}
	missingProxy = &proxyFailure{"proxy_required", "no proxy selected for this URL; check system proxy variables and NO_PROXY"}
	proxyAuth    = &proxyFailure{"proxy_auth", "proxy authentication failed (HTTP 407)"}
	targetDenied = &proxyFailure{"proxy_target", "only public web targets may use a proxy"}
)

// Parse strictly. In particular a malformed userinfo must not be mistaken for
// a host or cause a silent fallback to a direct connection.
func parseProxy(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 16384 || strings.ContainsAny(raw, "\r\n\t\\?#") {
		return nil, invalidProxy
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.Opaque != "" || (u.Scheme != "http" && u.Scheme != "https") ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") || strings.HasSuffix(u.Host, ":") || strings.Contains(u.Host, "%") {
		return nil, invalidProxy
	}
	if port := u.Port(); port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return nil, invalidProxy
		}
	}
	if u.User != nil {
		name := u.User.Username()
		password, _ := u.User.Password()
		if strings.Contains(name, ":") || strings.IndexFunc(name+password, unicode.IsControl) >= 0 {
			return nil, invalidProxy
		}
	}
	u.Path = ""
	return u, nil
}

func proxyState(raw string) string {
	u, e := parseProxy(raw)
	switch {
	case e != nil:
		return "invalid"
	case u == nil:
		return "unset"
	case u.User != nil:
		return "basic"
	default:
		return "configured"
	}
}
func (j job) proxySummary() map[string]any {
	if j.Local {
		return map[string]any{"mode": "local"}
	}
	if j.Proxy != "" {
		return map[string]any{"mode": "explicit", "required": true}
	}
	return map[string]any{"mode": "environment", "http": proxyState(j.EnvProxy.HTTPProxy),
		"https": proxyState(j.EnvProxy.HTTPSProxy), "no_proxy_set": j.EnvProxy.NoProxy != "", "required": j.RequireProxy}
}

// The proxy resolves public names. Do not look up the website locally: a
// proxy-only network may offer no local DNS or return synthetic addresses.
// Literal addresses still pass the same reserved-address policy as direct I/O.
func publicProxyTarget(u *url.URL) bool {
	if u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if ip, e := netip.ParseAddr(host); e == nil {
		return allowed(ip, false)
	}
	host, e := idna.Lookup.ToASCII(host)
	if e != nil {
		return false
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if ip, e := netip.ParseAddr(host); e == nil {
		return allowed(ip, false)
	}
	if !strings.Contains(host, ".") || host == "home.arpa" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".home.arpa") {
		return false
	}
	// Reject abbreviated or noncanonical all-numeric host representations.
	for _, part := range strings.Split(host, ".") {
		if part == "" {
			return false
		}
		if _, e := strconv.ParseUint(part, 10, 64); e != nil {
			if _, e = strconv.ParseUint(part, 0, 64); e != nil {
				return true
			}
		}
	}
	return false
}

type routes struct {
	direct                *http.Transport
	httpProxy, httpsProxy *http.Transport
	httpErr, httpsErr     error
	applies               func(*url.URL) (*url.URL, error)
	explicit, required    bool
	result                *result
}

func proxyTransport(raw string, life *lifetime) (*http.Transport, error) {
	endpoint, e := parseProxy(raw)
	if e != nil || endpoint == nil {
		return nil, e
	}
	tr := transport(false)
	// Dedicated transport, pinned to the configured proxy. Its dialer can
	// reach an intranet proxy but is never reused for direct destinations.
	tr.Proxy = http.ProxyURL(endpoint)
	tr.DialContext = (&net.Dialer{Timeout: 5 * time.Second}).DialContext
	life.guardTransport(tr)
	tr.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, r *http.Response) error {
		if r.StatusCode == http.StatusProxyAuthRequired {
			return proxyAuth
		}
		if r.StatusCode != http.StatusOK {
			return &proxyFailure{"proxy_connect", fmt.Sprintf("proxy refused CONNECT (HTTP %d)", r.StatusCode)}
		}
		return nil
	}
	return tr, nil
}
func (p *page) network() http.RoundTripper {
	plain := transport(p.Local)
	p.life.guardTransport(plain)
	cfg := p.EnvProxy
	if p.Local || (p.Proxy == "" && !p.RequireProxy && cfg.HTTPProxy == "" && cfg.HTTPSProxy == "") {
		return plain
	}
	rt := &routes{direct: plain, required: p.RequireProxy, explicit: p.Proxy != "", result: p.result}
	if rt.explicit {
		rt.httpsProxy, rt.httpsErr = proxyTransport(p.Proxy, p.life)
		return rt
	}
	rt.httpProxy, rt.httpErr = proxyTransport(cfg.HTTPProxy, p.life)
	rt.httpsProxy, rt.httpsErr = proxyTransport(cfg.HTTPSProxy, p.life)
	// Use x/net for NO_PROXY and CGI matching only. Credentials never enter
	// that parser. Errors on the selected scheme are handled explicitly.
	match := httpproxy.Config{NoProxy: cfg.NoProxy, CGI: cfg.CGI}
	if cfg.HTTPProxy != "" {
		match.HTTPProxy = "http://proxy.invalid"
	}
	if cfg.HTTPSProxy != "" {
		match.HTTPSProxy = "http://proxy.invalid"
	}
	rt.applies = match.ProxyFunc()
	return rt
}

func (r *routes) RoundTrip(req *http.Request) (*http.Response, error) {
	if !r.explicit {
		match, e := r.applies(req.URL)
		if e != nil {
			return nil, &proxyFailure{"proxy_config", "HTTP proxy refused in CGI environment"}
		}
		if match == nil {
			if r.required {
				return nil, missingProxy
			}
			return r.direct.RoundTrip(req)
		}
	} else if req.URL.Scheme != "https" {
		return nil, targetDenied
	}
	if !publicProxyTarget(req.URL) {
		return nil, targetDenied
	}
	tr, err := r.httpsProxy, r.httpsErr
	if req.URL.Scheme == "http" {
		tr, err = r.httpProxy, r.httpErr
	}
	if err != nil {
		return nil, err
	}
	if tr == nil {
		return nil, missingProxy
	}
	r.result.Proxied++
	response, e := tr.RoundTrip(req)
	if e != nil {
		var pe *proxyFailure
		var cert *tls.CertificateVerificationError
		switch {
		case errors.As(e, &pe):
			return nil, pe
		case req.Context().Err() != nil:
			return nil, req.Context().Err()
		case errors.As(e, &cert):
			return nil, &proxyFailure{"proxy_tls", "TLS certificate validation failed on proxy route"}
		default:
			return nil, &proxyFailure{"proxy_connect", "request through proxy failed; check proxy address, network and TLS"}
		}
	}
	if response.StatusCode == http.StatusProxyAuthRequired {
		response.Body.Close()
		return nil, proxyAuth
	}
	return response, nil
}

func (r *routes) CloseIdleConnections() {
	for _, tr := range []*http.Transport{r.direct, r.httpProxy, r.httpsProxy} {
		if tr != nil {
			tr.CloseIdleConnections()
		}
	}
}
