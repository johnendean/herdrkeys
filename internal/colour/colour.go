// Package colour gives each project a colour of its own, the way herdrcolor
// does for the Herdr TUI's sidebar, so a project wears the same colour on the
// keys as it did there (ADR 0023).
//
// The Herdr desktop app exposes no colour for a space, so the colour is
// derived from the project rather than read from anywhere. The rule is
// herdrcolor's, ported exactly: the project is the last name in the agent's
// folder; SHA-256 of that name picks a preferred colour from six; and where
// projects on screen together would share one, the later in name order walks
// forward to the next free colour.
package colour

import (
	"crypto/sha256"
	"encoding/binary"
	"sort"
	"strings"
)

// Palette is herdrcolor's: Catppuccin Mocha's red, peach, green, blue, mauve
// and teal. Six is about as many hues as stay distinguishable at a glance.
var Palette = [...]string{"#f38ba8", "#fab387", "#a6e3a1", "#89b4fa", "#cba6f7", "#94e2d5"}

// Project is the project an agent in cwd is working on: the last name in the
// folder, or "" for none. The name rather than the path, so a repository
// keeps its colour wherever it is checked out. Either separator counts, so a
// Windows folder reads the same on any machine.
func Project(cwd string) string {
	trimmed := strings.TrimRight(cwd, `/\`)
	if i := strings.LastIndexAny(trimmed, `/\`); i >= 0 {
		trimmed = trimmed[i+1:]
	}
	if strings.HasSuffix(trimmed, ":") { // a bare drive, C:\
		return ""
	}
	return trimmed
}

// preferred is the palette index a project hashes to.
func preferred(project string) int {
	sum := sha256.Sum256([]byte(project))
	return int(binary.BigEndian.Uint64(sum[:8]) % uint64(len(Palette)))
}

// Assign is a colour for each project, distinct where six colours allow.
//
// A project keeps its hashed colour unless one before it in name order holds
// it; then it takes the next free one. So the same set of projects always
// gets the same colours, however they started -- and a colour can change
// when a colliding project comes or goes, because a colour is only useful if
// it tells two projects apart. Past six, the extras keep their hashed colour
// and share.
func Assign(projects []string) map[string]string {
	names := append([]string(nil), projects...)
	sort.Strings(names)
	out := map[string]string{}
	taken := map[int]bool{}
	for _, name := range names {
		if _, done := out[name]; done || name == "" {
			continue
		}
		first := preferred(name)
		slot := first
		for step := range len(Palette) {
			if candidate := (first + step) % len(Palette); !taken[candidate] {
				slot = candidate
				break
			}
		}
		taken[slot] = true
		out[name] = Palette[slot]
	}
	return out
}
