package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// A grant can precede DNS, TCP setup or a proxy handshake. Recheck even on
// a reused connection. Never hold the lifetime lock across blocking I/O.
type ownedConn struct {
	net.Conn
	life *lifetime
}

func (c *ownedConn) Write(data []byte) (int, error) {
	if !c.life.admit(nil) {
		return 0, context.Canceled
	}
	return c.Conn.Write(data)
}

func (l *lifetime) guardTransport(tr *http.Transport) {
	if l == nil {
		return
	}
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if !l.admit(nil) {
			return nil, context.Canceled
		}
		conn, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		if !l.admit(nil) {
			conn.Close()
			return nil, context.Canceled
		}
		return &ownedConn{Conn: conn, life: l}, nil
	}
}

// A local, unnamed, connected packet pair. The CLI only passes its endpoint
// to one worker. There is exactly one request in progress on this channel.
func permitSocket(raw string) (*os.File, error) {
	bad := errors.New("expected an inherited local permission socket")
	fd, e := strconv.Atoi(raw)
	if e != nil || fd < 3 || fd > 1<<30 {
		return nil, bad
	}
	kind, e := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_TYPE)
	if e != nil || kind != unix.SOCK_SEQPACKET {
		return nil, bad
	}
	peer, e := unix.Getpeername(fd)
	u, ok := peer.(*unix.SockaddrUnix)
	if e != nil || !ok || (u.Name != "" && u.Name != "@") {
		return nil, bad
	}
	local, e := unix.Getsockname(fd)
	u, ok = local.(*unix.SockaddrUnix)
	if e != nil || !ok || (u.Name != "" && u.Name != "@") {
		return nil, bad
	}
	unix.CloseOnExec(fd)
	return os.NewFile(uintptr(fd), "page-permission"), nil
}

// CLI authorization is per worker. An outstanding startup grant does not
// authorize network I/O. Go's poller parks this reader between requests.
func (l *lifetime) servePermits(endpoint *os.File, done chan<- struct{}) {
	defer close(done)
	defer endpoint.Close()
	var token [2]byte
	for seq := 1; seq <= 255; seq++ {
		n, err := endpoint.Read(token[:])
		if err != nil || n != 1 || token[0] != byte(seq) {
			return
		}
		if !l.admit(func() {
			n, err = unix.SendmsgN(int(endpoint.Fd()), token[:1], nil, nil, unix.MSG_DONTWAIT|unix.MSG_NOSIGNAL)
		}) || err != nil || n != 1 {
			return
		}
	}
}

// Ask the Skill first (if present), then the supervising CLI. Each can
// independently withhold a request. Never reuse a reply across hops,
// and never hold the local admission lock while waiting for the owner.
// The caller rechecks the gate and registers the request under that lock.
func (l *lifetime) requestPermit(ctx context.Context, number int) error {
	if l == nil || len(l.permits) == 0 {
		return nil
	}
	for _, permit := range l.permits {
		if err := l.confirmRequest(ctx, number, int(permit.Fd())); err != nil {
			return err
		}
	}
	return nil
}

func (l *lifetime) confirmRequest(ctx context.Context, number, fd int) error {
	deadline, ok := ctx.Deadline()
	if !ok || number < 1 || number > 255 || ctx.Err() != nil || !l.admit(nil) {
		return context.Canceled
	}
	token := [1]byte{byte(number)}
	n, e := unix.SendmsgN(fd, token[:], nil, nil, unix.MSG_DONTWAIT|unix.MSG_NOSIGNAL)
	if e != nil || n != 1 {
		l.stop()
		return context.Canceled
	}
	fds := make([]unix.PollFd, len(l.fds))
	l.mu.Lock()
	for i, p := range l.fds {
		fds[i] = unix.PollFd{Fd: p.Fd, Events: p.Events}
		if int(p.Fd) == fd {
			fds[i].Events = unix.POLLIN
		}
	}
	l.mu.Unlock()
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return context.DeadlineExceeded
		}
		_, e := unix.Poll(fds, int((left+time.Millisecond-1)/time.Millisecond))
		if e == unix.EINTR {
			continue
		}
		if e != nil || !l.admit(nil) {
			l.stop()
			return context.Canceled
		}
		if time.Until(deadline) <= 0 {
			return context.DeadlineExceeded
		}
		var reply [2]byte
		n, _, err := unix.Recvfrom(fd, reply[:], unix.MSG_DONTWAIT)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n != 1 || reply[0] != token[0] {
			l.stop()
			return context.Canceled
		}
		return ctx.Err()
	}
}
