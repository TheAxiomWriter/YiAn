package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const version = "0.2.2-rc.2"
const maxText = 384 << 10
const maxNodes = 45000
const maxDepth = 180
const ua = "YiAn/" + version + " (headless text reader)"

type job struct {
	EnvProxy                                                  proxySettings
	RequireProxy                                              bool
	NoRedirect                                                bool
	WantOutline                                               bool
	ReportCoverage                                            bool
	ImageIndex                                                bool
	ReducedMotion                                             bool
	Section                                                   int
	IfContentSHA256                                           string
	Proxy                                                     string
	CPU                                                       int
	URL, Mode, Format, Select, Expect, Click, Session, Submit string
	Local, Links, Interactive                                 bool
	Fields                                                    map[string]string
	Timeout, JSBudget, Wait                                   time.Duration
	MiB, Bytes                                                int
}

type result struct {
	Images           []imageRef    `json:"images,omitempty"`
	ImagesOmitted    int           `json:"images_omitted,omitempty"`
	Coverage         string        `json:"coverage,omitempty"`
	StructuredData   []string      `json:"structured_data,omitempty"`
	Redirects        int           `json:"redirects"`
	Proxied          int           `json:"proxied_requests,omitempty"`
	OK               bool          `json:"ok"`
	URL              string        `json:"url"`
	Final            string        `json:"final_url,omitempty"`
	Status           int           `json:"status,omitempty"`
	Mode             string        `json:"mode"`
	Title            string        `json:"title,omitempty"`
	Text             string        `json:"text,omitempty"`
	Outline          []outlineItem `json:"outline,omitempty"`
	OutlineTruncated bool          `json:"outline_truncated,omitempty"`
	ContentSHA256    string        `json:"content_sha256,omitempty"`
	Links            []link        `json:"links,omitempty"`
	Forms            []formInfo    `json:"forms,omitempty"`
	Signals          []string      `json:"warnings,omitempty"`
	Error            string        `json:"error,omitempty"`
	Detail           string        `json:"detail,omitempty"`
	Requests         int           `json:"requests"`
	Bytes            int           `json:"bytes"`
	Scripts          int           `json:"scripts,omitempty"`
	PageMS           float64       `json:"page_ms"`
	WallMS           float64       `json:"wall_ms"`
	RSS              int64         `json:"worker_peak_kib"`
}
type link struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

func (r *result) warn(s string) {
	for _, x := range r.Signals {
		if x == s {
			return
		}
	}
	if len(r.Signals) < 12 {
		r.Signals = append(r.Signals, s)
	}
}
func (r *result) hasBodyWarnings() bool {
	for _, warning := range r.Signals {
		switch warning {
		case tableStructureIncomplete, imageRefsLimited, imageRefsOmitted:
			// These warnings concern table formatting or the optional image
			// index. They do not imply omitted text in the chosen article.
		default:
			return true
		}
	}
	return false
}

func (r *result) fail(code string, err error) {
	var failure *proxyFailure
	if errors.As(err, &failure) {
		code = failure.code
		err = failure
	}
	r.OK = false
	r.Images = nil
	r.ImagesOmitted = 0
	if r.Coverage != "" {
		r.Coverage = "incomplete"
	}
	r.Error = code
	if err != nil {
		r.Detail = cut(clean(err.Error()), 300)
	}
}

type page struct {
	life *lifetime
	job
	*result
	ctx           context.Context
	client        *http.Client
	base, current *url.URL
	root          *html.Node
	csp           bool
	redirects     int
}
type response struct {
	contentType string
	redirects   int
	data        []byte
	u           *url.URL
	kind        string
	status      int
	csp         bool
}

func parseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 8192 || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.Contains(u.Host, "%") || strings.ContainsAny(raw, "\r\n\t\\") {
		return nil, errors.New("expected http(s) URL without userinfo")
	}
	return u, nil
}
func origin(u *url.URL) string {
	port := u.Port()
	if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		port = ""
	}
	host := strings.ToLower(u.Hostname())
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host
}
func resolve(u *url.URL, href string) (*url.URL, error) {
	v, err := u.Parse(strings.TrimSpace(href))
	if err != nil {
		return nil, errors.New("invalid link")
	}
	return parseURL(v.String())
}

