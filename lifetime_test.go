package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestOwnerPipeAndPreclosed(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	bad := []string{"-1", "0", "2", "9999999999999999", "n/a", strconv.Itoa(int(w.Fd()))}
	for _, s := range bad {
		if _, err := ownerPipe(s); err == nil {
			t.Fatalf("accepted %q", s)
		}
	}
	fd, err := ownerPipe(strconv.Itoa(int(r.Fd())))
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	l := newLifetime(fd)
	if l.admit(func() { t.Error("issued a request without an owner") }) {
		t.Fatal("preclosed owner accepted")
	}
	select {
	case <-l.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("no cancellation")
	}
}

func TestOwnerCancelsInFlight(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	l := newLifetime(int(r.Fd()))
	var count atomic.Int32
	started := make(chan struct{})
	ended := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		if count.Add(1) != 1 {
			t.Error("late hop")
			return
		}
		close(started)
		<-req.Context().Done()
		close(ended)
	}))
	defer srv.Close()
	done := make(chan result, 1)
	go func() { done <- navigateOwned(localJob(srv.URL), l.ctx, l) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("no first request")
	}
	w.Close()
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("HTTP still active")
	}
	if res := <-done; res.OK || res.Requests != 1 {
		t.Fatalf("invalid result: %+v", res)
	}
	u, _ := url.Parse(srv.URL)
	p := &page{life: l, result: &result{}, job: localJob(srv.URL)}
	if _, err := p.request(context.Background(), u, "", false, false); err != context.Canceled || p.Requests != 0 {
		t.Fatal("issued a late request")
	}
}

func TestGateAndBatchDrain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	l := &lifetime{ctx: ctx, cancel: cancel}
	var issued, emitted, active atomic.Int32
	var first sync.Once
	ready := make(chan struct{})
	ordered(l, 12, 2, func() int { return 2 }, func(i int) result {
		active.Add(1)
		defer active.Add(-1)
		l.admit(func() { issued.Add(1) })
		if i == 0 {
			<-ready
			l.stop()
		} else {
			first.Do(func() { close(ready) })
		}
		return result{OK: true}
	}, func(i int, r result) { emitted.Add(1) })
	if emitted.Load() != 0 || active.Load() != 0 || issued.Load() > 4 {
		t.Fatal("late delivery, live work, or exceeded the ordered window")
	}
	for i := 0; i < 10; i++ {
		if l.admit(func() { t.Fatal("accepted after stop") }) {
			t.Fatal("gate reopened")
		}
	}
}

func TestControlFDClassification(t *testing.T) {
	// Deliberately add a pipe alias without CLOEXEC only in an isolated subprocess.
	if os.Getenv("YIAN_FD_TEST") == "child" {
		if workerFDsOK(-1) {
			t.Fatal("missed inherited writer")
		}
		if !workerFDsOK(3) {
			t.Fatal("rejected declared role or runtime descriptor")
		}
		return
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestControlFDClassification$")
	cmd.ExtraFiles = []*os.File{w}
	cmd.Env = append(os.Environ(), "YIAN_FD_TEST=child")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
}
