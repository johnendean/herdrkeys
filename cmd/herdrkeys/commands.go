package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"

	"github.com/johnendean/herdrkeys/internal/board"
	"github.com/johnendean/herdrkeys/internal/chord"
	"github.com/johnendean/herdrkeys/internal/colour"
	"github.com/johnendean/herdrkeys/internal/config"
	"github.com/johnendean/herdrkeys/internal/daemon"
	"github.com/johnendean/herdrkeys/internal/herdrcore"
	"github.com/johnendean/herdrkeys/internal/host"
	"github.com/johnendean/herdrkeys/internal/instance"
	"github.com/johnendean/herdrkeys/internal/keybow"
	"github.com/johnendean/herdrkeys/internal/plans"
	"github.com/johnendean/herdrkeys/internal/remote"
	"github.com/johnendean/herdrkeys/internal/state"
	"github.com/johnendean/herdrkeys/internal/usage"
)

// line prints one doctor line: a name, then what was found.
func line(w io.Writer, name, format string, args ...any) {
	fmt.Fprintf(w, "%-16s %s\n", name, fmt.Sprintf(format, args...))
}

// doctor reports on everything the daemon depends on, without changing
// anything. Exit 1 when something it needs is missing.
func doctor(w io.Writer) int {
	ok := true
	env := config.System()
	cfg := config.Load(env)
	running, daemonUp := instance.Running(env.StateDir())

	absent := ""
	if !cfg.Location.Exists {
		absent = "  (absent, using defaults)"
	}
	line(w, "config file", "%s%s", cfg.Location.Path, absent)
	for _, problem := range cfg.Problems {
		ok = false
		line(w, "", "PROBLEM  %s", problem)
	}

	core := newCore()
	snapshot, err := core.Snapshot()
	var agents []state.Pane
	if err != nil {
		ok = false
		line(w, "herdr-core", "%s  UNREACHABLE  (%v)", core.HC, err)
	} else {
		for _, p := range snapshot.Panes {
			if p.Agent != nil {
				agents = append(agents, p)
			}
		}
		line(w, "herdr-core", "%s  ok  (%s, %s)", core.HC, count(len(snapshot.Panes), "terminal"), count(len(agents), "agent"))
		// Not a failure: with the window closed the keys still show status,
		// and a press opens it.
		if werr := core.WindowError(); werr != nil {
			line(w, "herdr window", "closed or unreachable  (keys show status; a press opens it; %v)", werr)
		} else if snapshot.FocusedPaneID != nil {
			line(w, "herdr window", "%s  open, focus on %s", core.App, *snapshot.FocusedPaneID)
		} else {
			line(w, "herdr window", "%s  open, focus on no agent", core.App)
		}
		line(w, "key order", "%s", orderReport(core.Sort()))
		line(w, "colours", "%s", colourReport(agents))
		line(w, "git key", "%s", gitReport(agents))
	}

	ports := keybow.FindPorts()
	cn001Present, cn001OK, cn001Line := cn001Report(daemonUp, running.PID)
	switch {
	case len(ports) == 0:
		// One board is enough: a missing Keybow is a failure only when there
		// is no other board to show anything on, decided below.
		line(w, "keybow", "NOT FOUND  (no %04x:%04x serial ports; is it plugged in?)", keybow.VendorID, keybow.ProductID)
	case len(ports) == 1:
		ok = false
		line(w, "keybow", "%s  console only, no data channel", ports[0].Path)
		if d, found := keybow.Inspect(); !found {
			line(w, "", "CIRCUITPY not mounted; cannot provision it")
		} else if d.MayWrite() {
			line(w, "", "%s is %s; the daemon will provision it", d.Path, d.State)
		} else {
			line(w, "", "%s carries other firmware -- run 'herdrkeys adopt' to save it and take over", d.Path)
		}
	default:
		port := cfg.SerialPort
		if port == "" {
			port = keybow.DataPort(ports)
		}
		where := fmt.Sprintf("%s  (console %s)", port, keybow.ConsolePort(ports))
		if daemonUp {
			// Probing now would take the port from under the daemon, or get
			// no reply because the daemon read it. Neither proves anything.
			line(w, "keybow", "%s  in use by the running daemon (pid %d)", where, running.PID)
		} else if dev, err := keybow.Open(port); err != nil {
			ok = false
			line(w, "keybow", "%s  NO HANDSHAKE  (%v)", where, err)
		} else {
			line(w, "keybow", "%s  ok  (firmware %s, protocol %d)", where, dev.Firmware(), keybow.Protocol)
			dev.Close()
		}
	}

	line(w, "cn001", "%s", cn001Line)
	if cn001Present {
		if len(cfg.Plans) == 0 {
			line(w, "usage", "off in config")
		}
		for _, name := range cfg.Plans {
			line(w, "usage "+name, "%s", usageReport(name))
		}
		ok = ok && cn001OK
	} else if len(ports) == 0 {
		ok = false
	}

	line(w, "dictation chord", "%s%s", cfg.DictationChord, flowReport(cfg.DictationChord))
	if problem := typingReport(running, daemonUp); problem != "" {
		line(w, "", "%s", problem)
	}

	line(w, "install", "%s", installReport())
	if daemonUp {
		line(w, "daemon", "running, pid %d  (%s, %s)", running.PID, running.Version, running.Path)
	} else {
		line(w, "daemon", "not running  (herdrkeys start)")
	}
	line(w, "log", "%s", filepath.Join(env.StateDir(), logName))

	if !cfg.ActivateTerminal {
		line(w, "raise", "disabled in config")
	} else {
		line(w, "raise", "the Herdr window, on a press")
	}
	if ok {
		return 0
	}
	return 1
}

