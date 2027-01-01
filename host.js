// Executed in a fresh VM per navigation. The bridge only passes scalar values.
(function (native, schedule, cancel, read, loc, agent, reducedMotion, unsupportedMedia) {
  "use strict";
  const w = globalThis
  const cache = new Map(), ids = new WeakMap(), listeners = new WeakMap()
  const id = n => ids.get(n) || 0
  const op = (n, cmd, a, b) => native(cmd, id(n), a, b)
  function node(i) {
    if (!i) return null
    if (!cache.has(i)) {
      const obj = new Element()
      ids.set(obj, i)
      cache.set(i, obj)
    }
    return cache.get(i)
  }
  function collection(json) {
    let list = JSON.parse(json).map(node)
    list.item = n => list[n] || null
    return list
  }
  class Event {
    constructor(type, opts) {
      this.type = String(type)
      this.bubbles = !!(opts && opts.bubbles)
      this.defaultPrevented = false
      this.target = null
    }
    preventDefault() { this.defaultPrevented = true }
    stopPropagation() { this.stopped = true }
  }
  class Target {
    addEventListener(type, fn, opts) {
      if (!listeners.has(this)) listeners.set(this, Object.create(null))
      const m = listeners.get(this)
      if (!m[type]) m[type] = []
      if (!m[type].some(x => x.fn === fn)) m[type].push({fn, once:opts && opts.once})
    }
    removeEventListener(type, fn) {
      const m = listeners.get(this)
      if (m && m[type]) m[type] = m[type].filter(x => x.fn !== fn)
    }
    dispatchEvent(ev) {
      if (!ev.target) ev.target = this
      ev.currentTarget = this
      const m = listeners.get(this)
      for (const x of (m && m[ev.type] || []).slice()) {
        if (x.once) this.removeEventListener(ev.type, x.fn)
        if (typeof x.fn === "function") x.fn.call(this, ev)
        else if (x.fn && x.fn.handleEvent) x.fn.handleEvent(ev)
      }
      const f = this["on" + ev.type]
      if (typeof f === "function") f.call(this, ev)
      if (ev.bubbles && !ev.stopped && this.parentNode) this.parentNode.dispatchEvent(ev)
      return !ev.defaultPrevented
    }
  }
  // A live view of inline declarations, without a computed style engine.
  const styles = new WeakMap()
  function inlineStyle(el) {
    const css = () => el.getAttribute("style") || ""
    const key = k => k.startsWith("--") ? k : k.toLowerCase()
    const prop = k => k.startsWith("--") ? k : k.replace(/[A-Z]/g, c => "-" + c.toLowerCase())
    function declarations() {
      const s = css(), out = new Map()
      let start = 0, depth = 0, quote = ""
      for (let i = 0; i <= s.length; i++) {
        const c = s[i]
        if (c === "\\") { i++; continue }
        if (quote) { if (c === quote) quote = ""; continue }
        if (c === '"' || c === "'") quote = c
        else if (c === "(") depth++
        else if (c === ")" && depth) depth--
        else if ((!depth && c === ";") || i === s.length) {
          const part = s.slice(start, i), j = part.indexOf(":")
          if (j > 0) out.set(key(part.slice(0,j).trim()), part.slice(j+1).trim())
          start = i+1
        }
      }
      return out
    }
    const api = Object.create(null)
    api.getPropertyValue = name => (declarations().get(key(String(name))) || "").replace(/\s*!important\s*$/i,"")
    api.setProperty = (name, value, priority) => {
      const props = declarations(), k = key(String(name)), v = value == null ? "" : String(value).trim()
      if (!v) props.delete(k)
      else props.set(k, v + (String(priority).toLowerCase() === "important" ? " !important" : ""))
      el.setAttribute("style", Array.from(props, ([k,v]) => k + ": " + v + ";").join(" "))
    }
    api.removeProperty = name => {
      const prev = api.getPropertyValue(name)
      api.setProperty(name, "")
      return prev
    }
    return new Proxy(api, {
      get(target,k) {
        if (typeof k !== "string" || k in target) return target[k]
        return k === "cssText" ? css() : api.getPropertyValue(prop(k))
      },
      set(_,k,v) {
        if (k === "cssText") el.setAttribute("style", v == null ? "" : v)
        else if (typeof k === "string") api.setProperty(prop(k),v)
        return true
      }
    })
  }
  class Element extends Target {
    get style() {
      if (!styles.has(this)) styles.set(this, inlineStyle(this))
      return styles.get(this)
    }
    set style(v) { this.style.cssText = v }
    get nodeName() { return op(this, "name") }
    get nodeType() { return op(this, "type") }
    get tagName() { return this.nodeType === 1 ? this.nodeName : undefined }
    get localName() { return this.tagName && this.tagName.toLowerCase() }
    get ownerDocument() { return this === doc ? null : doc }
    get parentNode() { return node(op(this, "parent")) }
    get parentElement() { const p = this.parentNode; return p && p.nodeType === 1 ? p : null }
    get children() { return collection(op(this, "children", true)) }
    get childNodes() { return collection(op(this, "children", false)) }
    get childElementCount() { return this.children.length }
    get firstChild() { return node(op(this, "first")) }
    get lastChild() { return node(op(this, "last")) }
    get firstElementChild() { return this.children[0] || null }
    get lastElementChild() { const a = this.children; return a[a.length-1] || null }
    get previousSibling() { return node(op(this, "prev")) }
    get nextSibling() { return node(op(this, "next")) }
    get nextElementSibling() { let n = this.nextSibling; while (n && n.nodeType !== 1) n = n.nextSibling; return n }
    get previousElementSibling() { let n = this.previousSibling; while (n && n.nodeType !== 1) n = n.previousSibling; return n }
    get textContent() { return op(this, "content") }
    set textContent(s) { op(this, "setContent", s == null ? "" : String(s)) }
    get innerText() { return this.textContent }
    set innerText(s) { this.textContent = s }
    get innerHTML() { return op(this, "html") }
    set innerHTML(s) { op(this, "setHTML", String(s)) }
    get outerHTML() { return op(this, "outer") }
    get attributes() { return Object.entries(JSON.parse(op(this, "attrs"))).map(([name, value]) => ({name, value})) }
    getAttribute(k) { return op(this,"get",String(k)) }
    hasAttribute(k) { return this.getAttribute(k) !== null }
    setAttribute(k,v) { op(this,"set",String(k),String(v)) }
    removeAttribute(k) { op(this,"del",String(k)) }
    get classList() {
      const read = () => this.className.split(/\s+/).filter(Boolean)
      const write = a => { this.className = Array.from(new Set(a)).join(" ") }
      return {
        contains:k => read().includes(k),
        add:(...a) => write(read().concat(a)),
        remove:(...a) => write(read().filter(k => !a.includes(k))),
        toggle:(k,f) => {
          const on = f === undefined ? !read().includes(k) : !!f
          this.classList[on ? "add" : "remove"](k)
          return on
        }
      }
    }
    get dataset() {
      const key = k => "data-" + String(k).replace(/[A-Z]/g, c => "-" + c.toLowerCase())
      return new Proxy({}, {
        get:(_, k) => this.getAttribute(key(k)) ?? undefined,
        set:(_, k, v) => { this.setAttribute(key(k), v); return true }
      })
    }
    querySelector(s) { return node(op(this,"one",String(s))) }
    querySelectorAll(s) { return collection(op(this,"all",String(s))) }
    getElementsByTagName(s) { return this.querySelectorAll(s) }
    getElementsByClassName(s) { return collection(op(this, "byclass", String(s))) }
    matches(s) { return op(this,"match",String(s)) }
    closest(s) { for (let t = this; t; t = t.parentElement) if (t.matches(s)) return t; return null }
    contains(n) { for (let t = n; t; t = t.parentNode) if (t === this) return true; return false }
    hasChildNodes() { return !!this.firstChild }
    appendChild(n) { return this.insertBefore(n,null) }
    insertBefore(n, before) { op(this, "insert", id(n), id(before)); return n }
    append(...args) { for (const n of args) this.appendChild(id(n) ? n : doc.createTextNode(n)) }
    prepend(...args) { for (const n of args.reverse()) this.insertBefore(id(n) ? n : doc.createTextNode(n), this.firstChild) }
    remove() { op(this,"remove") }
    removeChild(n) { if (n.parentNode !== this) throw Error("not a child"); n.remove(); return n }
    replaceChild(n, old) { this.insertBefore(n,old); return this.removeChild(old) }
    replaceChildren(...args) { this.textContent = ""; this.append(...args) }
    insertAdjacentHTML(pos, html) {
      switch (String(pos).toLowerCase()) {
        case "beforeend": return op(this,"appendHTML",String(html))
        case "afterbegin": return op(this,"prependHTML",String(html))
        case "beforebegin": return op(this,"beforeHTML",String(html))
        case "afterend": return op(this,"afterHTML",String(html))
        default: throw Error("unsupported position")
      }
    }
    cloneNode(deep) {
      if (this.nodeType === 3) return doc.createTextNode(this.textContent)
      const c = this.nodeType === 11 ? doc.createDocumentFragment() : doc.createElement(this.localName)
      for (const a of this.attributes) c.setAttribute(a.name,a.value)
      if (deep) for (const child of this.childNodes) if ([1,3].includes(child.nodeType)) c.appendChild(child.cloneNode(true))
      return c
    }
    click() { this.dispatchEvent(new Event("click", {bubbles:true})) }
  }
  for (const k of ["id","className","name","value","title","type","src","href","action","rel"]) {
    const key = k === "className" ? "class" : k
    Object.defineProperty(Element.prototype, k, {
      configurable:true,
      get() {
        const s = this.getAttribute(key) || ""
        return s && ["src","href","action"].includes(k) ? op(this,"url",s) : s
      },
      set(v) { this.setAttribute(key,v) }
    })
  }
  for (const k of ["hidden","checked","disabled","selected"]) Object.defineProperty(Element.prototype, k, {
    get() { return this.hasAttribute(k) },
    set(v) { if (v) this.setAttribute(k,""); else this.removeAttribute(k) }
  })
  const doc = node(1)
  doc.getElementById = s => node(op(doc,"byid",String(s)))
  doc.createElement = s => node(op(doc,"new",String(s)))
  doc.createTextNode = s => node(op(doc,"text",String(s)))
  doc.createDocumentFragment = () => node(op(doc,"frag"))
  doc.write = (...s) => op(doc,"write",s.join(""))
  doc.writeln = (...s) => doc.write(...s,"\n")
  Object.defineProperties(doc,{
    documentElement:{get:() => doc.querySelector("html")},
    head:{get:() => doc.querySelector("head")},
    body:{get:() => doc.querySelector("body")},
    currentScript:{get:() => node(op(doc,"current"))},
    forms:{get:() => doc.querySelectorAll("form")},
    title:{get:() => doc.querySelector("title")?.textContent || "", set:s => {
      let t = doc.querySelector("title")
      if (!t) t = doc.head.appendChild(doc.createElement("title"))
      t.textContent = s
    }}
  })
  doc.readyState = "loading"
  const location = JSON.parse(loc)
  location.toString = () => location.href
  doc.URL = location.href
  doc.location = location
  const noop = () => {}
  const timer = repeat => (fn, ms, ...args) => {
    if (typeof fn !== "function") throw TypeError("function required")
    return schedule(() => fn(...args), Math.min(60000,Math.max(0,Number(ms)||0)), repeat)
  }
  function acceptValue(name, value) {
    if (String(name).toLowerCase() !== "accept") throw Error("only Accept supported")
    return String(value)
  }
  async function fetch(url, opts) {
    if (opts && ((opts.method || "GET").toUpperCase() !== "GET" || opts.body != null || opts.credentials === "omit"))
      throw Error("only simple same-origin GET supported")
    const headers = opts && opts.headers
    const pairs = Array.isArray(headers) ? headers : Object.entries(headers || {})
    const accept = pairs.map(([k,v]) => acceptValue(k,v)).join(", ")
    const res = JSON.parse(read(String(url), accept))
    return {
      status:res.status, ok:res.status >= 200 && res.status < 300, url:res.url,
      headers:{get:name => String(name).toLowerCase() === "content-type" ? res.contentType || null : null},
      text:async () => res.text, json:async () => JSON.parse(res.text)
    }
  }
  class XMLHttpRequest extends Target {
    open(method,url,async) {
      if (String(method).toUpperCase() !== "GET" || async === false) throw Error("only async GET supported")
      this.url = url; this.readyState = 1; this.status = 0
      this.pending = null; this.accept = []; this.headers = null
    }
    setRequestHeader(name,value) {
      if (this.readyState !== 1 || this.pending) throw Error("not ready")
      this.accept.push(acceptValue(name,value))
    }
    getResponseHeader(name) { return this.headers ? this.headers.get(name) : null }
    abort() {
      const active = this.pending
      this.pending = null; this.readyState = 0; this.status = 0; this.headers = null
      if (active) this.dispatchEvent(new Event("abort"))
    }
    send(body) {
      if (body != null) throw Error("no request body allowed")
      if (this.readyState !== 1 || this.pending) throw Error("not ready")
      const token = this.pending = {}
      // Native reads are synchronous. A cancelled request must not deliver
      // its queued callbacks to a subsequently reopened XHR.
      fetch(this.url, {headers:{Accept:this.accept.join(", ")}}).then(async r => {
        const text = await r.text()
        if (token !== this.pending) return
        this.status = r.status
        this.headers = r.headers
        this.responseText = text
        this.response = this.responseType === "json" ? JSON.parse(this.responseText) : this.responseText
        this.readyState = 4
        this.pending = null
        this.dispatchEvent(new Event("readystatechange"))
        if (this.readyState === 4) this.dispatchEvent(new Event("load"))
      }).catch(() => {
        if (this.pending !== token) return
        this.pending = null
        this.dispatchEvent(new Event("error"))
      })
    }
  }
  // A fixed preference snapshot, without a CSS engine or mutable viewport.
  function matchMedia(input) {
    const media = String(input).trim().toLowerCase()
    const m = /^\(\s*prefers-reduced-motion\s*:\s*(reduce|no-preference)\s*\)$/.exec(media)
    if (!m) unsupportedMedia()
    return Object.freeze({media, matches: !!m && (m[1] === "reduce") === reducedMotion})
  }
  Object.assign(w,{
    matchMedia,
    window:w, self:w, top:w, parent:w, document:doc, location, navigator:{userAgent:agent,language:"zh-CN",platform:"Linux x86_64"},
    Event, EventTarget:Target, Element, HTMLElement:Element, Node:Element, fetch, XMLHttpRequest,
    console:{log:noop,info:noop,warn:noop,error:noop,debug:noop},
    setTimeout:timer(false), setInterval:timer(true), clearTimeout:cancel, clearInterval:cancel,
    queueMicrotask:fn => Promise.resolve().then(fn)
  })
  for (const k of ["addEventListener","removeEventListener","dispatchEvent"]) w[k] = Target.prototype[k].bind(w)
  return function (phase, selector) {
    if (phase === "ready") { doc.readyState = "interactive"; doc.dispatchEvent(new Event("DOMContentLoaded",{bubbles:true})); w.dispatchEvent(new Event("DOMContentLoaded")) }
    if (phase === "load") { doc.readyState = "complete"; w.dispatchEvent(new Event("load")) }
    if (phase === "click") {
      const el = doc.querySelector(selector)
      if (!el) throw Error("missing click target")
      if (el.hasAttribute("onclick") && typeof el.onclick !== "function")
        el.onclick = new Function("event", el.getAttribute("onclick"))
      el.click()
    }
  }
})
