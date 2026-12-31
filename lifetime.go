package main

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// One per non-interactive process. The owner is the ONLY writer. EOF,
// explicit data, and failure of either endpoint all withdraw permission.
// Business stdin is unrelated: finishing a batch input does not cancel it.
type lifetime struct {
	ctx     context.Context
	cancel  context.CancelFunc
	mu      sync.Mutex
	fds     []unix.PollFd
	permits []*os.File
}

// An explicit role, never a guessed descriptor. Do not read a terminal,
// a regular file, or a reused Go runtime descriptor as a control pipe.
func ownerPipe(raw string) (int, error) {
	fd, err := strconv.Atoi(raw)
	var st unix.Stat_t
	if err == nil && fd >= 3 && fd <= 1<<30 && unix.Fstat(fd, &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFIFO {
		flags, e := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
		if e == nil && flags&unix.O_ACCMODE == unix.O_RDONLY && flags&unix.O_PATH == 0 {
			unix.CloseOnExec(fd)
			return fd, nil
		}
	}
	return 0, errors.New("expected an inherited read-only cancellation pipe")
}

// exec preserves descriptors without CLOEXEC. Ignore runtime-created
// descriptors (including the directory being scanned), not unknown writers.
func workerFDsOK(owner int) bool {
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return false
	}
	for _, entry := range entries {
		fd, e := strconv.Atoi(entry.Name())
		if e != nil || fd <= 2 || fd == owner {
			continue
		}
		flags, e := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
		if e == unix.EBADF {
			continue
		}
		if e != nil || flags&unix.FD_CLOEXEC == 0 {
			return false
		}
	}
	return true
}

func newLifetime(owner int) *lifetime { return watchOwner(owner) }

func watchOwner(owner int, permits ...*os.File) *lifetime {
	l := new(lifetime)
	l.ctx, l.cancel = context.WithCancel(context.Background())
	if owner != 0 {
		l.fds = append(l.fds, unix.PollFd{Fd: int32(owner), Events: unix.POLLIN})
	}
	var st unix.Stat_t
	if unix.Fstat(1, &st) != nil || st.Mode&unix.S_IFMT == unix.S_IFIFO || st.Mode&unix.S_IFMT == unix.S_IFSOCK {
		// Report ERR/HUP even when no bytes have yet been written.
		l.fds = append(l.fds, unix.PollFd{Fd: 1})
	}
	for _, permit := range permits {
		if permit == nil {
			continue
		}
		// Only ERR/HUP here. The worker consumes replies synchronously.
		l.permits = append(l.permits, permit)
		l.fds = append(l.fds, unix.PollFd{Fd: int32(permit.Fd())})
	}
	if len(l.fds) > 0 {
		// Install the immutable descriptor set before starting the watcher.
		// A close is level-triggered, and admit checks it synchronously too.
		fds := append([]unix.PollFd(nil), l.fds...)
		go func() {
			if lostOwner(fds, -1) {
				l.stop()
			}
		}()
	}
	return l
}

func lostOwner(fds []unix.PollFd, wait int) bool {
	for {
		n, err := unix.Poll(fds, wait)
		if err == unix.EINTR {
			continue
		}
		return err != nil || n != 0
	}
}

func (l *lifetime) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cancel()
}

// Admission is local to this process. A request admitted before the gate
// closes is in flight. Its context is cancelled, but remote effects may remain.
func (l *lifetime) admit(register func()) bool {
	if l != nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.ctx.Err() != nil {
			return false
		}
		if len(l.fds) > 0 && lostOwner(l.fds, 0) {
			l.cancel()
			return false
		}
	}
	if register != nil {
		register()
	}
	return true
}

// Never set O_NONBLOCK on the caller's shared open-file description.
// Reopen just our FIFO writer. A bounded process-level fallback also
// covers a stalled filesystem, stdin or diagnostic destination.
type taskOutput struct {
	*lifetime
	fd      int
	timeout time.Duration
}

func (l *lifetime) output(timeout time.Duration) *taskOutput {
	w := &taskOutput{l, 1, timeout}
	var st unix.Stat_t
	if unix.Fstat(1, &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFIFO {
		if fd, e := unix.Open("/proc/self/fd/1", unix.O_WRONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0); e == nil {
			w.fd = fd
		}
	}
	return w
}

func (w *taskOutput) Write(p []byte) (int, error) {
	deadline := time.AfterFunc(w.timeout, w.stop)
	defer deadline.Stop()
	sent := 0
	for len(p) > 0 && w.admit(nil) {
		n, e := unix.Write(w.fd, p)
		if n > 0 {
			sent += n
			p = p[n:]
		}
		if e == unix.EAGAIN {
			_, e = unix.Poll([]unix.PollFd{{Fd: int32(w.fd), Events: unix.POLLOUT}}, 10)
		}
		if e != nil && e != unix.EINTR {
			w.stop()
			return sent, e
		}
	}
	if len(p) > 0 {
		return sent, context.Canceled
	}
	return sent, nil
}
