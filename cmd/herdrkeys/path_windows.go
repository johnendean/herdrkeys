package main

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const managesPath = true

// environmentKey holds the user's own variables; the system's PATH is
// elsewhere, needs an administrator, and is never touched. A variable so
// tests can use a key of their own.
var environmentKey = `Environment`

func addToUserPath(dir string) error      { return editUserPath(dir, withEntry) }
func removeFromUserPath(dir string) error { return editUserPath(dir, withoutEntry) }

// editUserPath rewrites the user's PATH in the registry, keeping its type and
// its %VARIABLES% unexpanded. os.Getenv would give the system's and the user's
// joined and expanded, and setx cuts a long one short.
func editUserPath(dir string, edit func(value, dir string, expand func(string) string) string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, environmentKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	value, kind, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		value, kind = "", registry.EXPAND_SZ
	} else if err != nil {
		return err
	}
	edited := edit(value, dir, func(s string) string {
		if full, err := registry.ExpandString(s); err == nil {
			return full
		}
		return s
	})
	if edited == value {
		return nil
	}
	if kind == registry.SZ {
		err = k.SetStringValue("Path", edited)
	} else {
		err = k.SetExpandStringValue("Path", edited)
	}
	if err != nil {
		return err
	}
	announceEnvironment()
	return nil
}

var sendMessageTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")

// announceEnvironment tells Explorer to read the variables again, so a
// terminal opened from now on has them without signing out.
func announceEnvironment() {
	const (
		hwndBroadcast   = 0xffff
		wmSettingChange = 0x001a
		smtoAbortIfHung = 0x0002
	)
	name, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	sendMessageTimeout.Call(hwndBroadcast, wmSettingChange, 0,
		uintptr(unsafe.Pointer(name)), smtoAbortIfHung, 1000, 0)
}
