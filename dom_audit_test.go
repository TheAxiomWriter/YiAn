package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func auditPage(t *testing.T, src string) *page {
	t.Helper()
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := parseURL("https://example.invalid/read")
	return &page{root: root, current: u, base: u, ctx: context.Background(), job: job{JSBudget: 2 * time.Second, Wait: 200 * time.Millisecond}, result: &result{}}
}

func auditRunJS(t *testing.T, p *page, want string) {
	t.Helper()
	if err := p.runJS(); err != nil {
		t.Fatal(err)
	}
	if err := p.extract(); err != nil {
		t.Fatal(err)
	}
	if p.Text != want || len(p.Signals) != 0 {
		t.Fatalf("got %q, warnings %v, want %q", p.Text, p.Signals, want)
	}
}

func TestAuditDOM(t *testing.T) {
	t.Run("write order", func(t *testing.T) {
		p := auditPage(t, `<main><script>
 document.write("<p>one</p>");document.writeln("<p>two</p>");document.write("<p>three</p>");
 </script><p>four</p><script>document.write("<p>five</p>")</script><p>six</p></main>`)
		auditRunJS(t, p, "one\n\ntwo\n\nthree\n\nfour\n\nfive\n\nsix")
	})
	t.Run("style", func(t *testing.T) {
		p := auditPage(t, `<main><div id="a" style="display:none;color:red">loaded</div><div id="b">loading</div></main><script>
 const a=document.getElementById("a"), s=a.style, b=document.getElementById("b")
 if(s.display!=="none") throw Error()
 s.display="block"; s.backgroundColor="navy"
 if(!a.getAttribute("style").includes("background-color: navy") || s.color!=="red") throw Error()
 a.setAttribute("style","visibility:hidden")
 if(s.removeProperty("visibility")!=="hidden") throw Error()
 s.cssText="display: none"; s.display="block"
 b.style.setProperty("visibility","hidden","important")
 </script>`)
		auditRunJS(t, p, "loaded")
	})
	t.Run("class id and adjacent identity", func(t *testing.T) {
		p := auditPage(t, `<main><button id="" class="md:flex w-1/2">old</button></main>
 <script type="application/x-javascript">
 if(document.getElementById("")!==null || document.getElementsByClassName("").length) throw Error()
 const b=document.getElementsByClassName("md:flex w-1/2 md:flex").item(0)
 b.onclick=()=>b.textContent="OK"
 b.parentNode.insertAdjacentHTML("afterbegin","<span>A</span>")
 b.insertAdjacentHTML("beforebegin","<span>B</span>")
 b.insertAdjacentHTML("afterend","<span>C</span>")
 document.querySelector("button").click()
 </script>`)
		auditRunJS(t, p, "ABOKC")
	})
	t.Run("depth and document", func(t *testing.T) {
		p := auditPage(t, `<!DOCTYPE html><main><!--comment-->keep</main><script>
 document.textContent="lost"
 const main=document.querySelector("main"), c=main.firstChild
 c.textContent="updated"
 if(c.textContent!=="updated" || c.firstChild || document.textContent!==null) throw Error()
 function reject(f){try{f()}catch(e){return}throw Error()}
 reject(()=>c.append("x"))
 reject(()=>document.firstChild.append("x"))
 let tree=document.createElement("div")
 for(let i=0;i<179;i++){let parent=document.createElement("div");parent.appendChild(tree);tree=parent}
 const frag=document.createDocumentFragment()
 frag.appendChild(tree)
 reject(()=>main.appendChild(frag))
 if(frag.firstChild!==tree)throw Error()
 reject(()=>main.appendChild(tree))
 const box=document.createElement("div")
 box.appendChild(tree)
 reject(()=>document.createElement("div").appendChild(box))
 if(box.firstChild!==tree)throw Error()
 </script>`)
		auditRunJS(t, p, "keep")
	})
	t.Run("click timer phases", func(t *testing.T) {
		p := auditPage(t, `<main></main><script>
 setTimeout(()=>{
 const b=document.createElement("button")
 b.id="later"
 b.onclick=()=>setTimeout(()=>b.textContent="done",5)
 document.querySelector("main").appendChild(b)
 },10)
 </script>`)
		p.Click = "#later"
		auditRunJS(t, p, "done")
	})
}

func TestAuditReadHeaders(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/empty" && r.Header.Get("Accept") != "application/json" {
			t.Errorf("Accept: %q", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Set-Cookie", "secret=private")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer s.Close()
	p := auditPage(t, `<main></main><script>
 (async()=>{
 const m=document.querySelector("main")
 await fetch("/empty",{headers:{}})
 const r=await fetch("/data",{headers:{Accept:"application/json"}})
 if(!r.headers.get("content-type").includes("json") || r.headers.get("set-cookie")!==null)throw Error()
 for(const h of [{Authorization:"x"},{Accept:"x\r\nInjected: 1"}]){
 let failed=false
 try{await fetch("/",{headers:h})}catch(e){failed=true}
 if(!failed)throw Error()
 }
 const x=new XMLHttpRequest()
 x.open("GET","/data")
 x.setRequestHeader("Accept","application/json")
 x.onload=()=>{if(x.getResponseHeader("Content-Type").includes("json")) m.textContent="OK"}
 x.send()
 const stopped=new XMLHttpRequest()
 stopped.open("GET","/empty")
 stopped.onload=()=>m.textContent="stale"
 stopped.send(); stopped.abort()
 })()
 </script>`)
	p.Local = true
	p.job.Bytes = 1 << 20
	p.current, _ = parseURL(s.URL)
	p.base = p.current
	p.setup(nil)
	defer p.client.CloseIdleConnections()
	auditRunJS(t, p, "OK")
	if p.Requests != 4 {
		t.Fatalf("unexpected request count %d", p.Requests)
	}
}
