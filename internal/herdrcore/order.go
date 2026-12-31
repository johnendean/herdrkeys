package herdrcore

// The order the window lists agents in, which is the order the keys take (ADR
// 0026).
//
// The window does not say what that order is: `herdr-app ls` answers in
// spaces, then tabs, whichever sort is chosen. So it is worked out here, by
// the rules of the window's own sidebar (mods/sheet-side/agents.js in
// herdr-app 0.1.21), from the sort it saved and what herdr-core knows.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"github.com/johnendean/herdrkeys/internal/model"
)

// Sort is how the window sorts its agents.
type Sort string

const (
	Grouped  Sort = "grouped"  // by space, then tab
	Priority Sort = "priority" // whoever needs you most first
)

// pinnedLabel is where the app records that an agent is pinned to the top.
const pinnedLabel = "herdr.pinned"

// AppHome is the app's folder, `~/.config/herdr-app` on every platform unless
// HERDR_APP_HOME picks another.
func AppHome() string {
	if dir := os.Getenv("HERDR_APP_HOME"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "herdr-app")
}

// readSort is the sort the window saved in its home. Anything but grouped,
// and nothing at all, is Priority, as it is to the window. The error is a file
// that cannot be read, with Grouped: the order `ls` gives.
func readSort(home string) (Sort, error) {
	raw, err := os.ReadFile(filepath.Join(home, "shared.json"))
	if err != nil {
		return Grouped, err
	}
	var shared map[string]json.RawMessage
	if err := json.Unmarshal(raw, &shared); err != nil {
		return Grouped, err
	}
	var chosen string
	if json.Unmarshal(shared["agents.sort"], &chosen) == nil && Sort(chosen) == Grouped {
		return Grouped, nil
	}
	return Priority, nil
}

// change is when an agent last changed what it is doing.
type change struct {
	state model.AgentState
	at    uint64 // ms since the epoch, by herdr-core's clock
	seq   uint64 // breaks a tie
}

// stamp notes when t last changed what it is doing. Done and idle count as
// one: looking at a finished agent is not the agent doing anything.
func (v *view) stamp(t Terminal) {
	now := agentState(t)
	if now == model.Done {
		now = model.Idle
	}
	if was, ok := v.changed[t.Address]; ok && was.state == now {
		return
	}
	v.changed[t.Address] = change{now, t.StatusMS, v.seq}
}

// urgency ranks states as the window does.
func urgency(s model.AgentState) int {
	switch s {
	case model.Blocked:
		return 4
	case model.Done:
		return 3
	case model.Working:
		return 2
	case model.Idle:
		return 1
	}
	return 0
}

// keyHolder is the agent whose key stands for the one at address: itself,
// unless it is a sub-agent, which the window lists under its parent. A pinned
// one has a row, and so a key, of its own.
func (v *view) keyHolder(address string) string {
	holder := address
	t := v.terminals[address]
	// Bounded, so that no chain of parents, however odd, can hang the daemon.
	for range len(v.terminals) {
		if holder == address && t.Labels[pinnedLabel] != "" {
			return address
		}
		parent, ok := v.terminals[t.Parent]
		if !ok {
			break
		}
		if parent.isAgent() {
			holder = parent.Address
			if parent.Labels[pinnedLabel] != "" {
				break
			}
		}
		t = parent
	}
	return holder
}

// helpers is every sub-agent's state, by the agent whose key stands for it.
// One that is done reports to its parent, and is no news of its own.
func (v *view) helpers() map[string][]model.AgentState {
	out := map[string][]model.AgentState{}
	for address, t := range v.terminals {
		if !t.isAgent() {
			continue
		}
		if holder := v.keyHolder(address); holder != address {
			s := agentState(t)
			if s == model.Done {
				s = model.Idle
			}
			out[holder] = append(out[holder], s)
		}
	}
	return out
}

// shownState is what an agent's key says: what it is doing, or that it wants
// you when one of its sub-agents does, since those have no key to say so.
func shownState(t Terminal, helpers []model.AgentState) model.AgentState {
	for _, s := range helpers {
		if s == model.Blocked {
			return model.Blocked
		}
	}
	return agentState(t)
}

// ranks is how urgent each agent is to Priority: as urgent as it or any
// sub-agent below it, a pinned one included.
func (v *view) ranks() map[string]int {
	rank := map[string]int{}
	for address, t := range v.terminals {
		if !t.isAgent() {
			continue
		}
		s := agentState(t)
		rank[address] = max(rank[address], urgency(s))
		if s == model.Done {
			s = model.Idle // its own row's news, not its parent's
		}
		for range len(v.terminals) { // bounded, as in keyHolder
			parent, ok := v.terminals[t.Parent]
			if !ok {
				break
			}
			rank[parent.Address] = max(rank[parent.Address], urgency(s))
			t = parent
		}
	}
	return rank
}

// ordered is the address of every agent with a key, in the order the window
// lists them. An agent the window did not list goes after those it did, in
// address order; with no window, that is all of them.
func (v *view) ordered(w window) []string {
	place := map[string]int{}
	for i, address := range w.order {
		if _, ok := place[address]; !ok {
			place[address] = i
		}
	}
	var out []string
	for address, t := range v.terminals {
		if t.isAgent() && v.keyHolder(address) == address {
			out = append(out, address)
		}
	}
	rank := v.ranks()
	pinned := func(address string) bool { return v.terminals[address].Labels[pinnedLabel] != "" }
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		pa, aListed := place[a]
		pb, bListed := place[b]
		if len(place) > 0 && aListed != bListed {
			return aListed
		}
		if pinned(a) != pinned(b) {
			return pinned(a)
		}
		if w.sort == Priority {
			if rank[a] != rank[b] {
				return rank[a] > rank[b]
			}
			ca, cb := v.changed[a], v.changed[b]
			if ca.at != cb.at {
				return ca.at > cb.at
			}
			if ca.seq != cb.seq {
				return ca.seq > cb.seq
			}
		}
		if aListed && bListed {
			return pa < pb
		}
		return addressLess(a, b)
	})
	return out
}
