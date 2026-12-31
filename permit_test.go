package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestPermitConnectionBoundaries(t *testing.T) {
	for _, mode := range []string{"before-dial", "during-dial", "before-write"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			l := &lifetime{ctx: ctx, cancel: cancel}
			defer l.stop()
			client, server := net.Pipe()
			defer client.Close()
			defer server.Close()
			if err := client.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			if err := server.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			dials := 0
			tr := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
				dials++
				if mode == "during-dial" {
					l.stop()
				}
				return client, nil
			}}
			l.guardTransport(tr)
			if mode == "before-dial" {
				l.stop()
			}
			conn, err := tr.DialContext(context.Background(), "tcp", "example.invalid:80")
			switch mode {
			case "before-dial":
				if err != context.Canceled || conn != nil || dials != 0 {
					t.Fatal("dial attempted after stop")
				}
			case "during-dial":
				if err != context.Canceled || conn != nil || dials != 1 {
					t.Fatal("connection returned after stop")
				}
				if _, err := server.Read(make([]byte, 1)); err != io.EOF {
					t.Fatalf("dialed connection not closed: %v", err)
				}
			case "before-write":
				if err != nil {
					t.Fatal(err)
				}
				l.stop()
				if n, err := conn.Write([]byte("request")); n != 0 || err != context.Canceled {
					t.Fatalf("write after stop: %d, %v", n, err)
				}
			}
		})
	}
}

func permitPair(t *testing.T) (int, *os.File) {
	t.Helper()
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := permitSocket(strconv.Itoa(pair[1]))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(pair[0]); endpoint.Close() })
	return pair[0], endpoint
}

func expectToken(t *testing.T, fd int, id byte) {
	t.Helper()
	f := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		n, e := unix.Poll(f, 2000)
		if e == unix.EINTR {
			continue
		}
		if n != 1 || e != nil {
			t.Fatalf("grant request %d missing: %v", id, e)
		}
		break
	}
	var token [2]byte
	n, e := unix.Read(fd, token[:])
	if e != nil || n != 1 || token[0] != id {
		t.Fatalf("expected sequence %d, got %v/%v", id, token, e)
	}
}

func TestPermitEachHop(t *testing.T) {
	for _, mode := range []string{"grant", "stop-parent", "stop-owner", "stale", "overlong"} {
		t.Run(mode, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.URL.Path == "/" {
					http.Redirect(w, r, "/next", 302)
					return
				}
				io.WriteString(w, "OK")
			}))
			defer srv.Close()
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			defer writer.Close()
			owner, peer := permitPair(t)
			l := watchOwner(int(reader.Fd()), peer)
			done := make(chan result, 1)
			go func() { done <- navigateOwned(localJob(srv.URL), l.ctx, l) }()
			expectToken(t, owner, 1)
			if hits.Load() != 0 {
				t.Fatal("initial request preceded permission")
			}
			if _, e := unix.Write(owner, []byte{1}); e != nil {
				t.Fatal(e)
			}
			expectToken(t, owner, 2)
			if hits.Load() != 1 {
				t.Fatal("redirect preceded permission")
			}
			var reply []byte
			switch mode {
			case "stop-parent":
				writer.Close()
			case "stop-owner":
				if err := unix.Shutdown(owner, unix.SHUT_RDWR); err != nil {
					t.Fatal(err)
				}
			case "grant":
				reply = []byte{2}
			case "stale":
				reply = []byte{1}
			case "overlong":
				reply = []byte{2, 3}
			}
			if reply != nil {
				if _, e := unix.Write(owner, reply); e != nil {
					t.Fatal(e)
				}
			}
			select {
			case got := <-done:
				want := 1
				if mode == "grant" {
					want = 2
				}
				if got.OK != (want == 2) || int(hits.Load()) != want || got.Requests != want {
					t.Fatalf("hits %d, registered %d, ok %t", hits.Load(), got.Requests, got.OK)
				}
			case <-time.After(time.Second):
				t.Fatal("worker failed to finish")
			}
		})
	}
}

func TestPermitBoundedAndTyped(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	for _, s := range []string{"-1", "0", "2", "invalid", strconv.Itoa(int(r.Fd())), strconv.Itoa(int(w.Fd()))} {
		if _, err := permitSocket(s); err == nil {
			t.Fatal("accepted wrong descriptor type")
		}
	}
	_, peer := permitPair(t)
	l := watchOwner(int(r.Fd()), peer)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	if e := l.requestPermit(ctx, 1); e != context.DeadlineExceeded {
		t.Fatalf("missing deadline: %v", e)
	}
}

// Exercise the supervising CLI independently of the Skill. A valid first
// grant must not authorize a second request after the supervisor cancels.
func TestPermitSupervisorRevocation(t *testing.T) {
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	server := os.NewFile(uintptr(pair[0]), "supervisor")
	client := os.NewFile(uintptr(pair[1]), "client")
	defer server.Close()
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	parent, stop := context.WithCancel(ctx)
	defer stop()
	supervisor := &lifetime{ctx: parent, cancel: stop}
	child := watchOwner(0, client)
	done := make(chan struct{})
	go supervisor.servePermits(server, done)
	if err := child.requestPermit(ctx, 1); err != nil {
		t.Fatal(err)
	}
	supervisor.stop()
	if err := child.requestPermit(ctx, 2); err != context.Canceled {
		t.Fatalf("unexpected result after stop: %v", err)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("supervisor did not return")
	}
}
