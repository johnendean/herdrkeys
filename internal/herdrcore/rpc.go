package herdrcore

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/johnendean/herdrkeys/internal/noconsole"
)

// Generation is the herdr-core protocol generation herdrkeys speaks.
const Generation = 1

// DefaultTimeout bounds one request to herdr-core.
const DefaultTimeout = 5 * time.Second

// dial opens a connection to herdr-core: `hc connect`, which carries the API
// over its stdin and stdout. Through hc rather than to the socket, so the
// socket's path, and the named pipe on Windows, are hc's to find (ADR 0023).
// A variable so tests can stand in for herdr-core.
var dial = func(hc string) (io.ReadWriteCloser, error) {
	cmd := exec.Command(hc, "connect")
	noconsole.Set(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("hc connect: %w", err)
	}
	return &process{cmd: cmd, in: in, out: out}, nil
}

// process is a running `hc connect`.
type process struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  io.ReadCloser
	once sync.Once
}

func (p *process) Read(b []byte) (int, error)  { return p.out.Read(b) }
func (p *process) Write(b []byte) (int, error) { return p.in.Write(b) }

// Close ends hc: closing its input is enough, and a kill makes sure.
func (p *process) Close() error {
	p.once.Do(func() {
		p.in.Close()
		if p.cmd.Process != nil {
			p.cmd.Process.Kill()
		}
		p.cmd.Wait()
	})
	return nil
}

// conn is one JSON-RPC connection: one message per line.
type conn struct {
	rw   io.ReadWriteCloser
	r    *bufio.Reader
	next int
}

// message is any line herdr-core sends: a response, or a notification.
type message struct {
	ID     *int            `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
		Data    struct {
			Kind string `json:"kind"`
		} `json:"data"`
	} `json:"error"`
}

func open(hc string) (*conn, error) {
	rw, err := dial(hc)
	if err != nil {
		return nil, err
	}
	c := &conn{rw: rw, r: bufio.NewReaderSize(rw, 1<<16)}
	var hello struct {
		Generation int `json:"generation"`
	}
	if err := c.call("hello", map[string]any{}, &hello, DefaultTimeout); err != nil {
		c.Close()
		return nil, err
	}
	if hello.Generation != Generation {
		c.Close()
		return nil, fmt.Errorf("herdr-core speaks protocol generation %d; herdrkeys speaks %d", hello.Generation, Generation)
	}
	return c, nil
}

func (c *conn) Close() error { return c.rw.Close() }

// read is the next line, as a message.
func (c *conn) read() (message, error) {
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		if errors.Is(err, io.EOF) {
			return message{}, errors.New("herdr-core closed the connection")
		}
		return message{}, err
	}
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		return message{}, fmt.Errorf("herdr-core sent something that is not JSON: %w", err)
	}
	return m, nil
}

// call sends one request and waits for its answer, up to timeout: past it
// the connection is closed, so a herdr-core that has stopped answering
// cannot hang the daemon.
func (c *conn) call(method string, params, result any, timeout time.Duration) error {
	c.next++
	id := c.next
	request, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return err
	}
	timer := time.AfterFunc(timeout, func() { c.rw.Close() })
	defer timer.Stop()
	if _, err := c.rw.Write(append(request, '\n')); err != nil {
		return fmt.Errorf("herdr-core %s: %w", method, err)
	}
	for {
		m, err := c.read()
		if err != nil {
			return fmt.Errorf("herdr-core %s: %w", method, err)
		}
		if m.ID == nil || *m.ID != id {
			continue // a notification, or an answer to something else
		}
		if m.Error != nil {
			return fmt.Errorf("herdr-core %s: %s", method, m.Error.Message)
		}
		if result == nil {
			return nil
		}
		if err := json.Unmarshal(m.Result, result); err != nil {
			return fmt.Errorf("herdr-core %s: unexpected answer: %w", method, err)
		}
		return nil
	}
}
