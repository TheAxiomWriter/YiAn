package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionPruneOnRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YIAN_STATE_DIR", dir)
	u, _ := url.Parse("https://news.example.org/page")
	filename := filepath.Join(dir, "audit.json")
	seed, _ := json.Marshal(savedJar{Origin: origin(u), Entries: []*http.Cookie{
		{Name: "expired", Value: "stale", Expires: time.Unix(1, 0)},
		{Name: "bad", Value: "invalid", Domain: "other.invalid"},
		{Name: "good", Value: "fresh", Domain: ".example.org", Path: "/"},
	}})
	if err := os.WriteFile(filename, seed, 0600); err != nil {
		t.Fatal(err)
	}
	s, e := startSession("audit", u)
	if e != nil {
		t.Fatal(e)
	}
	if cs := s.Cookies(u); len(cs) != 1 || cs[0].Name != "good" {
		t.Fatal("incorrect live cookies")
	}
	if e = s.finish(); e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(filename)
	if e != nil || strings.Contains(string(data), "stale") || strings.Contains(string(data), "invalid") || !strings.Contains(string(data), "fresh") {
		t.Fatal("file not cleaned")
	}
	s, e = startSession("audit", u)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 132; i++ {
		domain := []string{"other.invalid", "org", "..example.org", "example.org."}[i%4]
		s.SetCookies(u, []*http.Cookie{{Name: fmt.Sprint("ignored", i), Value: "discard", Domain: domain}})
	}
	s.SetCookies(u, []*http.Cookie{{Name: "inbox", Value: "keep", Domain: ".example.org", Path: "/mail"}})
	if len(s.Entries) != 2 || s.overflow {
		t.Fatal("invalid cookies used quota")
	}
	if e = s.finish(); e != nil {
		t.Fatal(e)
	}
}

func TestGETFormQuery(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/form" {
			io.WriteString(w, "<form action='/ok?old=1'><input name=q value=one><input name=q value=two></form>")
			return
		}
		if r.URL.RawQuery != "q=one&q=two" {
			t.Errorf("GET query %q", r.URL.RawQuery)
		}
		io.WriteString(w, "done")
	}))
	defer s.Close()
	j := localJob(s.URL + "/form")
	j.Submit = "form"
	if r := navigate(j); !r.OK || r.Text != "done" {
		t.Fatalf("%+v", r)
	}
}

func TestSuccessfulControls(t *testing.T) {
	p := auditPage(t, "<form><input type=hidden name=keep value=0><input type=checkbox checked name=keep value=1>"+
		"<input name=choice type=radio value=a><input name=choice type=radio value=b>"+
		"<input name=outside form=x><fieldset disabled><legend><input name=legend value=y></legend><input name=skip></fieldset></form>")
	form := first(p.root, "form")
	if len(promptedControls(form)) != 3 {
		t.Error("duplicate or unusable prompts")
	}
	for val, want := range map[string]string{"1": "choice=b&keep=0&keep=1&legend=y", "": "choice=b&keep=0&legend=y"} {
		v, err := formValues(form, map[string]string{"keep": val, "choice": "b"}, true)
		if err != nil || v.Encode() != want {
			t.Errorf("%v %v", v, err)
		}
	}
	for _, k := range []string{"outside", "skip", "choice", "keep"} {
		if _, e := formValues(form, map[string]string{k: "invalid"}, true); e == nil {
			t.Errorf("accepted %s", k)
		}
	}
}

func TestArticleVerification(t *testing.T) {
	long := "<article>" + strings.Repeat("Article text. ", 90) + "</article>"
	widget := "<footer><form><div class=g-recaptcha></div></form></footer>"
	for _, tc := range []struct {
		title, html, mode string
		blocked           bool
	}{
		{"Understanding CAPTCHA Systems", long, "static", false},
		{"Blog", long + widget, "static", false},
		{"Blog", long + widget, "submit", true},
		{"Blog", long + widget, "js", true},
		{"CAPTCHA", "<main>Short</main>", "static", true},
		{"Verify you are human", long, "static", true},
		{"Blog", "<main>Please complete the captcha</main>" + long + widget, "static", true},
		{"Blog", long + "<div data-sitekey=required></div>", "static", true},
		{"Blog", long + "<input name=otp>", "static", true},
	} {
		p := auditPage(t, tc.html)
		p.Status = 200
		p.Title = tc.title
		p.job.Mode = tc.mode
		if tc.mode == "submit" {
			p.job.Mode = "static"
			p.Submit = "form"
		}
		if (p.challenge() == "manual_required") != tc.blocked {
			t.Errorf("%s %s %v", tc.title, tc.mode, tc.blocked)
		}
	}
}

func TestCapacityAtAncestors(t *testing.T) {
	files := map[string]string{"/proc/meminfo": "MemAvailable: 4194304 kB\n", "/proc/self/cgroup": "0::/parent/child\n",
		"/sys/fs/cgroup/parent/memory.max": "536870912", "/sys/fs/cgroup/parent/memory.current": "134217728",
		"/sys/fs/cgroup/parent/child/memory.max": "max"}
	read := func(path string) ([]byte, error) {
		if s, ok := files[path]; ok {
			return []byte(s), nil
		}
		return nil, errors.New("missing")
	}
	if m := availableMiB(read); m != 384 {
		t.Fatalf("v2 %d", m)
	}
	files["/proc/self/cgroup"] = "6:memory:/slice\n"
	files["/sys/fs/cgroup/memory/slice/memory.limit_in_bytes"] = "268435456"
	files["/sys/fs/cgroup/memory/slice/memory.usage_in_bytes"] = "67108864"
	if m := availableMiB(read); m != 192 {
		t.Fatalf("v1 %d", m)
	}
	delete(files, "/proc/meminfo")
	if m := availableMiB(read); m != 0 {
		t.Fatalf("no host info %d", m)
	}
}

func TestOrderedRefill(t *testing.T) {
	ready := make(chan struct{})
	index := 0
	ordered(nil, 12, 2, func() int { return 2 }, func(i int) result {
		if i == 0 {
			select {
			case <-ready:
			case <-time.After(time.Second):
				t.Error("idle slot not refilled")
			}
		}
		if i == 2 {
			close(ready)
		}
		return result{Status: i}
	}, func(i int, r result) {
		if i != index || r.Status != i {
			t.Error("out of order")
		}
		index++
	})
	if index != 12 {
		t.Error("lost results")
	}
}
