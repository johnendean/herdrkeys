package noconsole

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Set gives cmd a console with no window. Not HideWindow, which also hides
// the first window of a program that has one of its own, as herdr-app does.
func Set(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
