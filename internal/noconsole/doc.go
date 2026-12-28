// Package noconsole starts command-line programs without a console window.
//
// The daemon has no console, so Windows opens one, with a window, for each
// command-line program it starts, and it stays for as long as that runs. Every
// program the daemon starts must go through Set.
package noconsole