// orderReport is the order the keys are in: the window's own (ADR 0026).
func orderReport(sort herdrcore.Sort, err error) string {
	if err != nil {
		// Not which order the keys are in: a daemon that read the sort
		// before keeps it, and only it knows.
		return fmt.Sprintf("UNKNOWN  (cannot read how the Herdr window sorts its agents, so the keys keep the last sort read, or go by space: %v)", err)
	}
	if sort == herdrcore.Grouped {
		return "by space, as the Herdr window sorts its agents"
	}
	return "by priority, as the Herdr window sorts its agents: keys move as agents work"
}

// typingReport is what stops the CN001 typing, or "" when nothing is known to.
//
// It is the daemon's own record, never a check made here: run in a terminal,
// this process is told about the terminal's permission (ADR 0017).
func typingReport(running instance.Info, daemonUp bool) string {
	if !daemonUp || running.CanType == nil || *running.CanType {
		return ""
	}
	return fmt.Sprintf("the cn001 could not type when the daemon started: allow %s in System Settings > Privacy & Security > Accessibility, then press its microphone key", running.Path)
}

// colourReport is the colour each agent's project wears (ADR 0023). A key in
// its state colour and a key in a project colour that happens to match look
// the same on the board, so this is where the difference can be seen.
func colourReport(agents []state.Pane) string {
	if len(agents) == 0 {
		return "no agents to colour"
	}
	s := state.New()
	s.ApplyAgents(agents)
	seen := map[string]bool{}
	var parts []string
	for _, p := range s.AgentPanes() {
		project := colour.Project(p.Cwd)
		if project == "" || seen[project] {
			continue
		}
		seen[project] = true
		parts = append(parts, project+" "+p.Colour)
	}
	if len(parts) == 0 {
		return fmt.Sprintf("none of %d agents has a folder; keys show agent state alone", len(agents))
	}
	return "from each agent's folder: " + strings.Join(parts, ", ")
}

// gitReport is where a press of the git key would go now, found the way a
// press finds it -- so a lookup that fails in Herdr's environment, which a
// plugin action shares with the daemon, shows here and says why.
func gitReport(agents []state.Pane) string {
	s := state.New()
	s.ApplyAgents(agents)
	cwd := ""
	for _, p := range s.AgentPanes() {
		if p.Focused {
			cwd = p.Cwd
		}
	}
	if cwd == "" {
		return "no focused agent with a directory; a press flashes"
	}
	page := remote.PageFor(cwd)
	if page == "" {
		return cwd + " has no page; a press flashes"
	}
	pulls, err := remote.OpenPullRequests(page)
	where := remote.Destination(page, remote.CurrentBranch(cwd), pulls)
	if err != nil {
		return fmt.Sprintf("%s  (pull requests unknown: %v)", where, err)
	}
	return where
}

