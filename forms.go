package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/term"
)

func (p *page) formTarget(n *html.Node) (*url.URL, string, error) {
	method := strings.ToUpper(strings.TrimSpace(attr(n, "method")))
	if method == "" {
		method = "GET"
	}
	if method != "GET" && method != "POST" {
		return nil, "", errors.New("unsupported form method")
	}
	if t := attr(n, "enctype"); t != "" && !strings.EqualFold(t, "application/x-www-form-urlencoded") {
		return nil, "", errors.New("only URL-encoded forms supported")
	}
	target := p.current
	if a := attr(n, "action"); a != "" {
		u, err := resolve(p.base, a)
		if err != nil {
			return nil, "", err
		}
		target = u
	}
	if origin(target) != origin(p.current) {
		return nil, "", errors.New("cross-origin form refused")
	}
	if !p.Local && target.Scheme != "https" {
		return nil, "", errors.New("form requires HTTPS")
	}
	if p.csp {
		return nil, "", errors.New("form blocked: CSP not implemented")
	}
	return target, method, nil
}
func formControls(form *html.Node) []*html.Node {
	var controls []*html.Node
	for _, c := range query(form, "input[name],textarea[name],select[name]") {
		if attr(c, "name") == "" || has(c, "disabled") || has(c, "form") || disabledByFieldset(c) {
			continue
		}
		switch strings.ToLower(attr(c, "type")) {
		case "file", "submit", "button", "image", "reset":
			continue
		}
		controls = append(controls, c)
	}
	return controls
}

func disabledByFieldset(c *html.Node) bool {
	for child, parent := c, c.Parent; parent != nil; child, parent = parent, parent.Parent {
		if parent.Data != "fieldset" || !has(parent, "disabled") {
			continue
		}
		// Only the first direct legend is exempt.
		for n := parent.FirstChild; n != nil; n = n.NextSibling {
			if n.Type == html.ElementNode && n.Data == "legend" {
				if n != child {
					return true
				}
				break
			}
		}
		if child.Data != "legend" {
			return true
		}
	}
	return false
}

func promptedControls(form *html.Node) []*html.Node {
	seen := map[string]bool{}
	var out []*html.Node
	for _, c := range formControls(form) {
		k := attr(c, "name")
		if strings.EqualFold(attr(c, "type"), "hidden") || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, c)
	}
	return out
}