// Resolve once at dial time. Connect only to a checked numeric address.
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("::/96"), netip.MustParsePrefix("168.63.129.16/32"),
	netip.MustParsePrefix("fec0::/10"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"), netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("2001:10::/28"), netip.MustParsePrefix("2001:20::/28"),
	netip.MustParsePrefix("::ffff:0:0:0/96"), netip.MustParsePrefix("192.88.99.0/24"),
}

func allowed(ip netip.Addr, local bool) bool {
	ip = ip.Unmap()
	if local {
		return ip.IsLoopback()
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() {
		return false
	}
	for _, p := range special {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
func transport(local bool) *http.Transport {
	dial := &net.Dialer{Timeout: 5 * time.Second}
	return &http.Transport{
		MaxResponseHeaderBytes: 64 << 10, MaxConnsPerHost: 2, MaxIdleConns: 2,
		IdleConnTimeout: 4 * time.Second, TLSHandshakeTimeout: 6 * time.Second, ForceAttemptHTTP2: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if local && host != "127.0.0.1" && host != "::1" && host != "localhost" {
				return nil, errors.New("local mode only accepts loopback hosts")
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			return dialChecked(ctx, network, port, ips, local, dial.DialContext, 300*time.Millisecond)
		},
	}
}
func (p *page) setup(jar http.CookieJar) {
	p.client = &http.Client{Transport: p.network(), Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func limited(r io.Reader, n int) ([]byte, error) {
	if n <= 0 {
		return nil, errors.New("byte budget exhausted")
	}
	b, err := io.ReadAll(io.LimitReader(r, int64(n+1)))
	if err != nil {
		return nil, err
	}
	if len(b) > n {
		return nil, errors.New("response exceeds byte budget")
	}
	return b, nil
}

// Every redirect and subresource spends the same per-job request and byte budget.
func (p *page) request(ctx context.Context, u *url.URL, post string, isPost, same bool) (response, error) {
	return p.requestWithAccept(ctx, u, post, isPost, same, "")
}

func (p *page) requestWithAccept(ctx context.Context, u *url.URL, post string, isPost, same bool, accept string) (response, error) {
	var out response
	if accept == "" {
		accept = "text/html,application/xhtml+xml,application/json,text/plain,*/*;q=0.5"
	}
	if len(accept) > 1024 || strings.ContainsAny(accept, "\r\n\x00") {
		return out, errors.New("invalid Accept header")
	}
	for {
		if p.result.Requests >= 24 {
			return out, errors.New("request budget exhausted")
		}
		if same && origin(u) != origin(p.current) {
			return out, errors.New("cross-origin request refused")
		}
		method := "GET"
		var body io.Reader
		if isPost {
			method = "POST"
			body = strings.NewReader(post)
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
		if err != nil {
			return out, errors.New("bad HTTP request")
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept", accept)
		if isPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", origin(p.current))
		}
		if err := p.life.requestPermit(ctx, p.result.Requests+1); err != nil {
			return out, err
		}
		if ctx.Err() != nil || !p.life.admit(func() { p.result.Requests++ }) {
			return out, context.Canceled
		}
		res, err := p.client.Do(req)
		if err != nil {
			var ue *url.Error
			if errors.As(err, &ue) {
				err = ue.Err
			}
			return out, err
		}
		status := res.StatusCode
		if (status == 301 || status == 302 || status == 303 || status == 307 || status == 308) && res.Header.Get("Location") != "" {
			res.Body.Close()
			if p.NoRedirect {
				return out, errors.New("redirect refused")
			}
			p.redirects++
			if p.redirects > 8 {
				return out, errors.New("redirect limit exceeded")
			}
			next, err := resolve(u, res.Header.Get("Location"))
			if err != nil {
				return out, err
			}
			if u.Scheme == "https" && next.Scheme != "https" {
				return out, errors.New("HTTPS downgrade refused")
			}
			if (p.job.Mode == "js" || p.Session != "" || p.Submit != "" || p.Interactive) && origin(u) != origin(next) {
				return out, errors.New("cross-origin redirect refused")
			}
			if status == 301 || status == 302 || status == 303 {
				isPost = false
				post = ""
			}
			out.redirects++
			u = next
			continue
		}
		defer res.Body.Close()
		out.u = u
		out.status = status
		for _, policy := range res.Header.Values("Content-Security-Policy") {
			out.csp = out.csp || restrictiveCSP(policy)
		}
		ct := res.Header.Get("Content-Type")
		out.contentType = ct
		out.kind, _, _ = mime.ParseMediaType(ct)
		if ct == "" {
			out.kind = "text/plain"
		}
		if !textMediaType(out.kind) {
			return out, errors.New("unsupported content type: " + out.kind)
		}
		rem := p.job.Bytes - p.result.Bytes
		buf, err := limited(res.Body, rem)
		if err != nil {
			return out, err
		}
		if ct == "" && !strings.HasPrefix(http.DetectContentType(buf), "text/") {
			return out, errors.New("unsupported content type: binary")
		}
		wireSize := len(buf)
		buf, err = decodeText(buf, ct, rem)
		if err != nil {
			return out, err
		}
		out.data = buf
		p.result.Bytes += max(wireSize, len(buf))
		return out, nil
	}
}
func textMediaType(kind string) bool {
	return kind != "" && (strings.HasPrefix(kind, "text/") || kind == "application/json" ||
		kind == "application/xml" || strings.HasSuffix(kind, "+xml") ||
		strings.HasSuffix(kind, "+json") || javascriptMIME(kind))
}

// Only exempt policies entirely about resources YiAn never loads. Multiple
// headers, comma-separated policies, meta tags and unknown directives fail closed.
func restrictiveCSP(header string) bool {
	for _, part := range strings.FieldsFunc(header, func(r rune) bool { return r == ',' || r == ';' }) {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		switch strings.ToLower(f[0]) {
		case "frame-ancestors", "img-src", "font-src", "media-src":
		default:
			return true
		}
	}
	return false
}

func decodeText(buf []byte, ct string, limit int) ([]byte, error) {
	valid := utf8.Valid(buf)
	if valid && !strings.Contains(strings.ToLower(ct), "charset") {
		return buf, nil
	}
	_, name, certain := charset.DetermineEncoding(buf, ct)
	if name == "utf-8" && valid {
		return buf, nil
	}
	// Preserve declared encodings. Only repair sparse errors when sniffing
	// would otherwise turn a mostly UTF-8 document into Windows-1252.
	if !valid && !certain && name == "windows-1252" &&
		!bytes.Contains(bytes.ToLower(buf[:min(1024, len(buf))]), []byte("charset")) {
		bad, multi := 0, 0
		for rest := buf; len(rest) > 0 && bad <= 8; {
			r, size := utf8.DecodeRune(rest)
			if size > 1 {
				multi++
			} else if r == utf8.RuneError {
				bad++
			}
			rest = rest[size:]
		}
		if bad <= 8 && multi >= bad*6 {
			name = "utf-8"
		}
	}
	if name == "utf-8" {
		fixed := bytes.ToValidUTF8(buf, []byte("\uFFFD"))
		if len(fixed) > limit {
			return nil, errors.New("response exceeds byte budget")
		}
		return fixed, nil
	}
	rd, err := charset.NewReader(bytes.NewReader(buf), ct)
	if err != nil {
		return nil, err
	}
	return limited(rd, limit)
}

func (p *page) load(u *url.URL, body string, post, same bool) error {
	res, err := p.request(p.ctx, u, body, post, same)
	p.Redirects += res.redirects
	if res.u != nil {
		p.Status = res.status
		p.Final = res.u.String()
	}
	if err != nil {
		return err
	}
	p.current = res.u
	p.base = res.u
	p.csp = res.csp
	p.root = nil
	p.Title = ""
	p.Text = ""
	p.result.Links = nil
	p.Forms = nil
	if res.kind == "text/html" || res.kind == "application/xhtml+xml" {
		root, err := html.Parse(bytes.NewReader(res.data))
		if err != nil {
			return err
		}
		p.root = root
		if !boundedTree(root) {
			return fmt.Errorf("DOM exceeds %d nodes or depth %d", maxNodes, maxDepth)
		}
		if n := first(root, "base[href]"); n != nil {
			if b, err := resolve(res.u, attr(n, "href")); err == nil {
				p.base = b
			}
		}
		for _, meta := range query(root, "meta[http-equiv]") {
			if strings.EqualFold(attr(meta, "http-equiv"), "content-security-policy") {
				p.csp = p.csp || restrictiveCSP(attr(meta, "content"))
			}
		}
	} else {
		p.root = &html.Node{Type: html.DocumentNode}
		pre := element("pre")
		pre.AppendChild(textNode(string(res.data)))
		p.root.AppendChild(pre)
	}
	p.Title = cut(plain(first(p.root, "title")), 400)
	return nil
}
