// Package plans is the plans whose usage the CN001's strip can show (ADR
// 0020).
//
// A plan is a name, the logo its key wears and the colour behind it, and how
// to ask for its usage. Adding one is adding a source package, an SVG in
// assets/logos named after it (then rerunning scripts/bake_logos.py), and an
// entry here.
package plans

import (
	"github.com/johnendean/herdrkeys/internal/copilot"
	"github.com/johnendean/herdrkeys/internal/usage"
)

// Plan is one plan the strip can show.
type Plan struct {
	Name   string
	Colour [3]uint8 // the brand's, behind the white logo
	Ask    func() (usage.Usage, error)
}

// Known is every plan, by name. Each Ask looks its source up when called, so
// a test can stand in for it.
var Known = map[string]Plan{
	"claude":  {"claude", [3]uint8{0xD9, 0x77, 0x57}, func() (usage.Usage, error) { return usage.Current() }},
	"copilot": {"copilot", [3]uint8{0x18, 0x17, 0x17}, func() (usage.Usage, error) { return copilot.Current() }},
}

// Default is the plans shown with none configured, in order.
var Default = []string{"claude", "copilot"}

// Names is every known plan's name, in Default's order, for messages.
func Names() []string { return append([]string(nil), Default...) }
