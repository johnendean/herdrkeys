package host

import "testing"

// tree is a process table from (pid, ppid, command) rows.
func tree(rows ...any) map[int]process {
	out := map[int]process{}
	for i := 0; i < len(rows); i += 3 {
		out[rows[i].(int)] = process{rows[i+1].(int), rows[i+2].(string)}
	}
	return out
}

func TestTheDesktopAppIsNotTheTerminalHostingTheTUI(t *testing.T) {
	// Herdr's desktop app runs a `herdr-core connect` of its own. Taken for a
	// TUI client, it made every press raise Herdr.app instead of the terminal
	// the agent was in -- and it has the lower pid, so it is tried first.
	rows := tree(
		33582, 1, "/Applications/Herdr.app/Contents/MacOS/Herdr",
		33649, 33582, "/Users/john/.local/bin/herdr-core connect",
		58676, 1, "/Users/john/.local/bin/herdr server",
		83776, 1, "/Users/john/.local/bin/herdr-core --hc-launchd /tmp/hc-launchd-83770/ready",
		83987, 83776, "/Users/john/.local/share/herdr-core/active/Herdr Core.app/Contents/MacOS/herdr-core hold --socket /x.sock",
		77538, 1, "/Users/john/Library/Application Support/iTerm2/iTermServer-3.7.7 /Users/john/Library/Application Support/iTerm2/iterm2-daemon-1.socket",
		77541, 77538, "/usr/bin/login -fpl john /Applications/iTerm.app/Contents/MacOS/ShellLauncher --launch_shell",
		77542, 77541, "-zsh",
		77710, 77542, "herdr",
	)
	if got := hostApp(rows); got != "/Applications/iTerm.app" {
		t.Fatalf("got %q", got)
	}
}

func TestOnlyTheDesktopAppRunningIsNoAnswer(t *testing.T) {
	rows := tree(
		33582, 1, "/Applications/Herdr.app/Contents/MacOS/Herdr",
		33649, 33582, "/Users/john/.local/bin/herdr-core connect",
	)
	if got := hostApp(rows); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestAClientStartedByPathOrWithOptionsIsStillAClient(t *testing.T) {
	rows := tree(
		3, 2, "/Users/john/.local/bin/herdr --session work",
		2, 1, "/Applications/Ghostty.app/Contents/MacOS/ghostty",
	)
	if got := hostApp(rows); got != "/Applications/Ghostty.app" {
		t.Fatalf("got %q", got)
	}
}

func TestNoClientMeansNoAnswer(t *testing.T) {
	if got := hostApp(tree(5, 1, "/Users/john/.local/bin/herdr server")); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestOnlyAProgramNamedHerdrIsAClient(t *testing.T) {
	for command, want := range map[string]bool{
		"herdr":                   true,
		"/opt/homebrew/bin/herdr": true,
		"herdr --session work":    true,
		"herdr server":            false,
		"/Users/john/.local/bin/herdr-core connect":    false,
		"/Applications/Herdr.app/Contents/MacOS/Herdr": false,
		"vim notes-on-herdr":                           false,
		"":                                             false,
	} {
		if got := isTUIClient(command); got != want {
			t.Errorf("%q: got %v", command, got)
		}
	}
}
