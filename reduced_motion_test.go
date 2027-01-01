package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReducedMotion(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/gate":
			w.Write([]byte(`<main>请完成人机验证</main><script>throw 1</script>`))
		case "/unsupported":
			w.Write([]byte(`<p id="v">before</p><script>if (!matchMedia("(width: 1px)").matches) setTimeout(()=>document.getElementById("v").textContent="visible",5)</script>`))
		case "/pending":
			w.Write([]byte(`<p>visible</p><script>setTimeout(()=>{},3000)</script>`))
		default:
			w.Write([]byte(`<main><p id="mode">static</p><p id="price">99</p><table><tr><td id="td">loading</td></tr></table><div id="comment">loading</div></main><script>
 const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
 const normal = matchMedia("(PREFERS-REDUCED-MOTION:no-preference)").matches;
 document.getElementById("mode").textContent = reduced === normal ? "invalid" : reduced ? "reduced" : "ordinary";
 setTimeout(()=>{document.getElementById("price").textContent="42 EUR"},5);
 setTimeout(()=>{document.getElementById("td").textContent="21 MiB"},8);
 setTimeout(()=>{document.getElementById("comment").textContent="用户评论"},12);
 </script>`))
		}
	}))
	defer s.Close()
	j := localJob(s.URL)
	if a := navigate(j); !a.OK || a.Scripts != 0 || !strings.Contains(a.Text, "static") {
		t.Fatal(a)
	}
	j.Mode = "js"
	j.Wait = 200 * time.Millisecond
	for _, mode := range []string{"ordinary", "reduced"} {
		j.ReducedMotion = mode == "reduced"
		r := navigate(j)
		for _, v := range []string{mode, "42 EUR", "21 MiB", "用户评论"} {
			if !r.OK || !strings.Contains(r.Text, v) || len(r.Signals) != 0 || r.Requests != 1 {
				t.Fatal(v, r)
			}
		}
	}
	j.URL = s.URL + "/gate"
	if r := navigate(j); r.OK || r.Error != "manual_required" || r.Scripts != 0 {
		t.Fatal(r)
	}
	for _, reduced := range []bool{false, true} {
		j.ReducedMotion = reduced
		for _, suffix := range []string{"/unsupported", "/pending"} {
			j.URL = s.URL + suffix
			want := "dynamic_incomplete"
			if !reduced && suffix == "/pending" {
				want = "timers_pending"
			}
			if r := navigate(j); !strings.Contains(strings.Join(r.Signals, ","), want) || !strings.Contains(r.Text, "visible") {
				t.Fatal(suffix, r)
			}
		}
	}
}
