package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func millis(start time.Time) float64 { return float64(time.Since(start).Microseconds()) / 1000 }

func navigate(j job) result { return navigateOwned(j, context.Background(), nil) }
func navigateOwned(j job, parent context.Context, life *lifetime) (r result) {
	started := time.Now()
	r = result{Mode: j.Mode, URL: j.URL}
	if j.readingMode() {
		defer r.redactSources()
	}
	defer func() {
		if recover() != nil {
			r.fail("page_panic", errors.New("isolated page aborted"))
		}
		r.PageMS = millis(started)
	}()
	u, e := parseURL(j.URL)
	if e != nil {
		r.URL = ""
		r.fail("url", e)
		return
	}
	ctx, cancel := context.WithTimeout(parent, j.Timeout)
	defer cancel()
	session, e := startSession(j.Session, u)
	if e != nil {
		r.fail("session", e)
		return
	}
	defer func() {
		// Cancellation used to kill the page outright. Do not turn it into
		// a new opportunity to commit partially received session changes.
		if parent.Err() != nil {
			if session.lock != nil {
				session.lock.Close()
			}
			return
		}
		if e := session.finish(); e != nil {
			if r.Error != "" {
				r.warn("session_save_failed")
			} else {
				r.fail("session_save", e)
			}
		}
	}()
	p := &page{life: life, ctx: ctx, job: j, result: &r}
	p.setup(session)
	defer p.client.CloseIdleConnections()
	if err := p.load(u, "", false, false); err != nil {
		if ctx.Err() != nil {
			r.fail("timeout", ctx.Err())
		} else {
			r.fail("load", err)
		}
		return
	}
	for step := 0; step < 5; step++ {
		gate := p.challenge()
		scriptWarnings := false
		if gate == "" && p.Status >= 200 && p.Status < 300 && j.Mode == "js" {
			prior := len(r.Signals)
			if err := p.runJS(); err != nil {
				if j.ReducedMotion {
					r.warn("dynamic_incomplete")
				}
				_ = p.extract()
				r.fail("javascript", err)
				return
			}
			scriptWarnings = len(r.Signals) > prior
			if j.ReducedMotion && scriptWarnings {
				r.warn("dynamic_incomplete")
			}
			p.Title = cut(plain(first(p.root, "title")), 400)
			gate = p.challenge()
		}
		if !j.readingMode() {
			p.describeForms()
		}
		selectErr := p.extract()
		reached := step > 0 && j.Expect != "" && strings.Contains(r.Text, j.Expect)
		if j.Interactive && (gate == "manual_required" || gate == "access_denied" || (gate == "" && len(p.Forms) > 0 && !reached)) {
			if selectErr != nil {
				p.Select = ""
				_ = p.extract()
				p.Select = j.Select
			}
			action, err := p.human(gate == "" && selectErr == nil)
			if err != nil {
				r.fail("interaction", err)
				return
			}
			if action == humanContinue {
				continue
			}
			if gate == "" && action != humanDone {
				r.fail("cancelled", nil)
				return
			}
		}
		if gate != "" {
			r.fail(gate, errors.New("automation stopped; complete verification manually or respect site restrictions"))
			return
		}
		if p.Status < 200 || p.Status >= 300 {
			r.fail("http", fmt.Errorf("HTTP %d", p.Status))
			return
		}
		if step == 0 && j.Submit != "" {
			matches := query(p.root, j.Submit)
			if len(matches) != 1 {
				r.fail("form", errors.New("select exactly one form"))
				return
			}
			if err := p.submitForm(matches[0], j.Fields); err != nil {
				r.fail("form", err)
				return
			}
			continue
		}
		if selectErr != nil {
			r.fail("extract", selectErr)
			return
		}
		if j.Expect != "" && !strings.Contains(r.Text, j.Expect) {
			r.fail("expect", errors.New("required text missing"))
			return
		}
		if r.Text == "" && len(r.Forms) == 0 && len(r.Outline) == 0 {
			r.fail("empty", errors.New("no readable content"))
			return
		}
		if scriptWarnings && r.Scripts == 0 && j.Expect == "" {
			r.fail("javascript", errors.New("no scripts completed; inspect warnings"))
			return
		}
		r.OK = true
		return
	}
	r.fail("interaction", errors.New("manual navigation limit reached"))
	return
}

