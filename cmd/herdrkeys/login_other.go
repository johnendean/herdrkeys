//go:build !darwin && !windows

package main

import (
	"errors"
	"io"
)

// Linux is not a platform herdrkeys claims yet (ADR 0021).
type platformLogin struct{}

func (platformLogin) register(string, io.Writer) error {
	return errors.New("starting at login is not supported on this platform yet")
}
func (platformLogin) unregister() error { return nil }
func (platformLogin) registered() bool  { return false }
func (platformLogin) startsNow() bool   { return false }
func (platformLogin) startedThis() bool { return false }
func (platformLogin) describe() string  { return "none" }
