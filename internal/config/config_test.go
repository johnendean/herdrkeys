package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// env is an environment rooted in a temp dir.
func env(t *testing.T, goos string, vars map[string]string) Env {
	t.Helper()
	return Env{GOOS: goos, Home: t.TempDir(), Getenv: func(k string) string { return vars[k] }}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheConfigIsInHerdrkeysOwnDir(t *testing.T) {
	e := env(t, "darwin", nil)
	if loc := e.Resolve(); loc.Path != filepath.Join(e.Home, ".config", "herdrkeys", FileName) || loc.Exists {
		t.Fatalf("%+v", loc)
	}
	write(t, filepath.Join(e.UserConfigDir(), FileName), "")
	if loc := e.Resolve(); !loc.Exists || loc.Stranded != "" {
		t.Fatalf("%+v", loc)
	}
}

func TestAFileTheTUIPluginReadIsNamedNotRead(t *testing.T) {
	e := env(t, "darwin", nil)
	old := filepath.Join(e.Home, ".config", "herdr", "plugins", "config", "herdrkeys", FileName)
	write(t, old, "idle_level = 9\n")
	c := Load(e)
	if c.Location.Stranded != old || c.Location.Exists {
		t.Fatalf("%+v", c.Location)
	}
	if len(c.Problems) != 1 || !strings.Contains(c.Problems[0], "move it to "+c.Location.Path) {
		t.Fatalf("%q: your settings are never silently dropped", c.Problems)
	}
	write(t, c.Location.Path, "")
	if c := Load(e); len(c.Problems) != 1 || !strings.Contains(c.Problems[0], "merge it into") {
		t.Fatalf("%q", c.Problems)
	}
}

func TestWindowsFollowsHerdrsOwnConvention(t *testing.T) {
	e := env(t, "windows", map[string]string{
		"APPDATA": `C:\Users\u\AppData\Roaming`, "LOCALAPPDATA": `C:\Users\u\AppData\Local`,
	})
	if got := e.UserConfigDir(); got != filepath.Join(`C:\Users\u\AppData\Roaming`, "herdrkeys") {
		t.Fatalf("config = %q", got)
	}
	if got := e.StateDir(); got != filepath.Join(`C:\Users\u\AppData\Local`, "herdrkeys") {
		t.Fatalf("state = %q", got)
	}
}

func TestStateFollowsXDG(t *testing.T) {
	e := env(t, "darwin", map[string]string{"XDG_STATE_HOME": "/state"})
	if got := e.StateDir(); got != filepath.Join("/state", "herdrkeys") {
		t.Fatalf("state = %q", got)
	}
}

func TestEverySettingIsRead(t *testing.T) {
	e := env(t, "darwin", nil)
	write(t, filepath.Join(e.UserConfigDir(), FileName), `
settle_ms = 250
status_poll_ms = 1000
reconcile_seconds = 10
provision = false
activate_terminal = false
serial_port = "COM7"
cn001_brightness = 140
usage = false
dictation_chord = "ctrl+win"
state_path = "ignored: the slot map is gone"
`)
	c := Load(e)
	if c.SettleSeconds != 0.25 || c.StatusPollSeconds != 1 || c.ReconcileSeconds != 10 {
		t.Fatalf("timings %+v", c)
	}
	if c.Provision || c.ActivateTerminal || len(c.Plans) != 0 {
		t.Fatalf("flags %+v", c)
	}
	if c.SerialPort != "COM7" {
		t.Fatalf("strings %+v", c)
	}
	if c.CN001Brightness != 100 {
		t.Fatalf("brightness = %d: clamped", c.CN001Brightness)
	}
	if c.DictationChord.String() != "left_control+left_gui" {
		t.Fatalf("chord = %v", c.DictationChord)
	}
	if len(c.Problems) != 0 {
		t.Fatalf("problems = %v", c.Problems)
	}
	if c.SalvageDir != filepath.Join(e.UserConfigDir(), "salvage") {
		t.Fatalf("salvage = %q: beside the config in effect", c.SalvageDir)
	}
}

func TestABadSettingFallsBackAndSaysSo(t *testing.T) {
	e := env(t, "windows", map[string]string{"APPDATA": t.TempDir()})
	write(t, filepath.Join(e.UserConfigDir(), FileName), "usage = \"no\"\ndictation_chord = \"a+b\"\n")
	c := Load(e)
	if !slices.Equal(c.Plans, []string{"claude", "copilot"}) || c.DictationChord.String() != "left_control+left_gui" {
		t.Fatalf("%+v: defaults kept", c)
	}
	if len(c.Problems) != 2 {
		t.Fatalf("problems = %v", c.Problems)
	}
}

func TestAFileThatDoesNotParseIsAllDefaults(t *testing.T) {
	e := env(t, "darwin", nil)
	write(t, filepath.Join(e.UserConfigDir(), FileName), "this is = = not toml")
	c := Load(e)
	if c.SettleSeconds != 0.3 || len(c.Problems) != 1 {
		t.Fatalf("%+v", c)
	}
}

func plansFrom(t *testing.T, body string) Config {
	t.Helper()
	e := env(t, "darwin", nil)
	write(t, filepath.Join(e.UserConfigDir(), FileName), body)
	return Load(e)
}

func TestBothPlansAreShownByDefaultClaudeFirst(t *testing.T) {
	if c := plansFrom(t, ""); !slices.Equal(c.Plans, []string{"claude", "copilot"}) {
		t.Fatalf("plans = %v", c.Plans)
	}
}

func TestPlansAreConfiguredInOrderAndNoneTurnsTheStripOff(t *testing.T) {
	if c := plansFrom(t, `plans = ["copilot", "claude"]`); !slices.Equal(c.Plans, []string{"copilot", "claude"}) {
		t.Fatalf("plans = %v", c.Plans)
	}
	if c := plansFrom(t, `plans = []`); len(c.Plans) != 0 || len(c.Problems) != 0 {
		t.Fatalf("plans = %v, problems = %v", c.Plans, c.Problems)
	}
}

func TestTheOldSwitchStillTurnsTheStripOffUnlessPlansAreSet(t *testing.T) {
	if c := plansFrom(t, "usage = false\n"); len(c.Plans) != 0 {
		t.Fatalf("plans = %v", c.Plans)
	}
	if c := plansFrom(t, "usage = true\n"); len(c.Plans) != 2 {
		t.Fatalf("plans = %v", c.Plans)
	}
	if c := plansFrom(t, "usage = false\nplans = [\"copilot\"]\n"); !slices.Equal(c.Plans, []string{"copilot"}) {
		t.Fatalf("plans = %v: plans wins", c.Plans)
	}
}

func TestAnUnknownRepeatedOrNonNamePlanIsLeftOutAndAWrongShapeIsTheDefault(t *testing.T) {
	c := plansFrom(t, `plans = ["chatgpt", "copilot", "copilot", 3, ["claude"]]`)
	if !slices.Equal(c.Plans, []string{"copilot"}) || len(c.Problems) != 3 {
		t.Fatalf("plans = %v, problems = %v", c.Plans, c.Problems)
	}
	c = plansFrom(t, `plans = "claude"`)
	if !slices.Equal(c.Plans, []string{"claude", "copilot"}) || len(c.Problems) != 1 {
		t.Fatalf("plans = %v, problems = %v", c.Plans, c.Problems)
	}
}

func TestTheTUIsSettingsAreSaidToNoLongerApply(t *testing.T) {
	e := env(t, "darwin", nil)
	write(t, filepath.Join(e.UserConfigDir(), FileName), "terminal_app = \"/Applications/Ghostty.app\"\nsocket_path = \"~/x.sock\"\nserial_port = \"COM7\"\n")
	c := Load(e)
	if len(c.Problems) != 2 || !strings.Contains(c.Problems[0], "terminal_app no longer applies") || !strings.Contains(c.Problems[1], "socket_path") {
		t.Fatalf("%v", c.Problems)
	}
	if c.SerialPort != "COM7" {
		t.Fatal("an old setting does not stop the rest being read")
	}
}
