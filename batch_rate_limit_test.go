package main

import (
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestBatchRateLimitSerial(t *testing.T) {
	urls := []string{
		"https://Éxample.test./entry",
		"http://xn--xample-9ua.test:8080/skip?private=value#fragment",
		"https://LIMITED.test/skip",
		"https://other.test/read",
		"invalid",
	}
	started := []int{}
	rows := []result{}
	// An unreadable HTTP response can carry status 429 and error "load".
	run := stopOnRateLimit(urls, job{Mode: "static", WantOutline: true}, func(i int) result {
		started = append(started, i)
		if i == 0 {
			return result{Status: http.StatusTooManyRequests, Error: "load", Final: "https://limited.test./retry"}
		}
		if i == 4 {
			return result{Error: "url"}
		}
		return result{OK: true}
	})
	ordered(nil, len(urls), 1, nil, run, func(i int, r result) {
		if i != len(rows) {
			t.Errorf("unexpected output index %d", i)
		}
		rows = append(rows, r)
	})
	if !slices.Equal(started, []int{0, 3, 4}) || len(rows) != len(urls) {
		t.Fatalf("started %v, emitted %d rows", started, len(rows))
	}
	if rows[0].Status != 429 || rows[0].Error != "load" || !rows[3].OK || rows[4].Error != "url" {
		t.Fatalf("original navigation results changed: %+v", rows)
	}
	for i, expectedURL := range []string{"http://xn--xample-9ua.test:8080/skip", urls[2]} {
		r := rows[i+1]
		if r.OK || r.Status != 0 || r.Requests != 0 || r.Error != "skipped" || r.Detail != "rate_limited" ||
			r.Mode != "static" || r.URL != expectedURL {
			t.Fatalf("unexpected skipped row: %+v", r)
		}
	}
	fresh := stopOnRateLimit(urls, job{}, func(int) result { return result{OK: true} })
	if !fresh(1).OK {
		t.Fatal("rate limit leaked into another batch")
	}
}

func TestBatchRateLimitParallel(t *testing.T) {
	urls := []string{
		"http://same.test/slow",
		"http://same.test/limited",
		"http://same.test/skip",
		"http://other.test/continue",
		"http://same.test/also-skip",
	}
	slowStarted := make(chan struct{})
	otherStarted := make(chan struct{})
	started := make(chan int, len(urls))
	await := func(c <-chan struct{}) bool {
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-c:
			return true
		case <-timer.C:
			return false
		}
	}
	run := stopOnRateLimit(urls, job{Mode: "static"}, func(i int) result {
		started <- i
		switch i {
		case 0:
			close(slowStarted)
			if !await(otherStarted) {
				t.Error("other host failed to start before the slow head completed")
			}
		case 1:
			if !await(slowStarted) {
				t.Error("same host pages did not run concurrently")
			}
			return result{Status: http.StatusTooManyRequests, Error: "rate_limited"}
		case 3:
			close(otherStarted)
		}
		return result{OK: true}
	})
	rows := []result{}
	ordered(nil, len(urls), 2, func() int { return 2 }, run, func(i int, r result) {
		if i != len(rows) {
			t.Errorf("unexpected output index %d", i)
		}
		rows = append(rows, r)
	})
	close(started)
	var indices []int
	for i := range started {
		indices = append(indices, i)
	}
	slices.Sort(indices)
	if !slices.Equal(indices, []int{0, 1, 3}) || len(rows) != len(urls) {
		t.Fatalf("started %v, emitted %d rows", started, len(rows))
	}
	if !rows[0].OK || rows[1].Status != 429 || rows[2].Error != "skipped" || !rows[3].OK || rows[4].Error != "skipped" {
		t.Fatalf("unexpected parallel rows: %+v", rows)
	}
}
