// Package herdrcore talks to the Herdr desktop app (ADR 0023): herdr-core
// for what every agent is doing, and the app's window for which one has
// focus, the order it lists them in, and focusing one.
//
// It answers in the TUI's terms -- panes, snapshots and pane events from
// package state -- so the daemon, which was written against the TUI, folds
// it unchanged. A terminal's address (`t7`) stands in for a pane ID.
package herdrcore

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/johnendean/herdrkeys/internal/colour"
	"github.com/johnendean/herdrkeys/internal/model"
	"github.com/johnendean/herdrkeys/internal/state"
)

// Status is a program's own word for what it is doing (OSC 7501).
type Status struct {
	App   string `json:"app"`
	State string `json:"state"` // idle, working, done, blocked or error
	Kind  string `json:"kind"`  // permission, question or auth, when blocked
}

// Foreground is what runs in a terminal now, and where.
type Foreground struct {
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}

// Terminal is the part of herdr-core's terminal herdrkeys reads.
type Terminal struct {
	Address    string            `json:"address"`
	Cwd        string            `json:"cwd"`
	State      string            `json:"state"` // live or finished
	Status     *Status           `json:"status"`
	StatusMS   uint64            `json:"status_ms"` // when that state last changed
	Parent     string            `json:"parent"`    // the terminal that started it, or ""
	Turn       uint64            `json:"turn"`
	Labels     map[string]string `json:"labels"`
	Foreground *Foreground       `json:"foreground"`
}

// seenLabel is where the app records how far you have looked at a terminal:
// the turn it was on when you last did. A turn past it finished unseen.
const seenLabel = "herdr.seen"

// agentState is the TUI's state for a terminal's status.
//
// The TUI's done means finished and not yet looked at, so a finished turn
// reads as done only while its turn is past the one you last saw; once seen
// it is idle, as it is in the TUI. herdr-core has an error state the TUI
// lacks; it wants you as much as blocked does.
func agentState(t Terminal) model.AgentState {
	if t.Status == nil {
		return model.Unknown
	}
	switch t.Status.State {
	case "working":
		return model.Working
	case "blocked", "error":
		return model.Blocked
	case "done", "idle":
		seen, _ := strconv.ParseUint(t.Labels[seenLabel], 10, 64)
		if t.Turn > seen {
			return model.Done
		}
		return model.Idle
	}
	return model.Unknown
}

// isAgent is whether a live terminal has a program reporting status in it.
func (t Terminal) isAgent() bool {
	return t.State != "finished" && t.Status != nil && t.Status.App != ""
}

// cwd is where the program is working: the foreground's folder, which follows
// a cd, or failing that the one the terminal started in.
func (t Terminal) cwd() string {
	if t.Foreground != nil && t.Foreground.Cwd != "" {
		return t.Foreground.Cwd
	}
	return t.Cwd
}

// view is what is known of herdr-core's terminals, kept by the event stream.
type view struct {
	terminals map[string]Terminal
	revision  map[string]uint64 // the seq of the last fact about each
	changed   map[string]change // when each last changed what it is doing
	seq       uint64            // the newest seq seen
}

func newView() *view {
	return &view{terminals: map[string]Terminal{}, revision: map[string]uint64{}, changed: map[string]change{}}
}

// reset takes a snapshot of terminals as truth, as of seq.
func (v *view) reset(terminals []Terminal, seq uint64) {
	v.terminals = map[string]Terminal{}
	v.revision = map[string]uint64{}
	v.seq = max(v.seq, seq)
	was := v.changed
	v.changed = map[string]change{}
	for _, t := range terminals {
		if t.Address != "" && t.State != "finished" {
			v.terminals[t.Address] = t
			v.revision[t.Address] = v.seq
			if c, ok := was[t.Address]; ok {
				v.changed[t.Address] = c
			}
			v.stamp(t)
		}
	}
}

// eventParams is one `event` notification's params.
type eventParams struct {
	Type     string          `json:"type"`
	Terminal string          `json:"terminal"`
	Seq      uint64          `json:"seq"`
	Data     json.RawMessage `json:"data"`
}

