package herdrcore

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/johnendean/herdrkeys/internal/model"
	"github.com/johnendean/herdrkeys/internal/state"
)

// at is an agent that has been in its state since ms.
func at(address, status string, ms uint64) Terminal {
	t := claude(address, "/"+address, status, 0, "0")
	t.StatusMS = ms
	if status == "done" {
		t.Turn = 1
	}
	return t
}

func childOf(t Terminal, parent string) Terminal {
	t.Parent = parent
	return t
}

func pinned(t Terminal) Terminal {
	labels := map[string]string{pinnedLabel: "1"}
	for k, v := range t.Labels {
		labels[k] = v
	}
	t.Labels = labels
	return t
}

func keys(v *view, w window) []string {
	var out []string
	for _, r := range v.agents(w) {
		out = append(out, r.PaneID)
	}
	return out
}

func want(t *testing.T, got []string, addresses ...string) {
	t.Helper()
	if !slices.Equal(got, addresses) {
		t.Fatalf("%v, want %v", got, addresses)
	}
}

var four = []string{"t1", "t2", "t3", "t4"}

func TestTheSortIsTheOneTheWindowSaved(t *testing.T) {
	for _, c := range []struct {
		file string
		want Sort
		ok   bool
	}{
		{`{"agents.sort": "grouped"}`, Grouped, true},
		{`{"agents.sort": "priority"}`, Priority, true},
		{`{"layout": "main"}`, Priority, true}, // nobody picked one: Herdr's default
		{`{"agents.sort": 3}`, Priority, true},
		{`{"agents.so`, Grouped, false},
		{``, Grouped, false},
	} {
		home := t.TempDir()
		if err := os.WriteFile(filepath.Join(home, "shared.json"), []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := readSort(home); got != c.want || (err == nil) != c.ok {
			t.Errorf("%q: %s %v", c.file, got, err)
		}
	}
	if got, err := readSort(t.TempDir()); got != Grouped || err == nil {
		t.Errorf("no file: %s %v", got, err)
	}
}

func TestPrioritySortsByNeedThenByTheLatestChange(t *testing.T) {
	v := newView()
	v.reset([]Terminal{
		at("t1", "idle", 10), at("t2", "working", 20), at("t3", "blocked", 5), at("t4", "working", 30), at("t5", "done", 1),
	}, 1)
	order := []string{"t1", "t2", "t3", "t4", "t5"}
	want(t, keys(v, window{order: order, sort: Priority}), "t3", "t5", "t4", "t2", "t1")
	want(t, keys(v, window{order: order, sort: Grouped}), order...)
	// Closed, the window's sort still stands: status is herdr-core's.
	want(t, keys(v, window{sort: Priority}), "t3", "t5", "t4", "t2", "t1")
}

func TestLookingAtAFinishedAgentIsNotAChange(t *testing.T) {
	v := newView()
	v.reset([]Terminal{at("t1", "idle", 50), at("t2", "working", 20)}, 1)
	w := window{order: []string{"t1", "t2"}, sort: Priority}
	v.apply(event(t, `{"data": {"status": {"app": "claude-code", "state": "done"}, "status_ms": 60}, "seq": 2, "terminal": "t2", "type": "status"}`))
	v.apply(event(t, `{"data": {"status": {"app": "claude-code", "state": "working"}, "status_ms": 70}, "seq": 3, "terminal": "t1", "type": "status"}`))
	want(t, keys(v, w), "t2", "t1")
	// Seen, it is idle, since it finished; its word turning idle later is no
	// change either.
	v.apply(event(t, `{"data": {"labels": {"herdr.seen": "1"}}, "seq": 4, "terminal": "t2", "type": "labels"}`))
	v.apply(event(t, `{"data": {"status": {"app": "claude-code", "state": "idle"}, "status_ms": 90}, "seq": 5, "terminal": "t2", "type": "status"}`))
	want(t, keys(v, w), "t1", "t2")
	if c := v.changed["t2"]; c.at != 60 {
		t.Fatalf("%+v: looking restamped it", c)
	}
	// Nor does a reconnect.
	idle := at("t2", "idle", 90)
	v.reset([]Terminal{at("t1", "working", 70), idle}, 9)
	if c := v.changed["t2"]; c.at != 60 {
		t.Fatalf("%+v: a reconnect restamped it", c)
	}
}

func TestPinnedAgentsComeFirstUnderEitherSort(t *testing.T) {
	v := newView()
	v.reset([]Terminal{at("t1", "blocked", 1), at("t2", "idle", 2), pinned(at("t3", "idle", 3)), pinned(at("t4", "working", 1))}, 1)
	want(t, keys(v, window{order: four, sort: Grouped}), "t3", "t4", "t1", "t2")
	want(t, keys(v, window{order: four, sort: Priority}), "t4", "t3", "t1", "t2")
	v.apply(event(t, `{"data": {"labels": {"herdr.pinned": ""}}, "seq": 2, "terminal": "t3", "type": "labels"}`))
	want(t, keys(v, window{order: four, sort: Grouped}), "t4", "t1", "t2", "t3")
}

func TestASubAgentsNewsIsItsParents(t *testing.T) {
	v := newView()
	v.reset([]Terminal{
		at("t1", "blocked", 1), at("t2", "working", 2),
		childOf(at("t3", "done", 3), "t2"), childOf(shell("t5"), "t2"), childOf(at("t4", "working", 4), "t5"),
	}, 1)
	w := window{order: four, sort: Priority, focused: "t4"}
	want(t, keys(v, w), "t1", "t2")
	rows := v.agents(w)
	if rows[1].AgentStatus != string(model.Working) || !rows[1].Focused {
		t.Fatalf("%+v: a finished sub-agent is no news, and focus on one is its parent's", rows[1])
	}

	st := state.New()
	st.ApplySnapshot(v.snapshot(w))
	v.apply(event(t, `{"data": {"status": {"app": "claude-code", "state": "blocked"}, "status_ms": 9}, "seq": 2, "terminal": "t4", "type": "status"}`))
	st.ApplyEvent(v.event("t4", false, w))
	panes := st.AgentPanes()
	if len(panes) != 2 || panes[1].PaneID != "t2" || panes[1].State != model.Blocked {
		t.Fatalf("%+v: a blocked sub-agent shows at once, on its parent's key", panes)
	}
	// As urgent as t1 now; t2 changed later.
	want(t, keys(v, w), "t2", "t1")
}

func TestASubAgentsOldNewsDoesNotUndoAPoll(t *testing.T) {
	for _, newer := range []string{
		`{"data": {"status": {"app": "claude-code", "state": "working"}}, "seq": 3, "terminal": "t2", "type": "status"}`,
		`{"data": {}, "seq": 3, "terminal": "t2", "type": "finished"}`,
	} {
		v := newView()
		v.reset([]Terminal{at("t1", "working", 1), childOf(at("t2", "working", 2), "t1")}, 1)
		w := window{order: four, sort: Priority}
		st := state.New()
		v.apply(event(t, `{"data": {"status": {"app": "claude-code", "state": "blocked"}}, "seq": 2, "terminal": "t2", "type": "status"}`))
		waiting := v.event("t2", false, w) // told, but not yet folded
		v.apply(event(t, newer))
		st.ApplyAgents(v.agents(w))
		st.ApplyEvent(waiting)
		if got := st.AgentPanes()[0].State; got != model.Working {
			t.Errorf("%s: the parent's key went back to %s", newer, got)
		}
	}
}

func TestAPinnedSubAgentHasAKeyOfItsOwn(t *testing.T) {
	v := newView()
	v.reset([]Terminal{at("t1", "working", 9), at("t2", "idle", 2), pinned(childOf(at("t3", "blocked", 3), "t2"))}, 1)
	w := window{order: four, sort: Priority}
	want(t, keys(v, w), "t3", "t2", "t1") // and still raises its parent
	if got := v.agents(w)[1].AgentStatus; got != string(model.Idle) {
		t.Fatalf("%s: its own key says it is blocked", got)
	}
}

func TestParentsInALoopDoNotHang(t *testing.T) {
	v := newView()
	v.reset([]Terminal{childOf(at("t1", "idle", 1), "t2"), childOf(at("t2", "idle", 1), "t1")}, 1)
	keys(v, window{sort: Priority})
}

func TestTheClientFollowsAChangeOfSort(t *testing.T) {
	core := &fakeCore{terminals: []Terminal{at("t1", "idle", 1), at("t2", "blocked", 2)}, events: make(chan string)}
	defer close(core.events)
	var focused []string
	standIn(t, core, `{"spaces": [{"tabs": [{"terminals": [{"terminal": "t1"}, {"terminal": "t2"}]}]}]}`, `{}`, &focused)
	home := t.TempDir()
	save := func(s string) {
		if err := os.WriteFile(filepath.Join(home, "shared.json"), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Unix(1000, 0)
	c := New("hc", "herdr-app")
	c.Home, c.now = home, func() time.Time { return now }
	stream, err := c.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	next := func(addresses ...string) {
		t.Helper()
		now = now.Add(2 * time.Second)
		rows, _ := c.Agents()
		var got []string
		for _, r := range rows {
			got = append(got, r.PaneID)
		}
		want(t, got, addresses...)
	}
	next("t1", "t2") // unreadable, and never read: as ls has it
	save(`{"agents.sort": "priority"}`)
	next("t2", "t1")
	save(`{"agents`)
	next("t2", "t1") // a moment's trouble moves nothing
	if s, err := c.Sort(); s != Priority || err == nil {
		t.Fatalf("%s %v", s, err)
	}
	save(`{"agents.sort": "grouped"}`)
	next("t1", "t2")
}