func limitWorker(mib int) {
	debug.SetMemoryLimit(int64(mib) * 3 / 5 << 20)
	debug.SetMaxThreads(40)
	unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{})
	// The Go runtime reserves a large sparse address range before main.
	// Limit *additional* mappings. RSS is monitored independently by parent.
	if stat, e := os.ReadFile("/proc/self/statm"); e == nil {
		count, _ := strconv.ParseUint(strings.Fields(string(stat))[0], 10, 64)
		size := count*uint64(os.Getpagesize()) + (uint64(max(128, mib)) << 20)
		var lim unix.Rlimit
		if count > 0 && unix.Getrlimit(unix.RLIMIT_AS, &lim) == nil {
			lim.Cur = min(lim.Cur, size)
			_ = unix.Setrlimit(unix.RLIMIT_AS, &lim)
		}
	}
}
func workerMain(args []string) {
	parent := context.Background()
	var life *lifetime
	if len(args) != 0 {
		if len(args) > 3 || !strings.HasPrefix(args[0], "--cancel-fd=") {
			os.Exit(125)
		}
		fd, err := ownerPipe(strings.TrimPrefix(args[0], "--cancel-fd="))
		if err != nil {
			os.Exit(125)
		}
		var permits []*os.File
		for _, arg := range args[1:] {
			if !strings.HasPrefix(arg, "--permit-fd=") {
				os.Exit(125)
			}
			permit, e := permitSocket(strings.TrimPrefix(arg, "--permit-fd="))
			if e != nil || (len(permits) > 0 && permit.Fd() == permits[0].Fd()) {
				os.Exit(125)
			}
			permits = append(permits, permit)
		}
		if !workerFDsOK(fd) {
			os.Exit(125)
		}
		// The CLI grants startup only AFTER it has registered the worker.
		// A dead CLI never grants permission by closing the pipe.
		var start [1]byte
		for {
			n, e := unix.Read(fd, start[:])
			if e == unix.EINTR {
				continue
			}
			if e != nil || n != 1 || start[0] != 1 {
				os.Exit(125)
			}
			break
		}
		life = watchOwner(fd, permits...)
		if !life.admit(nil) {
			os.Exit(125)
		}
		parent = life.ctx
		go func() { <-parent.Done(); time.Sleep(40 * time.Millisecond); os.Exit(125) }()
	}
	var j job
	if json.NewDecoder(os.Stdin).Decode(&j) != nil || j.MiB < 32 || j.MiB > 384 || j.applyProxyPolicy() != "" {
		os.Exit(125)
	}
	limitWorker(j.MiB)
	result := navigateOwned(j, parent, life)
	if !life.admit(nil) || json.NewEncoder(os.Stdout).Encode(result) != nil {
		os.Exit(125)
	}
}

