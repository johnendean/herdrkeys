# 23. Follow the Herdr desktop app, not the TUI

Date: 2026-12-26

## Status

Accepted

Supersedes ADR 0022. Amends ADR 0001 (the transport), ADR 0005 (where status
comes from) and ADR 0010 (where a project's colour comes from). Installing and
starting the daemon without the TUI is ADR 0024.

## Context

Herdr now has a desktop app. Its terminals run in herdr-core (`hc`), which
keeps them alive when the window closes; the window shows them in spaces and
tabs. herdrkeys followed the Herdr TUI over its socket. Supporting both the
TUI and the app was considered and rejected: one is enough to keep working,
and the app is where Herdr is going.

What the app offers was measured against herdr-app 0.1.21 and hc 0.1.23 on
macOS (spike/herdr-app-mod has the details):

- herdr-core's JSON-RPC `events.subscribe` answers with every terminal, then
  pushes every fact change in order, beats every 15 s, and says `missed` when
  a subscriber falls behind. Each program's status is its own word (OSC 7501):
  idle, working, done, blocked or error. Claude Code reports `blocked` with
  kind `permission` at a prompt, `working`, then `done` within a second of
  finishing.
- `turn` goes up each time the status leaves `working`, and the window
  records the turn you last looked at as the label `herdr.seen`. So a turn past
  it is one that finished unseen -- the TUI's `done` -- with no mod needed.
- `hc connect` carries the whole API over its stdin and stdout.
- Only the window knows which terminal has focus and the order it lists them
  in, and it pushes neither. `herdr-app ls` and `herdr-app status` say, in
  about 10 ms each. `herdr-app do agent.focus --terminal t3` switches focus,
  across tabs, but leaves the window behind other apps; bare `herdr-app`
  brings it forward, or opens it, and returns at once.
- Neither herdr-core nor the window exposes a colour for a space, and
  herdrcolor, which coloured projects, is a TUI plugin.

## Decision

herdrkeys follows the desktop app. A new client, `internal/herdrcore`,
replaces the TUI's socket client behind the daemon's existing interface, and
answers in the TUI's terms so nothing past it changes: a terminal's address
stands in for a pane ID, and herdr-core's facts are told as pane snapshots and
pane events.

- **Status is pushed.** The stream is herdr-core's own, through `hc connect`,
  so the socket's path and the Windows named pipe are hc's to find. It keeps a
  view that the daemon's half-second status poll reads without asking
  herdr-core anything. Falling behind means reconnecting for a fresh snapshot.
- **The window is asked every 2 s** for its order and focus. Only how soon a
  key shows focus moved by a click waits on it; an agent's news does not. With
  the window closed the keys still show status, in address order, with nothing
  focused.
- **A press** focuses with `agent.focus`, then runs bare `herdr-app` to bring
  the window forward, on every platform. The search for the terminal hosting
  the TUI goes, and with it `terminal_app`.
- **done** is a finished status (`done` or `idle`) whose turn is past
  `herdr.seen`; looked at, it is idle, as in the TUI. herdr-core's `error`
  wants you as much as `blocked` and reads as it.
- **A project's colour is derived**, by herdrcolor's own rule ported exactly:
  the folder's last name, SHA-256 to a preferred colour from its six, and
  collisions walking forward in name order. A project keeps the colour it had
  in the TUI's sidebar.

## Consequences

- One transport on every platform, and no socket path to configure:
  `socket_path` goes.
- Status no longer waits on a poll: a key changes when herdr-core says so.
- Typing does not move to the app. The mic key holds a system-wide chord for a
  dictation app, which only the OS can do, so the macOS Accessibility
  permission stays.
- An agent that sends no OSC 7501 status is not an agent to herdrkeys. The TUI
  could read some from the screen; herdr-core does not.
- A cd inside a terminal follows the foreground program's folder, so the git
  key and the colour follow it too.
- On Windows the daemon passes its right to take the foreground to the app
  first, the standard way round the foreground lock. Confirmed on a real PC with
  a CN001 and herdrkeys 0.3.4: a press brings the window to the front.
- herdrkeys was still installed and started by the TUI's plugin manager until
  ADR 0024.
