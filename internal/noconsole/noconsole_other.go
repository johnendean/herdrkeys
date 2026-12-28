//go:build !windows

package noconsole

import "os/exec"

// Set does nothing: only Windows opens a window for a program's console.
func Set(*exec.Cmd) {}