func (p *page) describeForms() {
	p.Forms = nil
	for i, n := range query(p.root, "form") {
		if i >= 12 {
			break
		}
		f := formInfo{Index: i, Method: strings.ToUpper(attr(n, "method"))}
		if f.Method == "" {
			f.Method = "GET"
		}
		if target, _, e := p.formTarget(n); e == nil {
			f.Action = cut(origin(target)+target.EscapedPath(), 512)
		} else {
			f.Action = "unavailable"
		}
		for _, c := range promptedControls(n) {
			if len(f.Fields) >= 32 {
				break
			}
			k := attr(c, "name")
			typ := strings.ToLower(attr(c, "type"))
			if typ == "" {
				typ = c.Data
			}
			f.Fields = append(f.Fields, cut(flatten(k)+" ("+flatten(typ)+")", 120))
		}
		p.Forms = append(p.Forms, f)
	}
}
func (p *page) challenge() string {
	if p.Status == 429 {
		return "rate_limited"
	}
	if p.Status == 401 || p.Status == 403 || p.Status == 407 || p.Status == 451 {
		return "access_denied"
	}
	title := strings.ToLower(p.Title)
	for _, m := range []string{"just a moment", "verify you are human", "attention required", "human verification", "安全验证", "人机验证", "checking your browser"} {
		if strings.Contains(title, m) {
			return "manual_required"
		}
	}
	// Look at a bounded prefix of visible text, excluding scripts and styles.
	var prefix strings.Builder
	var scan func(*html.Node)
	scan = func(n *html.Node) {
		if prefix.Len() >= 2048 || hidden(n) {
			return
		}
		if n.Type == html.TextNode {
			prefix.WriteString(cut(n.Data, 2048-prefix.Len()))
		}
		for c := n.FirstChild; c != nil && prefix.Len() < 2048; c = c.NextSibling {
			scan(c)
		}
	}
	scan(p.root)
	visible := strings.ToLower(flatten(prefix.String()))
	for _, s := range []string{"verify you are human", "verify that you are human", "complete the captcha", "checking your browser", "请完成人机验证", "请输入验证码", "请完成安全验证", "拖动滑块完成验证"} {
		if strings.Contains(visible, s) {
			return "manual_required"
		}
	}
	if first(p.root, `#challenge-form,input[autocomplete="one-time-code"]`) != nil {
		return "manual_required"
	}
	// A technical article can mention CAPTCHA or embed a comment widget.
	// Only allow static reading of independent, substantial article text.
	// Never relax verification for scripts, sessions, forms or short pages.
	weakTitle := strings.Contains(title, "captcha") || strings.Contains(title, "验证码") || strings.Contains(title, "security check")
	widgets := query(p.root, `.g-recaptcha,.h-captcha,.cf-turnstile,[data-sitekey],iframe[src*="captcha"]`)
	for _, el := range widgets {
		if !inFooter(el) {
			return "manual_required"
		}
	}
	widget := len(widgets) > 0
	for _, el := range query(p.root, "input,iframe,script[src]") {
		s := strings.ToLower(attr(el, "name") + " " + attr(el, "id") + " " + attr(el, "src"))
		if strings.EqualFold(attr(el, "name"), "otp") || strings.EqualFold(attr(el, "id"), "otp") {
			return "manual_required"
		}
		for _, k := range []string{"captcha", "cf-chl", "turnstile", "challenge-platform", "one_time_code", "verification_code", "otp_code", "otp-code"} {
			if strings.Contains(s, k) {
				if (k == "captcha" || k == "turnstile") && inFooter(el) && el.Data != "input" {
					widget = true
					continue
				}
				return "manual_required"
			}
		}
	}
	if weakTitle || widget {
		if p.Status != 200 || p.job.Mode != "static" || p.Interactive || p.Submit != "" || p.Session != "" || !articleText(p.root) {
			return "manual_required"
		}
		if widget {
			p.warn("captcha_widget_present")
		}
	}
	if p.Status == 503 {
		return "service_unavailable"
	}
	return ""
}
func inFooter(el *html.Node) bool {
	for n := el.Parent; n != nil; n = n.Parent {
		if n.Data == "footer" || attr(n, "role") == "contentinfo" {
			return true
		}
	}
	return false
}

func articleText(root *html.Node) bool {
	var size int
	var visit func(*html.Node, bool)
	visit = func(n *html.Node, prose bool) {
		if noise(n) || n.Data == "form" || size >= 800 {
			return
		}
		if n.Type == html.ElementNode && (n.Data == "article" || n.Data == "main" || attr(n, "role") == "main") {
			prose = true
		}
		if prose && n.Type == html.TextNode {
			size += len(flatten(n.Data))
		}
		for c := n.FirstChild; c != nil && size < 800; c = c.NextSibling {
			visit(c, prose)
		}
	}
	visit(root, false)
	return size >= 800
}