func superviseUntil(j job, ctx context.Context, life *lifetime) (r result) {
	start := time.Now()
	defer func() { r.WallMS = millis(start) }()
	r = result{URL: j.URL, Mode: j.Mode}
	if j.readingMode() {
		defer r.redactSources()
	}
	if _, err := parseURL(j.URL); err != nil {
		r.URL = ""
		r.fail("url", err)
		return
	}
	data, err := json.Marshal(j)
	if err != nil {
		r.fail("input", err)
		return
	}
	var output bytes.Buffer
	control, owner, err := os.Pipe()
	if err != nil {
		r.fail("start", err)
		return
	}
	defer owner.Close()
	cmd := exec.Command("/proc/self/exe", "--internal-page")
	cmd.Args = append(cmd.Args, fmt.Sprintf("--cancel-fd=%d", 3+len(cmd.ExtraFiles)))
	cmd.ExtraFiles = append(cmd.ExtraFiles, control)
	var supervisor, worker *os.File
	if life != nil {
		pair, e := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, 0)
		if e != nil {
			control.Close()
			r.fail("start", e)
			return
		}
		supervisor = os.NewFile(uintptr(pair[0]), "supervisor")
		worker = os.NewFile(uintptr(pair[1]), "worker")
		defer supervisor.Close()
		defer worker.Close()
		addPermit := func(endpoint *os.File) {
			cmd.Args = append(cmd.Args, fmt.Sprintf("--permit-fd=%d", 3+len(cmd.ExtraFiles)))
			cmd.ExtraFiles = append(cmd.ExtraFiles, endpoint)
		}
		for _, endpoint := range life.permits {
			addPermit(endpoint)
		}
		addPermit(worker)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	cmd.Env = []string{fmt.Sprintf("GOMAXPROCS=%d", j.CPU), "GOTRACEBACK=none", "LANG=C.UTF-8"}
	// The system proxy snapshot travels in the anonymous stdin pipe only.
	// Do not add credential-bearing proxy URLs to argv or the worker environment.
	for _, k := range []string{"HOME", "YIAN_STATE_DIR", "XDG_STATE_HOME", "SSL_CERT_FILE", "SSL_CERT_DIR"} {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Stdin = bytes.NewReader(data)
	cmd.Stdout = &output
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if ctx.Err() != nil || !life.admit(nil) {
		control.Close()
		r.fail("cancelled", context.Canceled)
		return
	}
	err = cmd.Start()
	control.Close()
	if worker != nil {
		worker.Close()
	}
	if err != nil {
		r.fail("start", err)
		return
	}
	done := make(chan error, 1)
	var served chan struct{}
	if supervisor != nil {
		served = make(chan struct{})
		go life.servePermits(supervisor, served)
	}
	go func() {
		err := cmd.Wait()
		if served != nil {
			<-served
		}
		done <- err
	}()
	// The byte fits in a fresh pipe, and no other writer exists.
	if ctx.Err() != nil || !life.admit(func() {
		if _, e := owner.Write([]byte{1}); e != nil {
			owner.Close()
		}
	}) {
		owner.Close()
	}
	timer := time.NewTimer(j.Timeout + 200*time.Millisecond)
	defer timer.Stop()
	interval := 5 * time.Millisecond
	tick := time.NewTicker(interval)
	defer tick.Stop()
	stat := fmt.Sprintf("/proc/%d/statm", cmd.Process.Pid)
	var reason string
waiting:
	for {
		select {
		case err = <-done:
			break waiting
		case <-ctx.Done():
			reason = "cancelled"
		case <-timer.C:
			reason = "timeout"
		case <-tick.C:
			info, e := os.ReadFile(stat)
			if e != nil {
				continue
			}
			cols := bytes.Fields(info)
			if len(cols) < 2 {
				continue
			}
			pages, _ := strconv.ParseInt(string(cols[1]), 10, 64)
			rss := pages * int64(os.Getpagesize())
			budget := int64(j.MiB) << 20
			if rss > budget {
				reason = "memory_limit"
			}
			// Avoid polling idle network/terminal waits 200 times per
			// second. Keep close sampling for JS and near the limit.
			want := 5 * time.Millisecond
			if j.Mode != "js" && time.Since(start) > 150*time.Millisecond && rss < budget/2 {
				want = 20 * time.Millisecond
			}
			if want != interval {
				tick.Reset(want)
				interval = want
			}
		}
		if reason != "" {
			owner.Close()
			// Let a blocked HTTP request unwind; enforce termination even if the
			// worker is stuck in a syscall, JS or an output write.
			if reason == "cancelled" {
				select {
				case err = <-done:
					break waiting
				case <-time.After(60 * time.Millisecond):
				}
			}
			_ = cmd.Process.Kill()
			err = <-done
			break
		}
	}
	var peak int64
	if cmd.ProcessState != nil {
		if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
			peak = ru.Maxrss
		}
	}
	if reason == "" && peak > int64(j.MiB)*1024 {
		reason = "memory_limit"
	}
	switch {
	case reason != "":
		r.fail(reason, errors.New("page stopped by supervisor"))
	case err != nil:
		r.fail("worker_crash", err)
	case json.Unmarshal(output.Bytes(), &r) != nil:
		r.fail("worker_output", errors.New("invalid worker output"))
	}
	r.RSS = peak
	return
}
