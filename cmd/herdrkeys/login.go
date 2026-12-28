package main

import "io"

// loginItem starts the installed daemon at login, the platform's own way
// (ADR 0024). It runs `herdrkeys start`, as the TUI's startup hook did: one
// start, idempotent, taking over from any older build.
type loginItem interface {
	// register makes dest start at login, replacing any earlier
	// registration.
	register(dest string, stdout io.Writer) error
	// unregister undoes register. Not registered is no error.
	unregister() error
	registered() bool
	// startsNow is whether register has already started the daemon, so
	// install must not start a second one racing it for the lock.
	startsNow() bool
	// startedThis is whether the login item is what ran this process.
	startedThis() bool
	describe() string
}

var login loginItem = platformLogin{}
