package main

import (
	"strings"
	"testing"
)

func TestTheLaunchAgentStartsTheInstalledBinaryAndLetsItRun(t *testing.T) {
	p := agentPlist("/Users/a & b/.local/bin/herdrkeys")
	for _, want := range []string{
		"<string>dev.herdrkeys</string>",
		"<string>/Users/a &amp; b/.local/bin/herdrkeys</string>\n\t\t<string>start</string>",
		"<key>RunAtLoad</key>\n\t<true/>",
		// start detaches the daemon and exits; launchd must not take the
		// daemon down with it.
		"<key>AbandonProcessGroup</key>\n\t<true/>",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %q in\n%s", want, p)
		}
	}
	if strings.Contains(p, "KeepAlive") {
		t.Error("start exits at once; KeepAlive would run it again and again")
	}
}
