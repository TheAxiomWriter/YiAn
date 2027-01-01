package main

import (
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/net/idna"
)

// Read the host and visible cgroup ancestors. Missing host information
// gives no headroom, never an unlimited concurrency budget.
func capacity(wanted, mib int) int {
	if wanted <= 1 {
		return 1
	}
	available := availableMiB(os.ReadFile)
	return max(1, min(wanted, int((available-160)/int64(mib+24))))
}

func availableMiB(read func(string) ([]byte, error)) int64 {
	b, err := read("/proc/meminfo")
	if err != nil {
		return 0
	}
	var available int64
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && f[0] == "MemAvailable:" && f[2] == "kB" {
			k, e := strconv.ParseInt(f[1], 10, 64)
			if e == nil && k > 0 {
				available = k / 1024
			}
			break
		}
	}
	if available == 0 {
		return 0
	}
	// Standard Linux v2 and v1 memory-controller mount points. A cgroup
	// namespace can hide the full path, so always check the visible root.
	const v2 = "/sys/fs/cgroup"
	const v1 = v2 + "/memory"
	paths := map[string]string{v2: "/", v1: "/"}
	data, _ := read("/proc/self/cgroup")
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.SplitN(line, ":", 3)
		if len(f) != 3 || !filepath.IsAbs(f[2]) {
			continue
		}
		if f[0] == "0" && f[1] == "" {
			paths[v2] = f[2]
		}
		if strings.Contains(","+f[1]+",", ",memory,") {
			paths[v1] = f[2]
		}
	}
	for root, sub := range paths {
		limit, used := "memory.max", "memory.current"
		if root == v1 {
			limit, used = "memory.limit_in_bytes", "memory.usage_in_bytes"
		}
		for dir := filepath.Join(root, filepath.Clean(sub)); ; dir = filepath.Dir(dir) {
			raw, err := read(filepath.Join(dir, limit))
			if err == nil && strings.TrimSpace(string(raw)) != "max" {
				n, e := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
				current, err := read(filepath.Join(dir, used))
				usage, ue := strconv.ParseInt(strings.TrimSpace(string(current)), 10, 64)
				if e != nil || n < 0 || err != nil || ue != nil || usage < 0 {
					return 0
				}
				available = min(available, max(0, n-usage)>>20)
			}
			if dir == root {
				break
			}
		}
	}
	return available
}

func batchHostname(raw string) string {
	u, err := parseURL(raw)
	if err != nil {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().String()
	}
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		return strings.TrimSuffix(ascii, ".")
	}
	return host
}

// Observe a rate-limited navigation before its result enters the ordered
// output queue. Pages already admitted may finish on the same host.
func stopOnRateLimit(urls []string, j job, run func(int) result) func(int) result {
	if len(urls) < 2 {
		return run
	}
	var mu sync.Mutex
	var limited map[string]struct{}
	return func(i int) result {
		raw := urls[i]
		mu.Lock()
		skip := false
		if len(limited) != 0 {
			_, skip = limited[batchHostname(raw)]
		}
		mu.Unlock()
		if skip {
			r := result{URL: raw, Mode: j.Mode, Error: "skipped", Detail: "rate_limited"}
			if j.readingMode() {
				r.redactSources()
			}
			return r
		}
		r := run(i)
		if r.Status == http.StatusTooManyRequests || r.Error == "rate_limited" {
			mu.Lock()
			if limited == nil {
				limited = make(map[string]struct{}, 2)
			}
			for _, address := range [2]string{raw, r.Final} {
				if host := batchHostname(address); host != "" {
					limited[host] = struct{}{}
				}
			}
			mu.Unlock()
		}
		return r
	}
}

// Refill free slots without waiting for a whole wave. Backpressure limits
// pending pages (including completed results) behind a slow earlier URL.
func ordered(life *lifetime, count, jobs int, capacity func() int, run func(int) result, emit func(int, result)) {
	if jobs == 1 {
		for i := 0; i < count; i++ {
			if !life.admit(nil) {
				return
			}
			r := run(i)
			if !life.admit(nil) {
				return
			}
			emit(i, r)
		}
		return
	}
	type item struct {
		i int
		r result
	}
	done := make(chan item, jobs)
	pending := make(map[int]result)
	next, head, running := 0, 0, 0
	for head < count {
		if !life.admit(nil) {
			pending = nil
			for ; running > 0; running-- {
				<-done
			}
			return
		}
		active := max(1, min(jobs, capacity()))
		for next < count && running < active && next-head < 2*jobs && life.admit(nil) {
			go func(i int) { done <- item{i, run(i)} }(next)
			running++
			next++
		}
		if running == 0 {
			return
		}
		v := <-done
		running--
		pending[v.i] = v.r
		for {
			r, ok := pending[head]
			if !ok || !life.admit(nil) {
				break
			}
			emit(head, r)
			delete(pending, head)
			head++
		}
	}
}