// apply folds one event. It returns the terminal it changed and whether that
// terminal is gone; "" for an event that changes nothing herdrkeys shows.
func (v *view) apply(e eventParams) (address string, gone bool) {
	if e.Seq != 0 && e.Seq <= v.seq {
		return "", false // already folded into a snapshot
	}
	v.seq = max(v.seq, e.Seq)
	address = e.Terminal
	switch e.Type {
	case "created", "restarted":
		var t Terminal
		if json.Unmarshal(e.Data, &t) != nil {
			return "", false
		}
		if t.Address == "" {
			t.Address = address
		}
		if t.Address == "" || t.State == "finished" {
			return "", false
		}
		v.terminals[t.Address] = t
		v.revision[t.Address] = v.seq
		v.stamp(t)
		return t.Address, false
	case "finished", "lost", "removed":
		if _, ok := v.terminals[address]; !ok {
			return "", false
		}
		delete(v.terminals, address)
		delete(v.revision, address)
		delete(v.changed, address)
		return address, true
	}
	t, ok := v.terminals[address]
	if !ok {
		return "", false
	}
	switch e.Type {
	case "status":
		var d struct {
			Status   *Status `json:"status"`
			StatusMS uint64  `json:"status_ms"`
		}
		if json.Unmarshal(e.Data, &d) != nil {
			return "", false
		}
		// The turn goes up each time the status leaves working, but its
		// event comes just after the status's; taken at its word now, a
		// finished turn does not read as already seen in between.
		if t.Status != nil && t.Status.State == "working" && (d.Status == nil || d.Status.State != "working") {
			t.Turn++
		}
		t.Status, t.StatusMS = d.Status, d.StatusMS
	case "turn":
		var d struct {
			Turn uint64 `json:"turn"`
		}
		if json.Unmarshal(e.Data, &d) != nil {
			return "", false
		}
		t.Turn = d.Turn
	case "labels":
		var d struct {
			Labels map[string]string `json:"labels"`
		}
		if json.Unmarshal(e.Data, &d) != nil {
			return "", false
		}
		t.Labels = d.Labels
	case "foreground":
		var f Foreground
		if json.Unmarshal(e.Data, &f) != nil {
			return "", false
		}
		t.Foreground = &f
	default:
		return "", false // size, title, keep, doc: nothing a key shows
	}
	v.terminals[address] = t
	v.revision[address] = v.seq
	v.stamp(t)
	return address, false
}

// colours is the colour of every agent's project, assigned together so that
// projects on screen at once tell themselves apart.
func (v *view) colours() map[string]string {
	var projects []string
	for _, t := range v.terminals {
		if t.isAgent() {
			projects = append(projects, colour.Project(t.cwd()))
		}
	}
	return colour.Assign(projects)
}

// pane is a terminal as the TUI would describe its pane. A sub-agent is a
// pane without an agent: the key is its parent's.
func (v *view) pane(t Terminal, colours map[string]string, helpers map[string][]model.AgentState, focused string) state.Pane {
	p := state.Pane{
		PaneID:      t.Address,
		Revision:    float64(v.revision[t.Address]),
		Cwd:         t.cwd(),
		AgentStatus: string(shownState(t, helpers[t.Address])),
		Focused:     t.Address == focused,
	}
	if t.isAgent() && v.keyHolder(t.Address) == t.Address {
		app := t.Status.App
		p.Agent = &app
		if c := colours[colour.Project(p.Cwd)]; c != "" {
			p.Tokens, _ = json.Marshal(map[string]string{"color": c})
		}
	}
	return p
}

// focus is the terminal whose key shows the window's focus: a sub-agent's is
// its parent's.
func (v *view) focus(w window) string {
	if t, ok := v.terminals[w.focused]; ok && t.isAgent() {
		return v.keyHolder(w.focused)
	}
	return w.focused
}

// agents is every agent with a key, in the window's order, as the TUI's
// agent.list rows.
func (v *view) agents(w window) []state.Pane {
	colours, helpers, focused := v.colours(), v.helpers(), v.focus(w)
	var rows []state.Pane
	for _, address := range v.ordered(w) {
		rows = append(rows, v.pane(v.terminals[address], colours, helpers, focused))
	}
	return rows
}

// snapshot is every live terminal as a TUI snapshot, agents in order.
func (v *view) snapshot(w window) state.Snapshot {
	colours, helpers, focused := v.colours(), v.helpers(), v.focus(w)
	s := state.Snapshot{}
	for _, t := range v.terminals {
		s.Panes = append(s.Panes, v.pane(t, colours, helpers, focused))
	}
	sort.Slice(s.Panes, func(i, j int) bool { return addressLess(s.Panes[i].PaneID, s.Panes[j].PaneID) })
	if _, ok := v.terminals[focused]; ok {
		s.FocusedPaneID = &focused
	}
	agents := v.agents(w)
	if agents == nil {
		agents = []state.Pane{}
	}
	s.Agents = &agents
	return s
}

// event is what the TUI would have sent for a change to address. News of a
// sub-agent is told as its parent's, whose key shows it.
func (v *view) event(address string, gone bool, w window) state.Event {
	if gone {
		return state.Event{Event: "pane_exited", Data: state.EventData{Type: "pane_exited", PaneID: address}}
	}
	if v.terminals[address].isAgent() {
		address = v.keyHolder(address)
	}
	p := v.pane(v.terminals[address], v.colours(), v.helpers(), v.focus(w))
	return state.Event{Event: "pane_updated", Data: state.EventData{Type: "pane_updated", Pane: &p}}
}

// addressLess orders t2 before t10, and anything not a bare `t<n>` -- a
// terminal on another machine, `box/t3` -- after those, by name.
func addressLess(a, b string) bool {
	na, aok := addressNumber(a)
	nb, bok := addressNumber(b)
	switch {
	case aok && bok:
		return na < nb
	case aok != bok:
		return aok
	}
	return a < b
}

func addressNumber(address string) (uint64, bool) {
	digits, ok := strings.CutPrefix(address, "t")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	return n, err == nil
}
