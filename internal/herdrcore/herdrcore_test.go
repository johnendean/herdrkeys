package herdrcore

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/johnendean/herdrkeys/internal/model"
	"github.com/johnendean/herdrkeys/internal/state"
)

// Shapes below are as herdr-core 0.1.23 sent them, trimmed to the fields
// herdrkeys reads.

func claude(address, cwd, status string, turn uint64, seen string) Terminal {
	t := Terminal{Address: address, Cwd: cwd, State: "live", Turn: turn, Status: &Status{App: "claude-code", State: status}}
	if seen != "" {
		t.Labels = map[string]string{seenLabel: seen}
	}
	return t
}

func shell(address string) Terminal {
	return Terminal{Address: address, Cwd: "/Users/john", State: "live", Foreground: &Foreground{Name: "zsh", Cwd: "/Users/john"}}
}

func TestStatusReadsAsTheTUIsState(t *testing.T) {
	for _, c := range []struct {
		status string
		turn   uint64
		seen   string
		want   model.AgentState
	}{
		{"working", 0, "", model.Working},
		{"blocked", 0, "", model.Blocked},
		{"error", 0, "", model.Blocked},
		{"idle", 0, "0", model.Idle},
		// The TUI's done is finished and not yet looked at: past the turn
		// the window last showed you.
		{"done", 1, "0", model.Done},
		{"done", 1, "", model.Done},
		{"done", 1, "1", model.Idle},
		{"idle", 7, "6", model.Done},
		{"thinking", 0, "", model.Unknown},
	} {
		if got := agentState(claude("t1", "/x", c.status, c.turn, c.seen)); got != c.want {
			t.Errorf("%s turn %d seen %q: %s, want %s", c.status, c.turn, c.seen, got, c.want)
		}
	}
	if got := agentState(shell("t1")); got != model.Unknown {
		t.Errorf("a shell: %s", got)
	}
}

func TestOnlyALiveTerminalWithAReportingProgramIsAnAgent(t *testing.T) {
	v := newView()
	finished := claude("t3", "/x", "done", 1, "")
	finished.State = "finished"
	v.reset([]Terminal{shell("t1"), claude("t2", "/code/herdrkeys", "idle", 0, "0"), finished}, 10)
	rows := v.agents(window{})
	if len(rows) != 1 || rows[0].PaneID != "t2" || *rows[0].Agent != "claude-code" {
		t.Fatalf("%+v", rows)
	}
	if s := v.snapshot(window{}); len(s.Panes) != 2 || s.Panes[0].Agent != nil {
		t.Fatalf("%+v: every live terminal is a pane, a shell without an agent", s.Panes)
	}
}

func TestAgentsAreInTheWindowsOrderThenByAddress(t *testing.T) {
	v := newView()
	v.reset([]Terminal{
		claude("t10", "/a", "idle", 0, ""), claude("t2", "/b", "idle", 0, ""),
		claude("t3", "/c", "idle", 0, ""), claude("box/t1", "/d", "idle", 0, ""),
	}, 1)
	var got []string
	for _, r := range v.agents(window{order: []string{"t3", "t99", "t1"}}) {
		got = append(got, r.PaneID)
	}
	if !slices.Equal(got, []string{"t3", "t2", "t10", "box/t1"}) {
		t.Fatalf("%v", got)
	}
}

func TestTheFocusedAgentIsTheWindows(t *testing.T) {
	v := newView()
	v.reset([]Terminal{claude("t1", "/a", "idle", 0, ""), claude("t2", "/b", "idle", 0, "")}, 1)
	rows := v.agents(window{focused: "t2"})
	if rows[0].Focused || !rows[1].Focused {
		t.Fatalf("%+v", rows)
	}
	if s := v.snapshot(window{focused: "t2"}); s.FocusedPaneID == nil || *s.FocusedPaneID != "t2" {
		t.Fatal("the snapshot names the focused pane")
	}
	if s := v.snapshot(window{focused: "t9"}); s.FocusedPaneID != nil {
		t.Fatal("focus on a terminal herdr-core does not know is no focus")
	}
}

