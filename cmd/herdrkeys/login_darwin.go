package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// The LaunchAgent's label.
const agentLabel = "dev.herdrkeys"

type platformLogin struct{}

func agentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", agentLabel+".plist"), nil
}

func domain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

func esc(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// agentPlist runs `dest start` at login and once now. start detaches the
// daemon and exits, so launchd must not take the daemon down with it
// (AbandonProcessGroup), nor start it again (no KeepAlive).
func agentPlist(dest string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + agentLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + esc(dest) + `</string>
		<string>start</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>AbandonProcessGroup</key>
	<true/>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`
}

func launchctl(args ...string) error {
	out, err := exec.Command("launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %v: %s", args, bytes.TrimSpace(out))
	}
	return nil
}

func (platformLogin) register(dest string, _ io.Writer) error {
	path, err := agentPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(agentPlist(dest)), 0o644); err != nil {
		return err
	}
	launchctl("bootout", domain()+"/"+agentLabel) // whatever was loaded before
	// Just after a bootout, bootstrap can fail with an I/O error while
	// launchd finishes removing the old job.
	for attempt := 0; ; attempt++ {
		err = launchctl("bootstrap", domain(), path)
		if err == nil || attempt == 10 {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (platformLogin) unregister() error {
	path, err := agentPath()
	if err != nil {
		return err
	}
	launchctl("bootout", domain()+"/"+agentLabel)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (platformLogin) registered() bool {
	path, err := agentPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

// startsNow: bootstrap runs a RunAtLoad agent at once.
func (platformLogin) startsNow() bool { return true }

// startedThis: launchd names the job in what it runs, and is its parent. The
// name alone is inherited by whatever the daemon goes on to open.
func (platformLogin) startedThis() bool {
	return os.Getenv("XPC_SERVICE_NAME") == agentLabel && os.Getppid() == 1
}

func (platformLogin) describe() string {
	path, _ := agentPath()
	return "LaunchAgent " + path
}