// usageReport is what the CN001's strip would show for one plan (ADRs 0019,
// 0020). Never a failure: the boards work without it.
func usageReport(name string) string {
	credential := "the gh CLI's login"
	if name == "claude" {
		credential = usage.CredentialSource()
	}
	now, err := plans.Known[name].Ask()
	if err != nil {
		return fmt.Sprintf("UNKNOWN  (%v; credential: %s)", err, credential)
	}
	var parts []string
	for _, g := range now.Gauges {
		if g.Limit == nil {
			parts = append(parts, g.Label+" none")
		} else {
			// To a tenth: Copilot's is 100 less what is left, and float
			// subtraction leaves 1.7999999999999972 where 1.8 was meant.
			parts = append(parts, fmt.Sprintf("%s %g%%", g.Label, math.Round(g.Limit.Percent*10)/10))
		}
	}
	if now.Overage {
		parts = append(parts, "overage allowed")
	}
	return fmt.Sprintf("ok  (%s; credential: %s)", strings.Join(parts, ", "), credential)
}

// flowReport checks the chord against the push-to-talk binding Wispr Flow
// has recorded, where it can be read (ADR 0017).
func flowReport(c chord.Chord) string {
	binding, found := flowBinding()
	if !found {
		return ""
	}
	if binding.matches(c) {
		return "  (matches Wispr Flow's push-to-talk)"
	}
	return "  MISMATCH: Wispr Flow's push-to-talk is " + binding.describe() + " -- set dictation_chord, or rebind Flow"
}

// adopt takes over a Keybow carrying somebody else's firmware, saving it
// first (ADR 0004).
func adopt(w io.Writer) int {
	cfg := config.Load(config.System())
	d, found := keybow.Inspect()
	if !found {
		fmt.Fprintln(w, "no Keybow 2040 found -- plug it in and check its CIRCUITPY drive is mounted")
		return 1
	}
	line(w, "board", "%s  (%s)", d.Path, d.State)
	if d.State == keybow.Ours {
		fmt.Fprintln(w, "already running herdrkeys; nothing to salvage")
	} else {
		saved, err := keybow.Salvage(d.Path, cfg.SalvageDir)
		if err != nil {
			fmt.Fprintf(w, "could not save what is on the board, so it is left alone: %v\n", err)
			return 1
		}
		if len(saved) == 0 {
			fmt.Fprintln(w, "nothing to salvage; the board is empty")
		} else {
			line(w, "saved", "%d file(s) to %s", len(saved), cfg.SalvageDir)
			for _, p := range saved {
				line(w, "", "%s", filepath.Base(p))
			}
		}
	}
	return writeAndReset(w, d.Path)
}

// deploy writes the firmware to a board already running herdrkeys, or
// carrying nothing. What `make deploy` was, for a checkout on any platform.
func deploy(w io.Writer) int {
	d, found := keybow.Inspect()
	if !found {
		fmt.Fprintln(w, "no Keybow 2040 found -- plug it in and check its CIRCUITPY drive is mounted")
		return 1
	}
	if !d.MayWrite() {
		fmt.Fprintf(w, "%s carries other firmware -- run 'herdrkeys adopt' to save it and take over\n", d.Path)
		return 1
	}
	return writeAndReset(w, d.Path)
}

func writeAndReset(w io.Writer, drive string) int {
	if _, err := keybow.CopyFirmware(drive); err != nil {
		fmt.Fprintf(w, "could not write the firmware: %v\n", err)
		return 1
	}
	line(w, "wrote", "boot.py, code.py  (protocol %d)", keybow.Protocol)
	console := keybow.ConsolePort(keybow.FindPorts())
	if console != "" && keybow.HardReset(console) {
		line(w, "reset", "board re-enumerating; it will reconnect in a few seconds")
		return 0
	}
	line(w, "reset", "FAILED -- unplug and replug the board to finish")
	return 1
}

// runTUI runs the whole daemon against a keypad drawn in the terminal.
func runTUI(verbose bool, stderr io.Writer) int {
	dev, err := openTUI()
	if err != nil {
		fmt.Fprintln(stderr, "herdrkeys: the tui needs a terminal:", err)
		return 1
	}
	cfg := config.Load(config.System())
	d := daemon.New(cfg, herdrClient{newCore()}, &host.Typist{}, newLogger(io.Discard, verbose))
	d.AddBoard("tui", func(float64) (board.Device, error) { return dev, nil })
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-instance.StopRequested(); cancel() }()
	d.Run(ctx)
	dev.Close()
	return 0
}

// count is n things, said properly for one.
func count(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}
