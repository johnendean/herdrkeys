// Package config is herdrkeys' configuration, and where things live on disk.
//
// One config file, in herdrkeys' own config directory, however the daemon was
// started (ADR 0024). While herdrkeys was a Herdr TUI plugin it was read from
// the plugin's config directory first; a file left there is named, not read.
//
// State lives in one place too, so the log is always where doctor says.
package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// Name is the folder herdrkeys' config and state live in.
const Name = "herdrkeys"

// FileName is the config file's name, wherever it lives.
const FileName = "config.toml"

// Env is the environment, so tests can stand in for it.
type Env struct {
	Getenv func(string) string
	GOOS   string
	Home   string
}

// System is the real environment.
func System() Env {
	home, _ := os.UserHomeDir()
	return Env{Getenv: os.Getenv, GOOS: runtime.GOOS, Home: home}
}

// UserConfigDir is herdrkeys' own config directory: `%APPDATA%\herdrkeys` on
// Windows, following Herdr's own convention there, and
// `$XDG_CONFIG_HOME/herdrkeys` (`~/.config/herdrkeys`) elsewhere.
func (e Env) UserConfigDir() string {
	if e.GOOS == "windows" {
		if appData := e.Getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, Name)
		}
	}
	return filepath.Join(e.xdg("XDG_CONFIG_HOME", ".config"), Name)
}

// StateDir is where the log lives: `%LOCALAPPDATA%\herdrkeys` on Windows,
// `$XDG_STATE_HOME/herdrkeys` elsewhere.
func (e Env) StateDir() string {
	if e.GOOS == "windows" {
		if local := e.Getenv("LOCALAPPDATA"); local != "" {
			return filepath.Join(local, Name)
		}
	}
	return filepath.Join(e.xdg("XDG_STATE_HOME", filepath.Join(".local", "state")), Name)
}

func (e Env) xdg(variable, fallback string) string {
	if dir := e.Getenv(variable); dir != "" {
		return dir
	}
	return filepath.Join(e.Home, fallback)
}

// oldPluginDir is where Herdr kept the TUI plugin's config by default:
// beside Herdr's own config, `~/.config/herdr` or `%APPDATA%\herdr`.
func (e Env) oldPluginDir() string {
	herdr := filepath.Join(e.xdg("XDG_CONFIG_HOME", ".config"), "herdr")
	if e.GOOS == "windows" {
		if appData := e.Getenv("APPDATA"); appData != "" {
			herdr = filepath.Join(appData, "herdr")
		}
	}
	return filepath.Join(herdr, "plugins", "config", Name)
}

// Location is the config file in effect.
type Location struct {
	Path   string // whether or not it exists
	Exists bool
	// Stranded is a config file the TUI plugin read, which is not read now,
	// or "".
	Stranded string
}

// Resolve is the config file, in herdrkeys' own config directory.
func (e Env) Resolve() Location {
	loc := Location{Path: filepath.Join(e.UserConfigDir(), FileName)}
	loc.Exists = isFile(loc.Path)
	if old := filepath.Join(e.oldPluginDir(), FileName); isFile(old) {
		loc.Stranded = old
	}
	return loc
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
