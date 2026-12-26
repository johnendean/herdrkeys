package main

import (
	"strings"
	"testing"

	"github.com/johnendean/herdrkeys/internal/instance"
)

func TestTypingReportIsTheDaemonsOwnAnswer(t *testing.T) {
	yes, no := true, false
	for name, c := range map[string]struct {
		canType  *bool
		up, warn bool
	}{
		"allowed":                {&yes, true, false},
		"not allowed":            {&no, true, true},
		"an older daemon":        {nil, true, false},
		"no daemon to answer it": {&no, false, false},
	} {
		got := typingReport(instance.Info{Path: "/bin/herdrkeys", CanType: c.canType}, c.up)
		if (got != "") != c.warn {
			t.Errorf("%s: got %q", name, got)
		}
		if c.warn && !strings.Contains(got, "/bin/herdrkeys") {
			t.Errorf("%s: does not name the daemon's binary: %q", name, got)
		}
	}
}
