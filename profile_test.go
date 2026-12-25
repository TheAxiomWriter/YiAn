package main

import (
	"os"
	"testing"
)

func TestProfileDefaults(t *testing.T) {
	t.Setenv("YIAN_PROFILE", "")
	before := os.Args
	t.Cleanup(func() { os.Args = before })
	for _, tc := range []struct {
		name, preset    string
		static, dynamic int
	}{
		{"yian", "muse", 1, 1},
		{"yian-muse", "muse", 1, 1},
		{"yian-gemini", "gemini", 2, 1},
		{"yian-dot", "dot", 3, 2},
	} {
		os.Args = []string{"/bin/" + tc.name}
		got := defaultProfile()
		p := profiles[got]
		if got != tc.preset || p.jobs != tc.static || p.jsJobs != tc.dynamic {
			t.Fatalf("%s selected %s with %+v", tc.name, got, p)
		}
	}
	t.Setenv("YIAN_PROFILE", "muse")
	if defaultProfile() != "muse" {
		t.Fatal("YIAN_PROFILE must override the executable name")
	}
}
