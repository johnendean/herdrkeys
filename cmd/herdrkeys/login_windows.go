package main

import (
	"errors"
	"io"

	"golang.org/x/sys/windows/registry"
)

// The per-user Run key: started at login with no administrator rights, and
// no Task Scheduler entry to manage.
const (
	runKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue = "herdrkeys"
)

type platformLogin struct{}

func (platformLogin) register(dest string, _ io.Writer) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(runValue, `"`+dest+`" start`)
}

func (platformLogin) unregister() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(runValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

func (platformLogin) registered() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(runValue)
	return err == nil
}

// startsNow: a Run key only runs at the next login.
func (platformLogin) startsNow() bool { return false }

// startedThis is not known, and only matters where startsNow.
func (platformLogin) startedThis() bool { return false }

func (platformLogin) describe() string { return `HKCU\` + runKey + ` ` + runValue }