func TestAnAgentWearsItsProjectsColourAsHerdrcolorWould(t *testing.T) {
	v := newView()
	v.reset([]Terminal{
		claude("t1", "/Users/john/code/herdrkeys", "idle", 0, ""),
		claude("t2", "/Users/john/code/herdrcolor", "idle", 0, ""),
		shell("t3"),
	}, 1)
	colours := map[string]string{}
	for _, r := range v.agents(window{}) {
		st := state.New()
		st.ApplyAgents([]state.Pane{r})
		colours[r.PaneID] = st.AgentPanes()[0].Colour
	}
	if colours["t1"] != "#a6e3a1" || colours["t2"] != "#f38ba8" {
		t.Fatalf("%v", colours)
	}
}

func TestAProgramsFolderFollowsACd(t *testing.T) {
	tm := claude("t1", "/Users/john", "idle", 0, "")
	tm.Foreground = &Foreground{Name: "claude", Cwd: "/Users/john/code/herdrkeys"}
	v := newView()
	v.reset([]Terminal{tm}, 1)
	if got := v.agents(window{})[0].Cwd; got != "/Users/john/code/herdrkeys" {
		t.Fatal(got)
	}
}

// event is one notification's params, as herdr-core sent them.
func event(t *testing.T, raw string) eventParams {
	t.Helper()
	var e eventParams
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestEventsKeepTheViewCurrent(t *testing.T) {
	v := newView()
	v.reset(nil, 72)
	steps := []struct {
		raw     string
		changed string
		gone    bool
		state   model.AgentState
	}{
		{`{"data": {"address": "t5", "cwd": "/Users/john/code/herdrkeys", "state": "live", "turn": 0, "status": null}, "seq": 96, "terminal": "t5", "type": "created"}`, "t5", false, ""},
		{`{"data": {"cols": 120, "rows": 40}, "seq": 75, "terminal": "t5", "type": "size"}`, "", false, ""},
		{`{"data": {"records": {}, "reported": true, "status": {"app": "claude-code", "state": "working"}, "status_ms": 1}, "seq": 97, "terminal": "t5", "type": "status"}`, "t5", false, model.Working},
		{`{"data": {"title": "Claude Code"}, "seq": 98, "terminal": "t5", "type": "title"}`, "", false, ""},
		{`{"data": {"records": {}, "reported": true, "status": {"app": "claude-code", "state": "done"}, "status_ms": 2}, "seq": 100, "terminal": "t5", "type": "status"}`, "t5", false, model.Done},
		{`{"data": {"state": "done", "turn": 1}, "seq": 101, "terminal": "t5", "type": "turn"}`, "t5", false, model.Done},
		{`{"data": {"labels": {"herdr.seen": "1"}}, "seq": 102, "terminal": "t5", "type": "labels"}`, "t5", false, model.Idle},
		{`{"data": {"exit_code": 0}, "seq": 103, "terminal": "t5", "type": "finished"}`, "t5", true, ""},
	}
	for i, s := range steps {
		changed, gone := v.apply(event(t, s.raw))
		if changed != s.changed || gone != s.gone {
			t.Fatalf("step %d: changed %q gone %v", i, changed, gone)
		}
		if s.state != "" {
			if got := agentState(v.terminals["t5"]); got != s.state {
				t.Fatalf("step %d: %s, want %s", i, got, s.state)
			}
		}
	}
	if len(v.terminals) != 0 {
		t.Fatal("a finished terminal is gone")
	}
}

func TestAnEventNoNewerThanTheSnapshotIsAlreadyIn(t *testing.T) {
	v := newView()
	v.reset([]Terminal{claude("t1", "/a", "done", 1, "")}, 50)
	if changed, _ := v.apply(event(t, `{"data": {"status": {"app": "claude-code", "state": "working"}}, "seq": 40, "terminal": "t1", "type": "status"}`)); changed != "" {
		t.Fatal("an event older than the snapshot was folded")
	}
	if agentState(v.terminals["t1"]) != model.Done {
		t.Fatal("the snapshot was overwritten")
	}
}

func TestEventsAreToldAsTheTUIsPaneEvents(t *testing.T) {
	v := newView()
	v.reset([]Terminal{claude("t1", "/a", "working", 0, "")}, 5)
	v.apply(event(t, `{"data": {"status": {"app": "claude-code", "state": "blocked", "kind": "permission"}}, "seq": 6, "terminal": "t1", "type": "status"}`))
	st := state.New()
	st.ApplyEvent(v.event("t1", false, window{}))
	if panes := st.AgentPanes(); len(panes) != 1 || panes[0].State != model.Blocked {
		t.Fatalf("%+v", panes)
	}
	st.ApplyEvent(v.event("t1", true, window{}))
	if len(st.AgentPanes()) != 0 {
		t.Fatal("a gone terminal is an exited pane")
	}
}

func TestTheWindowGivesOrderAndFocus(t *testing.T) {
	ls := `{"spaces": [
	  {"name": "herdrkeys", "tabs": [
	    {"name": "1", "terminals": [{"terminal": "t1", "pane": "p3b2", "app": "claude-code"}]},
	    {"name": "probe", "terminals": [{"terminal": "t3", "pane": "pc12"}, {"terminal": "t4", "pane": "pd99"}]}]},
	  {"name": "other", "tabs": [{"name": "1", "terminals": [{"terminal": "t2", "pane": "pe01"}]}]}],
	  "recent": []}`
	w, err := parseWindow([]byte(ls), []byte(`{"space": "s", "tab": "t", "focused_pane": "pc12", "agent": "t1"}`))
	if err != nil || !slices.Equal(w.order, []string{"t1", "t3", "t4", "t2"}) || w.focused != "t3" {
		t.Fatalf("%+v %v", w, err)
	}
	if _, err := parseWindow([]byte(`{"error": "no window"}`), []byte(`not json`)); err == nil {
		t.Fatal("an answer that is not the window's is an error")
	}
}

// -- the client, against stand-ins ---------------------------------------------

// fakeCore answers like herdr-core over a pipe. It serves the subscription's
// snapshot, then sends whatever is put on events.
type fakeCore struct {
	terminals []Terminal
	seq       uint64
	events    chan string
	calls     []string
}

func (f *fakeCore) dial(string) (io.ReadWriteCloser, error) {
	ours, theirs := net.Pipe()
	go f.serve(theirs)
	return ours, nil
}

func (f *fakeCore) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
		}
		json.Unmarshal(line, &req)
		f.calls = append(f.calls, req.Method)
		var result any
		switch req.Method {
		case "hello":
			result = map[string]any{"generation": 1, "core": map[string]string{"name": "test"}}
		case "terminal.list":
			result = map[string]any{"terminals": f.terminals}
		case "events.subscribe":
			result = map[string]any{"seq": f.seq, "terminals": f.terminals}
		}
		reply, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		c.Write(append(reply, '\n'))
		if req.Method == "events.subscribe" {
			for e := range f.events {
				c.Write([]byte(e + "\n"))
			}
			return
		}
	}
}

