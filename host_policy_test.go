package main

import (
	"strings"
	"testing"
)

func TestHostProxyPolicy(t *testing.T) {
	for _, value := range []string{"", "0", "1", "true", " 1", "private-config"} {
		t.Setenv("YIAN_REQUIRE_PROXY", value)
		for _, cli := range []bool{false, true} {
			for _, local := range []bool{false, true} {
				j := job{RequireProxy: cli, Local: local}
				msg := j.applyProxyPolicy()
				required := cli || value == "1"
				invalid := value != "" && value != "0" && value != "1"
				if (msg != "") != (invalid || local && required) || j.RequireProxy != required || strings.Contains(msg, "private-config") {
					t.Fatalf("CLI=%t local=%t required=%t invalid=%t: %q", cli, local, required, invalid, msg)
				}
			}
		}
	}
}
