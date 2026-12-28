package main

import (
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/johnendean/herdrkeys/internal/board"
	"github.com/johnendean/herdrkeys/internal/config"
	"github.com/johnendean/herdrkeys/internal/daemon"
	"github.com/johnendean/herdrkeys/internal/herdrcore"
	"github.com/johnendean/herdrkeys/internal/host"
	"github.com/johnendean/herdrkeys/internal/keybow"
	"github.com/johnendean/herdrkeys/internal/remote"
)

// herdrClient is the Herdr desktop app, as the daemon asks it things.
type herdrClient struct{ *herdrcore.Client }

// Subscribe hands the daemon a stream, and never a nil one dressed as a
// Stream.
func (h herdrClient) Subscribe() (daemon.Stream, error) {
	stream, err := h.Client.Subscribe()
	if err != nil {
		return nil, err
	}
	return stream, nil
}

// newCore is the desktop app's client, finding hc and herdr-app where
// Herdr's installer puts them when PATH does not.
func newCore() *herdrcore.Client {
	c := herdrcore.New(remote.Find("hc"), remote.Find("herdr-app"))
	c.Find = remote.Find
	return c
}

// provisioner is package keybow, as the daemon provisions with it.
type provisioner struct{}

func (provisioner) ConsolePort() string { return keybow.ConsolePort(keybow.FindPorts()) }
func (provisioner) Inspect() (string, bool, bool) {
	d, ok := keybow.Inspect()
	return d.Path, d.MayWrite(), ok
}
func (provisioner) CopyFirmware(drive string) error { _, err := keybow.CopyFirmware(drive); return err }
func (provisioner) HardReset(console string) bool   { return keybow.HardReset(console) }

// newDaemon is the daemon with every real board and every real side effect.
func newDaemon(cfg config.Config, log *slog.Logger) *daemon.Daemon {
	self, _ := os.Executable()
	typist := &host.Typist{Self: self}
	core := newCore()
	d := daemon.New(cfg, herdrClient{core}, typist, log)
	d.Raise = func() {
		host.LetForeground()
		core.Raise()
	}
	d.Provisioner = provisioner{}

	d.AddBoard("keybow", func(now float64) (board.Device, error) {
		port := cfg.SerialPort
		if port == "" {
			port = keybow.DataPort(keybow.FindPorts())
		}
		if port == "" {
			d.MaybeProvision(now)
			return nil, nil
		}
		dev, err := keybow.Open(port)
		var refused *keybow.Error
		if errors.As(err, &refused) {
			// Herdrkeys firmware on another protocol -- an update moved the
			// protocol on. The board is ours (ADR 0004), so it is brought up
			// to date rather than left refused until someone redeploys.
			d.MaybeProvision(now)
		}
		if err != nil {
			return nil, err
		}
		return dev, nil
	})
	addCN001(d, cfg)
	return d
}

// nowSeconds is a monotonic clock in seconds, for commands that drive a
// daemon step by step.
var started = time.Now()

func nowSeconds() float64 { return time.Since(started).Seconds() }