// standIn replaces herdr-core and the window for one test.
func standIn(t *testing.T, core *fakeCore, ls, status string, focused *[]string) {
	t.Helper()
	t.Setenv("HERDR_APP_HOME", t.TempDir())
	dialWas, runWas := dial, runApp
	t.Cleanup(func() { dial, runApp = dialWas, runWas })
	dial = core.dial
	runApp = func(_ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "ls":
			if ls == "" {
				return nil, errors.New("herdr-app ls: no window is open")
			}
			return []byte(ls), nil
		case "status":
			return []byte(status), nil
		case "do":
			*focused = append(*focused, args[len(args)-1])
			return []byte(`{"ok": true}`), nil
		}
		return nil, errors.New("unexpected")
	}
}

func TestTheClientFollowsHerdrCoreAndAsksTheWindowForFocus(t *testing.T) {
	core := &fakeCore{
		terminals: []Terminal{shell("t1"), claude("t2", "/Users/john/code/herdrkeys", "idle", 0, "0")},
		seq:       10, events: make(chan string, 4),
	}
	var focused []string
	standIn(t, core,
		`{"spaces": [{"tabs": [{"terminals": [{"terminal": "t1", "pane": "pa"}, {"terminal": "t2", "pane": "pb"}]}]}]}`,
		`{"focused_pane": "pb"}`, &focused)
	c := New("hc", "herdr-app")
	stream, err := c.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	rows, err := c.Agents()
	if err != nil || len(rows) != 1 || rows[0].PaneID != "t2" || !rows[0].Focused {
		t.Fatalf("%+v %v", rows, err)
	}
	core.events <- `{"jsonrpc": "2.0", "method": "heartbeat", "params": {"seq": 10}}`
	core.events <- `{"jsonrpc": "2.0", "method": "event", "params": {"data": {"status": {"app": "claude-code", "state": "working"}}, "seq": 11, "terminal": "t2", "type": "status"}}`
	e, err := stream.Next()
	if err != nil || e.Data.Pane == nil || e.Data.Pane.AgentStatus != "working" {
		t.Fatalf("%+v %v: a heartbeat is not news, a status is", e, err)
	}
	if rows, _ := c.Agents(); rows[0].AgentStatus != "working" {
		t.Fatal("the poll answers from what the stream said")
	}
	if slices.Contains(core.calls, "terminal.list") {
		t.Fatal("asked herdr-core for what the stream already said")
	}
	if err := c.Focus("t2"); err != nil || !slices.Equal(focused, []string{"t2"}) {
		t.Fatalf("%v %v", err, focused)
	}
	core.events <- `{"jsonrpc": "2.0", "method": "missed", "params": {"seq": 30}}`
	if _, err := stream.Next(); err == nil || !strings.Contains(err.Error(), "fell behind") {
		t.Fatalf("%v: falling behind means a fresh start", err)
	}
	close(core.events)
}

