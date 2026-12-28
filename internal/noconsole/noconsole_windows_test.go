package noconsole

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

const ask = "HERDRKEYS_TEST_CONSOLE_WINDOW"

// TestMain lets this binary be the program started: asked, it says whether it
// has a console window.
func TestMain(m *testing.M) {
	if os.Getenv(ask) != "" {
		window, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		if window != 0 {
			os.Stdout.WriteString("window")
		} else {
			os.Stdout.WriteString("none")
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestAProgramStartsWithNoConsoleWindow(t *testing.T) {
	run := func(set func(*exec.Cmd)) string {
		t.Helper()
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), ask+"=1")
		set(cmd)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	// What Windows does for a daemon's child otherwise, to show that the
	// question can tell the two apart.
	if got := run(func(cmd *exec.Cmd) {
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	}); got != "window" {
		t.Fatalf("a new console: %q", got)
	}
	if got := run(Set); got != "none" {
		t.Fatalf("with Set: %q", got)
	}
}
