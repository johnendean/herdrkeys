package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The installed binary's folder on the user's PATH (ADR 0024). On Windows the
// folder is herdrkeys' own, which nothing else puts there, so install adds it
// and uninstall takes it out. Elsewhere it is ~/.local/bin, which is shared
// and the shell's profile's to set.

func onPath(dir string) bool {
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if entry != "" && samePath(entry, dir) {
			return true
		}
	}
	return false
}

// ownsFolder is whether dest's folder is herdrkeys' to add to PATH and take
// out: not one HERDRKEYS_INSTALL_DIR chose, which may hold other programs.
func ownsFolder() bool {
	return managesPath && os.Getenv("HERDRKEYS_INSTALL_DIR") == ""
}

// joinPath has dest's folder on PATH if it can, and says what is left to do.
// Failing is not the install's failure: the full path still works.
func joinPath(dest string, stdout io.Writer) {
	dir := filepath.Dir(dest)
	if onPath(dir) {
		return
	}
	if ownsFolder() {
		err := addToUserPath(dir)
		if err == nil {
			fmt.Fprintf(stdout, "herdrkeys: %s is on your PATH; open a new terminal to run herdrkeys by name\n", dir)
			return
		}
		fmt.Fprintln(stdout, "herdrkeys: cannot add to your PATH:", err)
	}
	fmt.Fprintf(stdout, "herdrkeys: %s is not on your PATH; run it by its full path, or add the folder\n", dir)
}

// leavePath undoes joinPath.
func leavePath(dest string, stdout io.Writer) {
	if !ownsFolder() {
		return
	}
	dir := filepath.Dir(dest)
	if err := removeFromUserPath(dir); err != nil {
		fmt.Fprintf(stdout, "herdrkeys: cannot take %s off your PATH: %v\n", dir, err)
	}
}

// withEntry is a Windows PATH value with dir at its end, or as it was if dir
// is already there.
func withEntry(value, dir string, expand func(string) string) string {
	for _, entry := range strings.Split(value, ";") {
		if sameEntry(entry, dir, expand) {
			return value
		}
	}
	if value == "" || strings.HasSuffix(value, ";") {
		return value + dir
	}
	return value + ";" + dir
}

// withoutEntry is a Windows PATH value with dir taken out and every other
// entry as it was written.
func withoutEntry(value, dir string, expand func(string) string) string {
	var kept []string
	for _, entry := range strings.Split(value, ";") {
		if !sameEntry(entry, dir, expand) {
			kept = append(kept, entry)
		}
	}
	return strings.Join(kept, ";")
}

// sameEntry compares as Windows does: whatever the case, quoted or not, with
// or without a trailing backslash, and with %VARIABLES% filled in.
func sameEntry(entry, dir string, expand func(string) string) bool {
	plain := func(s string) string {
		return strings.TrimRight(strings.Trim(strings.TrimSpace(s), `"`), `\/`)
	}
	return strings.EqualFold(plain(expand(entry)), plain(dir))
}
