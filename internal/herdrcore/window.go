package herdrcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/johnendean/herdrkeys/internal/noconsole"
)

// window is what the app's window says: the order it lists terminals in, and
// which one has focus. herdr-core knows neither, and the window pushes
// neither, so it is asked (ADR 0023).
type window struct {
	order   []string // terminal addresses, spaces then tabs then panes
	focused string   // "" with no window, or focus on no terminal
	sort    Sort     // which the order above does not reflect: see ordered
}

// lsReply is the part of `herdr-app ls` herdrkeys reads.
type lsReply struct {
	Spaces []struct {
		Tabs []struct {
			Terminals []struct {
				Terminal string `json:"terminal"`
				Pane     string `json:"pane"`
			} `json:"terminals"`
		} `json:"tabs"`
	} `json:"spaces"`
}

// statusReply is the part of `herdr-app status` herdrkeys reads.
type statusReply struct {
	FocusedPane string `json:"focused_pane"`
}

// parseWindow reads `herdr-app ls` and `herdr-app status` replies.
func parseWindow(ls, status []byte) (window, error) {
	var l lsReply
	if err := json.Unmarshal(ls, &l); err != nil {
		return window{}, fmt.Errorf("herdr-app ls: %w", err)
	}
	var s statusReply
	if err := json.Unmarshal(status, &s); err != nil {
		return window{}, fmt.Errorf("herdr-app status: %w", err)
	}
	var w window
	for _, space := range l.Spaces {
		for _, tab := range space.Tabs {
			for _, t := range tab.Terminals {
				if t.Terminal == "" {
					continue
				}
				w.order = append(w.order, t.Terminal)
				if t.Pane != "" && t.Pane == s.FocusedPane {
					w.focused = t.Terminal
				}
			}
		}
	}
	return w, nil
}

// AppTimeout bounds one call to herdr-app. Each answers in about 10ms.
var AppTimeout = 5 * time.Second

// runApp runs herdr-app with args and returns what it printed. A variable so
// tests can stand in for the app.
var runApp = func(app string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), AppTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, app, args...)
	noconsole.Set(cmd)
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return out, fmt.Errorf("herdr-app %s: %s", strings.Join(args, " "), strings.TrimSpace(string(exit.Stderr)))
		}
		return out, fmt.Errorf("herdr-app %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

// readWindow asks the window. An error means no window to ask -- the app is
// closed, which is no fault: status still comes from herdr-core.
func readWindow(app string) (window, error) {
	ls, err := runApp(app, "ls")
	if err != nil {
		return window{}, err
	}
	status, err := runApp(app, "status")
	if err != nil {
		return window{}, err
	}
	return parseWindow(ls, status)
}

// focus asks the window to show terminal address, in whichever space and tab
// holds it.
func focus(app, address string) error {
	out, err := runApp(app, "do", "agent.focus", "--terminal", address)
	if err != nil {
		return err
	}
	var reply struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal(out, &reply) != nil {
		return fmt.Errorf("herdr-app do agent.focus: unexpected reply %q", strings.TrimSpace(string(out)))
	}
	if !reply.OK {
		return fmt.Errorf("herdr-app do agent.focus: %s", reply.Error)
	}
	return nil
}

// startApp starts herdr-app without waiting for it. A variable so tests can
// stand in for the app.
var startApp = func(app string) error {
	cmd := exec.Command(app)
	noconsole.Set(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// Raise brings the window to the front, opening it if it is closed: bare
// `herdr-app` does both, on every platform, and returns at once when a window
// is already open. agent.focus alone switches the window's focus but leaves
// it wherever it is. Not waited for, because with no window open this
// process becomes the window. Best effort: never worth failing a key press.
func (c *Client) Raise() { startApp(c.program(c.App)) }
