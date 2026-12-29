package main

import "os"

// Merge after flag parsing so --require-proxy=false cannot relax host policy.
// The normal worker receives the effective setting through its private job pipe.
func (j *job) applyProxyPolicy() string {
	switch os.Getenv("YIAN_REQUIRE_PROXY") {
	case "", "0":
	case "1":
		j.RequireProxy = true
	default:
		return "YIAN_REQUIRE_PROXY must be 0, 1 or empty"
	}
	if j.RequireProxy && j.Local {
		return "--local cannot be combined with --require-proxy or YIAN_REQUIRE_PROXY=1"
	}
	return ""
}
