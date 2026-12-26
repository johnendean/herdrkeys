package colour

import (
	"maps"
	"testing"
)

// The vectors come from herdrcolor's own palette.colour_for and
// assign.resolve, so a project wears on the keys the colour it wears in the
// TUI's sidebar.
func TestAProjectHashesToHerdrcolorsColour(t *testing.T) {
	for project, want := range map[string]string{
		"herdrkeys":         "#a6e3a1",
		"herdrcolor":        "#f38ba8",
		"api-server":        "#94e2d5",
		"dashboard":         "#f38ba8",
		"esp32tokenusage":   "#fab387",
		"herdrkeys-desktop": "#cba6f7",
	} {
		if got := Palette[preferred(project)]; got != want {
			t.Errorf("%s: %s, want %s", project, got, want)
		}
	}
}

func TestCollisionsWalkForwardInNameOrderAsHerdrcolorDoes(t *testing.T) {
	got := Assign([]string{"y", "x", "herdrkeys", "herdrcolor", "firmware", "esp32tokenusage", "dashboard", "api-server", "herdrkeys"})
	want := map[string]string{
		"api-server": "#94e2d5", "dashboard": "#f38ba8", "esp32tokenusage": "#fab387",
		"firmware": "#a6e3a1", "herdrcolor": "#89b4fa", "herdrkeys": "#cba6f7",
		"x": "#f38ba8", "y": "#a6e3a1", // past six, the hashed colour, shared
	}
	if !maps.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestAProjectAloneKeepsItsHashedColour(t *testing.T) {
	if got := Assign([]string{"herdrcolor"}); got["herdrcolor"] != "#f38ba8" {
		t.Fatalf("%v", got)
	}
}

func TestTheProjectIsTheFoldersLastName(t *testing.T) {
	for cwd, want := range map[string]string{
		"/Users/john/code/herdrkeys":  "herdrkeys",
		"/Users/john/code/herdrkeys/": "herdrkeys",
		`C:\Users\john\code\api`:      "api",
		`C:\`:                         "",
		"/":                           "",
		"":                            "",
	} {
		if got := Project(cwd); got != want {
			t.Errorf("%q: %q, want %q", cwd, got, want)
		}
	}
}
