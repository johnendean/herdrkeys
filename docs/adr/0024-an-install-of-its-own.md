# 24. An install of its own, started at login

Date: 2026-12-26

## Status

Accepted

Amends ADR 0021: the binary is still fetched and checked against the tagged
commit's `checksums.txt`, but by herdrkeys' own install scripts, not the Herdr
TUI's plugin manager. Completes ADR 0023, which left installing and starting the
daemon without the TUI to this decision.

## Context

Since ADR 0023, herdrkeys follows the Herdr desktop app, but the TUI's plugin
manager still installed it, and the TUI's startup hook started it. So `herdr`
had to be installed for a keypad that never talks to it, and the daemon
started only when a TUI server did.

The desktop app has no equivalent to fill that role. Its add-ons are mods:
JavaScript folders copied into `~/.config/herdr-app/mods/`, shared through
GitHub and herdr.dev/mods, and installed by asking an agent to copy them. A
mod runs only while its view is shown, so it cannot be a daemon that must run
with the window closed. Nothing in the app installs or supervises a native
program. herdr-core, the one background program Herdr ships, installs with a
one-line `curl … | sh` or `irm … | iex`, and the app starts it.

## Decision

herdrkeys installs itself, the way herdr-core does:

- **One line**, `install.sh` on macOS and `install.ps1` on Windows. Each finds
  the latest release, downloads the platform's binary, refuses it unless its
  SHA-256 matches `checksums.txt` in the tagged commit, and runs the binary's
  `install`.
- **`herdrkeys install`** copies the binary to `~/.local/bin`, beside `hc` and
  `herdr-app` (`%LOCALAPPDATA%\Programs\herdrkeys` on Windows), registers it to
  start at login, and starts it. Running it again is safe.
- **On PATH.** `~/.local/bin` is shared and usually there already, so on macOS
  `install` only says when it is not. The Windows folder is herdrkeys' own and
  nothing else would add it, so there `install` adds it to the user's PATH in
  the registry, keeping the other entries as written, and `uninstall` takes it
  out. The system's PATH is never touched. (Added after 0.3.4, where `update`
  and `uninstall` were not found by name on Windows.)
- **Started at login** by the platform's own per-user mechanism, which runs
  `herdrkeys start`, exactly as the startup hook did:
  - macOS: a LaunchAgent, `dev.herdrkeys`, with `RunAtLoad` and
    `AbandonProcessGroup`, and no `KeepAlive`, since `start` detaches the
    daemon and exits.
  - Windows: a `herdrkeys` value under the per-user Run key. It needs no
    administrator rights.
- **`herdrkeys update`** reads the latest release from where GitHub's
  `/releases/latest` redirects, which needs no API and so has no rate limit.
  It makes the same checksum check, replaces the installed binary and starts
  it; the new build takes over from the old (ADR 0021). On macOS it starts it by
  loading the LaunchAgent again, not directly: a daemon started from a terminal
  is asked about, and allowed to type, as the app that terminal belongs to (ADR
  0017). It then waits to see the new daemon running, and loads the agent once
  more if it is not: macOS was once seen to kill a replaced binary's first start
  under launchd, with a launch constraint violation, and allow the next.
  `herdrkeys start` run by hand from the installed build goes the same way.
- **`herdrkeys uninstall`** unregisters, stops the daemon, blanking the boards,
  and removes the binary, keeping config and the log.
- **One config file**, in herdrkeys' own config directory. A file left in the
  TUI plugin's config directory is named by `doctor` and the log, not read.

`herdr-plugin.toml` and the fetch scripts go. The release workflow checks the
tag against `Version` in `cmd/herdrkeys/main.go` instead of the manifest.

## Considered Options

- **Keep the TUI plugin manager.** It keeps a dependency on a program
  herdrkeys no longer uses, and starts the daemon only with a TUI server.
- **A desktop-app mod that starts the daemon with `exec`.** A mod runs only
  while its view is on screen, and mods are trusted JavaScript copied in by
  hand or by an agent: no versioning or checksum for a native binary to ride
  on.
- **Homebrew and winget.** Each is a second release channel to keep in step,
  and neither is what Herdr itself uses. They can be added later on top of the
  same release assets.
- **launchd `KeepAlive` supervision on macOS.** It would restart a crashed
  daemon, but needs the daemon to run in the foreground under launchd, a
  different lifecycle from Windows. Kept as a later step if crashes warrant it.

## Consequences

- No `herdr` TUI is needed: the desktop app and herdrkeys' one-line install
  are the whole setup.
- The daemon starts at login, before the window is opened; it waits for
  herdr-core as it always has.
- A crashed daemon stays down until the next login or `herdrkeys start`, as it
  did under the startup hook.
- The binary is only ad-hoc signed, so macOS takes each release for a new
  program: after an update, the permission to type for the CN001 must be given
  again. ADR 0025 ends that with a stable signing identity.
- Updating is a command the person runs. Nothing checks for updates on its
  own.
- Moving from the plugin is two steps: install, then
  `herdr plugin uninstall herdrkeys`. The new build's start takes over from the
  plugin's daemon; until the plugin is removed, a TUI server starting would
  start the plugin's older build, which would take over back.
