package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"
)

type dialFunc func(context.Context, string, string) (net.Conn, error)

// One resolver result, only numeric destinations. Keep at most two dials in
// flight. The other address family starts on primary failure or after delay.
func dialChecked(ctx context.Context, network, port string, ips []netip.Addr, local bool, dial dialFunc, delay time.Duration) (net.Conn, error) {
	var primary, fallback []netip.Addr
	for _, ip := range ips {
		ip = ip.Unmap()
		if !allowed(ip, local) {
			continue
		}
		if len(primary) == 0 || ip.Is4() == primary[0].Is4() {
			primary = append(primary, ip)
		} else {
			fallback = append(fallback, ip)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	serial := func(list []netip.Addr) (net.Conn, error) {
		last := errors.New("destination blocked by network policy")
		for _, ip := range list {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			c, e := dial(ctx, network, net.JoinHostPort(ip.String(), port))
			if e == nil {
				return c, nil
			}
			last = e
		}
		return nil, last
	}
	if len(fallback) == 0 {
		return serial(primary)
	}
	type outcome struct {
		c   net.Conn
		err error
	}
	done := make(chan outcome)
	race := func(list []netip.Addr) {
		c, err := serial(list)
		select {
		case done <- outcome{c, err}:
		case <-ctx.Done():
			if c != nil {
				c.Close()
			}
		}
	}
	go race(primary)
	timer := time.NewTimer(delay)
	defer timer.Stop()
	tick := timer.C
	var first error
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-tick:
			tick = nil
			go race(fallback)
		case r := <-done:
			if r.err == nil {
				return r.c, nil
			}
			if first != nil {
				return nil, first
			}
			first = r.err
			if tick != nil {
				tick = nil
				go race(fallback)
			}
		}
	}
}
