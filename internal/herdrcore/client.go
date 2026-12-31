package herdrcore

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"github.com/johnendean/herdrkeys/internal/state"
)

// WindowSeconds is how often the window is asked for its order and focus:
// it pushes neither. Status needs no asking, so this costs only how soon a
// key shows focus moved by a click, not how soon it shows an agent's news.
const WindowSeconds = 2.0

// Client is the Herdr desktop app as the daemon asks it things.
type Client struct {
	HC   string // the hc program
	App  string // the herdr-app program
	Home string // the app's folder, where it saves the sort chosen

	// Find looks again for a program that had not been found, which is one
	// still named without a path: Herdr may be installed after herdrkeys. Nil
	// does not look.
	Find func(name string) string

	mu        sync.Mutex
	view      *view
	streaming bool
	win       window
	winAt     time.Time
	winErr    error
	sortErr   error
	sortRead  bool // the sort has been read at least once
	now       func() time.Time
}

// New is a client reaching herdr-core through hc and the window through app.
func New(hc, app string) *Client {
	return &Client{HC: hc, App: app, Home: AppHome(), view: newView(), now: time.Now}
}

// program is where name is now.
func (c *Client) program(name string) string {
	if c.Find == nil || filepath.IsAbs(name) {
		return name
	}
	return c.Find(name)
}

// Endpoint is where the client reaches Herdr, for the log.
func (c *Client) Endpoint() string { return "herdr-core through " + c.program(c.HC) }

// Stream is herdr-core's event stream, folded into the client's view and
// told as TUI pane events.
type Stream struct {
	client *Client
	conn   *conn
}

// subscribed is events.subscribe's answer.
type subscribed struct {
	Seq       uint64     `json:"seq"`
	Terminals []Terminal `json:"terminals"`
}

// Subscribe opens the stream. Its snapshot becomes the client's view, which
// every event after keeps current: herdr-core sends every fact change in
// order, beats every 15s, and says so when a subscriber falls behind.
func (c *Client) Subscribe() (*Stream, error) {
	cn, err := open(c.program(c.HC))
	if err != nil {
		return nil, err
	}
	var got subscribed
	if err := cn.call("events.subscribe", map[string]any{}, &got, DefaultTimeout); err != nil {
		cn.Close()
		return nil, err
	}
	c.mu.Lock()
	c.view.reset(got.Terminals, got.Seq)
	c.streaming = true
	c.mu.Unlock()
	return &Stream{client: c, conn: cn}, nil
}

// Next is the next change a key could show, as the TUI would have sent it.
func (s *Stream) Next() (state.Event, error) {
	for {
		m, err := s.conn.read()
		if err != nil {
			s.stopped()
			return state.Event{}, err
		}
		switch m.Method {
		case "event":
			var e eventParams
			if json.Unmarshal(m.Params, &e) != nil {
				continue
			}
			c := s.client
			c.mu.Lock()
			address, gone := c.view.apply(e)
			var event state.Event
			if address != "" {
				event = c.view.event(address, gone, c.win)
			}
			c.mu.Unlock()
			if address != "" {
				return event, nil
			}
		case "missed":
			// Fell behind. Reconnecting takes a fresh snapshot, which is all
			// the missed notification would have given.
			s.stopped()
			return state.Event{}, errors.New("herdr-core: fell behind its event stream")
		}
	}
}

func (s *Stream) stopped() {
	s.client.mu.Lock()
	s.client.streaming = false
	s.client.mu.Unlock()
}

// Close ends the stream.
func (s *Stream) Close() error {
	s.stopped()
	return s.conn.Close()
}

// refreshWindow asks the window again once WindowSeconds have passed. A
// window that cannot be asked -- the app is closed -- leaves no focus and no
// order: the keys still show status, sorted from address order.
func (c *Client) refreshWindow() {
	c.mu.Lock()
	due := c.now().Sub(c.winAt).Seconds() >= WindowSeconds
	c.mu.Unlock()
	if !due {
		return
	}
	w, err := readWindow(c.program(c.App))
	// Read whether or not the window answered: closed, its sort still stands.
	var sortErr error
	w.sort, sortErr = readSort(c.Home)
	c.mu.Lock()
	if sortErr == nil {
		c.sortRead = true
	} else if c.sortRead {
		// Read before, so this is a moment's trouble, not worth moving every
		// key for.
		w.sort = c.win.sort
	}
	c.win, c.winErr, c.winAt, c.sortErr = w, err, c.now(), sortErr
	c.mu.Unlock()
}

// list asks herdr-core for its live terminals, on a connection of its own.
func (c *Client) list() ([]Terminal, error) {
	cn, err := open(c.program(c.HC))
	if err != nil {
		return nil, err
	}
	defer cn.Close()
	var got struct {
		Terminals []Terminal `json:"terminals"`
	}
	if err := cn.call("terminal.list", map[string]any{}, &got, DefaultTimeout); err != nil {
		return nil, err
	}
	return got.Terminals, nil
}

// Snapshot is every live terminal. While the stream is open the view it
// keeps is the truth; without one, herdr-core is asked.
func (c *Client) Snapshot() (state.Snapshot, error) {
	c.mu.Lock()
	streaming := c.streaming
	c.mu.Unlock()
	if !streaming {
		terminals, err := c.list()
		if err != nil {
			return state.Snapshot{}, err
		}
		c.mu.Lock()
		c.view.reset(terminals, c.view.seq)
		c.mu.Unlock()
	}
	c.refreshWindow()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.view.snapshot(c.win), nil
}

// Agents is every agent, in the window's order, with the window's focus.
// It asks herdr-core nothing: the stream keeps the view current.
func (c *Client) Agents() ([]state.Pane, error) {
	c.refreshWindow()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.view.agents(c.win), nil
}

// Focus shows the agent in terminal address. The key shows the move at once
// rather than at the window's next asking.
func (c *Client) Focus(address string) error {
	if err := focus(c.program(c.App), address); err != nil {
		return err
	}
	c.mu.Lock()
	c.win.focused = address
	c.mu.Unlock()
	return nil
}

// Sort is how the window sorts its agents, as last read, and why it could not
// be read, or nil. For doctor.
func (c *Client) Sort() (Sort, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.win.sort, c.sortErr
}

// WindowError is why the window could not be asked last time, or nil. For
// doctor.
func (c *Client) WindowError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.winErr
}
