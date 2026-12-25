package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	"golang.org/x/net/html"
)

//go:embed host.js
var hostSource string

type timerTask struct {
	fn    goja.Callable
	due   time.Time
	every time.Duration
}

func (p *page) runJS() error {
	if p.Click == "" && first(p.root, "script") == nil {
		return nil
	}
	if p.csp {
		p.warn("csp_scripts_skipped")
		return errors.New("CSP present: use static mode")
	}
	if first(p.root, "html") == nil {
		return nil
	}
	vm := goja.New()
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	vm.SetMaxCallStackSize(512)
	ctx, cancel := context.WithTimeout(p.ctx, p.JSBudget)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { vm.Interrupt("JS time budget exhausted") })
	defer stop()
	d := dom{vm: vm, p: p, ids: make(map[*html.Node]int), nodes: []*html.Node{nil}}
	d.id(p.root)
	timers := map[int]timerTask{}
	next := 0
	schedule := func(c goja.FunctionCall) goja.Value {
		fn, ok := goja.AssertFunction(c.Argument(0))
		if !ok || len(timers) >= 128 || next >= 512 {
			d.raise("timer limit")
		}
		delay := time.Duration(c.Argument(1).ToInteger()) * time.Millisecond
		next++
		t := timerTask{fn: fn, due: time.Now().Add(delay)}
		if c.Argument(2).ToBoolean() {
			t.every = max(10*time.Millisecond, delay)
		}
		timers[next] = t
		return vm.ToValue(next)
	}
	clearTimer := func(c goja.FunctionCall) goja.Value {
		delete(timers, int(c.Argument(0).ToInteger()))
		return goja.Undefined()
	}
	read := func(c goja.FunctionCall) goja.Value {
		u, e := resolve(p.base, c.Argument(0).String())
		if e != nil || origin(u) != origin(p.current) {
			p.warn("fetch_origin_blocked")
			d.raise("origin blocked")
		}
		r, e := p.request(ctx, u, "", false, true)
		if e != nil {
			p.warn("fetch_failed")
			d.raise("GET failed")
		}
		out, _ := json.Marshal(map[string]any{"status": r.status, "text": string(r.data), "url": r.u.String()})
		return vm.ToValue(string(out))
	}
	unhandled := 0
	vm.SetPromiseRejectionTracker(func(pr *goja.Promise, k goja.PromiseRejectionOperation) {
		if k == goja.PromiseRejectionReject {
			unhandled++
		} else {
			unhandled--
		}
	})
	code, e := vm.RunString(hostSource)
	if e != nil {
		return errors.New("cannot initialize JS host")
	}
	init, ok := goja.AssertFunction(code)
	if !ok {
		return errors.New("invalid JS host")
	}
	u := p.current
	search, hash := "", ""
	if u.RawQuery != "" {
		search = "?" + u.RawQuery
	}
	if u.Fragment != "" {
		hash = "#" + u.Fragment
	}
	loc, _ := json.Marshal(map[string]string{"href": u.String(), "origin": origin(u), "host": u.Host, "hostname": u.Hostname(), "protocol": u.Scheme + ":", "pathname": u.EscapedPath(), "search": search, "hash": hash, "port": u.Port()})
	runner, e := init(goja.Undefined(), vm.ToValue(d.bridge), vm.ToValue(schedule), vm.ToValue(clearTimer), vm.ToValue(read), vm.ToValue(string(loc)), vm.ToValue(ua))
	if e != nil {
		return errors.New("JS bootstrap failed")
	}
	dispatch, ok := goja.AssertFunction(runner)
	if !ok {
		return errors.New("invalid JS dispatch")
	}

	for i, n := range query(p.root, "script") {
		if i >= 32 {
			p.warn("script_limit")
			break
		}
		if n.Parent == nil {
			continue
		}
		typ := strings.ToLower(strings.TrimSpace(strings.Split(attr(n, "type"), ";")[0]))
		if typ == "module" {
			p.warn("modules_unsupported")
			continue
		}
		if typ != "" && !strings.HasSuffix(typ, "/javascript") && !strings.HasSuffix(typ, "/ecmascript") {
			continue
		}
		if has(n, "integrity") {
			p.warn("integrity_script_skipped")
			continue
		}
		src := rawText(n)
		if has(n, "src") {
			file, err := resolve(p.base, attr(n, "src"))
			if err != nil || origin(file) != origin(u) {
				p.warn("external_origin_skipped")
				continue
			}
			got, err := p.request(ctx, file, "", false, true)
			if ctx.Err() != nil {
				return errors.New("JS budget exceeded")
			}
			if err != nil || got.status != 200 || (!strings.Contains(got.kind, "javascript") && !strings.Contains(got.kind, "ecmascript")) {
				p.warn("external_script_failed")
				continue
			}
			src = string(got.data)
		}
		if len(src) > 768<<10 {
			p.warn("script_too_large")
			continue
		}
		d.current = n
		_, err := vm.RunScript("page.js", src)
		d.current = nil
		if ctx.Err() != nil {
			return errors.New("JS budget exceeded")
		}
		if err != nil {
			p.warn("script_error")
			continue
		}
		p.Scripts++
		if !boundedTree(p.root) {
			return errors.New("DOM limit exceeded")
		}
	}
	for _, phase := range []string{"ready", "load", "click"} {
		if phase == "click" && p.Click == "" {
			continue
		}
		_, err := dispatch(goja.Undefined(), vm.ToValue(phase), vm.ToValue(p.Click))
		if ctx.Err() != nil {
			return errors.New("JS budget exceeded")
		}
		if err != nil {
			if phase == "click" {
				return errors.New("click target absent or listener failed")
			}
			p.warn("event_error")
		}
	}
	until := time.Now().Add(p.Wait)
	for runs := 0; len(timers) > 0; runs++ {
		id := 0
		for k, t := range timers {
			if id == 0 || t.due.Before(timers[id].due) || (t.due.Equal(timers[id].due) && k < id) {
				id = k
			}
		}
		t := timers[id]
		if runs >= 128 || t.due.After(until) || time.Now().After(until) {
			p.warn("timers_pending")
			break
		}
		if delay := time.Until(t.due); delay > 0 {
			select {
			case <-ctx.Done():
				return errors.New("JS budget exceeded")
			case <-time.After(delay):
			}
		}
		if t.every > 0 {
			t.due = time.Now().Add(t.every)
			timers[id] = t
		} else {
			delete(timers, id)
		}
		_, err := t.fn(goja.Undefined())
		if ctx.Err() != nil {
			return errors.New("JS budget exceeded")
		}
		if err != nil {
			p.warn("timer_error")
		}
	}
	if ctx.Err() != nil {
		return errors.New("JS budget exceeded")
	}
	if unhandled > 0 {
		p.warn("promise_rejected")
	}
	if !boundedTree(p.root) {
		return errors.New("DOM limit exceeded")
	}
	return nil
}