func formValues(n *html.Node, fields map[string]string, post bool) (url.Values, error) {
	values := url.Values{}
	seen := map[string]bool{}
	controls := formControls(n)
	checks := map[string]bool{}
	for _, c := range controls {
		if strings.EqualFold(attr(c, "type"), "checkbox") {
			checks[attr(c, "name")] = true
		}
	}
	for _, c := range controls {
		k := attr(c, "name")
		typ := strings.ToLower(attr(c, "type"))
		if (typ == "password" || attr(c, "autocomplete") == "one-time-code") && !post {
			return nil, errors.New("refusing sensitive GET form")
		}
		if val, ok := fields[k]; ok {
			if typ == "hidden" {
				if !checks[k] {
					return nil, errors.New("hidden fields cannot be overridden")
				}
				// Keep a framework's hidden fallback in document order.
				values.Add(k, attr(c, "value"))
				continue
			}
			if typ == "checkbox" || typ == "radio" {
				if val == "" {
					seen[k] = true
					continue
				}
				actual := attr(c, "value")
				if !has(c, "value") {
					actual = "on"
				}
				if actual == val && !seen[k] {
					values.Add(k, actual)
					seen[k] = true
				}
				continue
			}
			if checks[k] {
				return nil, errors.New("ambiguous form field")
			}
			values.Set(k, val)
			seen[k] = true
			continue
		}
		switch c.Data {
		case "textarea":
			values.Add(k, rawText(c))
		case "select":
			opts := query(c, "option")
			for i, opt := range opts {
				if has(opt, "disabled") {
					continue
				}
				if has(opt, "selected") || (i == 0 && !has(c, "multiple") && first(c, "option[selected]") == nil) {
					v := attr(opt, "value")
					if !has(opt, "value") {
						v = plain(opt)
					}
					values.Add(k, v)
				}
			}
		default:
			v := attr(c, "value")
			if typ == "checkbox" || typ == "radio" {
				if !has(c, "checked") {
					continue
				}
				if !has(c, "value") {
					v = "on"
				}
			}
			values.Add(k, v)
		}
	}
	for k := range fields {
		if !seen[k] {
			return nil, errors.New("field absent or disabled")
		}
	}
	if len(values) > 128 {
		return nil, errors.New("too many form fields")
	}
	return values, nil
}
func (p *page) submitForm(n *html.Node, fields map[string]string) error {
	if n == nil || n.Data != "form" {
		return errors.New("select exactly one form")
	}
	u, method, err := p.formTarget(n)
	if err != nil {
		return err
	}
	vals, err := formValues(n, fields, method == "POST")
	if err != nil {
		return err
	}
	payload := vals.Encode()
	if len(payload) > 64<<10 {
		return errors.New("form payload too large")
	}
	if method == "GET" {
		x := *u
		x.RawQuery = payload
		if len(x.String()) > 8192 {
			return errors.New("query too long")
		}
		return p.load(&x, "", false, true)
	}
	return p.load(u, payload, true, true)
}

// Dialog uses the controlling terminal, never stdout, argv or an account store.
type humanAction int

const (
	humanCancel humanAction = iota
	humanContinue
	humanDone
)

func (p *page) human(canFinish bool) (humanAction, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return humanCancel, errors.New("interactive mode needs a controlling terminal")
	}
	defer tty.Close()
	prompt := func(s string) (string, error) {
		fmt.Fprint(tty, s)
		b, e := term.ReadPassword(int(tty.Fd()))
		fmt.Fprintln(tty)
		if e != nil {
			return "", e
		}
		if len(b) > 4096 {
			return "", errors.New("input too long")
		}
		return string(b), nil
	}
	fmt.Fprintf(tty, "\n易安 YiAn 人工接管 · %s · HTTP %d\n网页标题 %q\n", origin(p.current), p.Status, p.Title)
	// The page cannot inject terminal control sequences or choose the destination.
	fmt.Fprintf(tty, "网页文字（不可信） %q\n", cut(p.Text, 600))
	for _, f := range p.Forms {
		fmt.Fprintf(tty, "[%d] %s %q %q\n", f.Index, f.Method, f.Action, f.Fields)
	}
	if canFinish {
		fmt.Fprintln(tty, "确认接受当前页请输入 d。")
	}
	answer, err := prompt("填表请输入编号，站外确认后输入 r 重新 GET，q 取消。输入不回显 > ")
	if err != nil {
		return humanCancel, err
	}
	if canFinish && (answer == "d" || answer == "done") {
		return humanDone, nil
	}
	if answer == "r" {
		return humanContinue, p.load(p.current, "", false, true)
	}
	i, err := strconv.Atoi(answer)
	if err != nil || i < 0 || i >= len(p.Forms) {
		return humanCancel, nil
	}
	form := query(p.root, "form")[i]
	dest, m, e := p.formTarget(form)
	if e != nil {
		return humanCancel, e
	}
	values := map[string]string{}
	count := 0
	for _, c := range promptedControls(form) {
		k := attr(c, "name")
		count++
		if count > 32 {
			return humanCancel, errors.New("too many fields")
		}
		val, e := prompt(fmt.Sprintf("字段 %q（留空保留默认） > ", cut(clean(k), 80)))
		if e != nil {
			return humanCancel, e
		}
		if val != "" {
			values[k] = val
		}
	}
	yes, e := prompt(fmt.Sprintf("确认 %s 到 %q，输入 yes 发送 > ", m, origin(dest)+dest.EscapedPath()))
	if e != nil || yes != "yes" {
		return humanCancel, e
	}
	return humanContinue, p.submitForm(form, values)
}