func TestWithTheAppClosedTheKeysStillShowStatus(t *testing.T) {
	core := &fakeCore{terminals: []Terminal{claude("t2", "/a", "blocked", 0, ""), claude("t1", "/b", "idle", 0, "")}, events: make(chan string)}
	var focused []string
	standIn(t, core, "", "", &focused)
	c := New("hc", "herdr-app")
	stream, err := c.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { stream.Close(); close(core.events) }()
	rows, err := c.Agents()
	if err != nil || len(rows) != 2 || rows[0].PaneID != "t1" || rows[0].Focused || rows[1].Focused {
		t.Fatalf("%+v %v: address order, nothing focused", rows, err)
	}
	if c.WindowError() == nil {
		t.Fatal("doctor can say why")
	}
}

func TestTheWindowIsAskedAtMostEveryTwoSeconds(t *testing.T) {
	core := &fakeCore{events: make(chan string)}
	asked := 0
	t.Setenv("HERDR_APP_HOME", t.TempDir())
	dialWas, runWas := dial, runApp
	t.Cleanup(func() { dial, runApp = dialWas, runWas })
	dial = core.dial
	runApp = func(_ string, args ...string) ([]byte, error) {
		if args[0] == "ls" {
			asked++
		}
		return []byte(`{}`), nil
	}
	now := time.Unix(1000, 0)
	c := New("hc", "herdr-app")
	c.now = func() time.Time { return now }
	for range 4 { // the daemon polls every half second
		c.Agents()
		now = now.Add(500 * time.Millisecond)
	}
	c.Agents()
	if asked != 2 {
		t.Fatalf("asked %d times in two seconds", asked)
	}
	close(core.events)
}

func TestWithoutAStreamTheSnapshotAsksHerdrCore(t *testing.T) {
	core := &fakeCore{terminals: []Terminal{claude("t1", "/a", "idle", 0, "")}, events: make(chan string)}
	var focused []string
	standIn(t, core, "", "", &focused)
	s, err := New("hc", "herdr-app").Snapshot()
	if err != nil || len(s.Panes) != 1 || !slices.Contains(core.calls, "terminal.list") {
		t.Fatalf("%+v %v %v", s, err, core.calls)
	}
	close(core.events)
}

func TestAnotherGenerationOfTheProtocolIsRefused(t *testing.T) {
	dialWas := dial
	t.Cleanup(func() { dial = dialWas })
	dial = func(string) (io.ReadWriteCloser, error) {
		ours, theirs := net.Pipe()
		go func() {
			r := bufio.NewReader(theirs)
			r.ReadBytes('\n')
			theirs.Write([]byte(`{"jsonrpc": "2.0", "id": 1, "result": {"generation": 2}}` + "\n"))
		}()
		return ours, nil
	}
	if _, err := New("hc", "herdr-app").Subscribe(); err == nil || !strings.Contains(err.Error(), "generation 2") {
		t.Fatalf("%v", err)
	}
}

func TestHerdrInstalledLaterIsFound(t *testing.T) {
	was := dial
	t.Cleanup(func() { dial = was })
	var dialled []string
	dial = func(hc string) (io.ReadWriteCloser, error) {
		dialled = append(dialled, hc)
		return nil, errors.New("not there")
	}
	later := filepath.Join(t.TempDir(), "hc")
	found := "hc"
	c := New("hc", "herdr-app")
	c.Find = func(string) string { return found }
	c.Subscribe()
	found = later
	c.Subscribe()
	if !slices.Equal(dialled, []string{"hc", later}) {
		t.Fatalf("%q", dialled)
	}
	known := New(later, "herdr-app")
	known.Find = func(string) string { t.Error("looked for a program already found"); return "" }
	known.Subscribe()
}
