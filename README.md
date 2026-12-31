# herdrkeys

[![CI](https://github.com/johnendean/herdrkeys/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/johnendean/herdrkeys/actions/workflows/ci.yml?query=branch%3Amain)

Bind a [Pimoroni Keybow 2040](https://shop.pimoroni.com/products/keybow-2040),
a Soomfon CN001, or both, to the [Herdr](https://herdr.dev) desktop app. The
keys show what every agent is doing; pressing one jumps to it. On macOS and
Windows.

```
[12 m mic    ] [13 e return ] [14 r git    ] [15 f fn      ]   <- the feature row
[ 8 -        ] [ 9 -        ] [10 -        ] [11 -         ]
[ 4 -        ] [ 5 -        ] [ 6 -        ] [ 7 -         ]
[ 0 w working] [ 1 B blocked] [ 2 i idle   ] [ 3 -         ]
```

## What it does

The keys mirror the agents in the Herdr window, in the order it lists them: the
first agent is key 0, the second key 1, and so on along the bottom three rows.
Close one and the agents below move up, exactly as they do on screen, so the key
to press is the one in the position you can already see.

The keys follow whichever sort is chosen beside the window's Agents title, a
couple of seconds after it changes:

- **Priority**, Herdr's default, puts the agent that needs you most first, so
  the keys move as agents work.
- **Grouped by space** goes by space, then tab, so a key stays with its agent
  until one is opened, closed or moved. Choose this one to learn where your
  agents are.

Pinned agents come first under either. A sub-agent has no key of its own unless
you pin it: its parent's key blinks red when it needs you. See
[ADR 0026](docs/adr/0026-the-keys-follow-the-windows-sort.md).

A key's colour is its agent's lifecycle state:

| State     | Colour                      | Meaning |
| --------- | --------------------------- | ------- |
| `idle`    | its project's colour, dim   | ready for input |
| `working` | amber                       | busy |
| `blocked` | red, **blinking**           | waiting on you: an approval or a question |
| `done`    | its project's colour, bright, **blinking** | finished work you have not looked at yet |
| `unknown` | dim blue                    | an agent is there but Herdr cannot classify it |

Focus is shown by **brightness**, never by hue. Motion means one thing:

> If a key is **moving**, that agent wants you.

|            | steady — needs nothing | blinking — wants you |
| ---------- | ---------------------- | -------------------- |
| **whose**  | `idle` — project colour | `done` — project colour |
| **what**   | `working` — amber       | `blocked` — red |

The two that blink are exactly the two the function key jumps to, so the board
reads in two passes. Anything moving needs you, and its hue says which kind:
your project's colour for work finished and unseen, red for an agent stopped
and waiting. Anything steady needs nothing, and its hue says whether it is
yours and idle, or merely busy.

So hue carries identity where knowing *which* agent is the useful thing, and
state where what is happening matters more than whose it is. That matters more
than it sounds, because the keys renumber as agents come and go -- the colour is
what tells you which key is which. `unknown` keeps its dim blue: a fault report,
not an agent at work.

`idle` and `done` share a hue, and are never mistakable: done is seven times
brighter and it is the only one of the two that moves.

A project is the last name in its agent's folder, and its colour comes from
that name by [herdrcolor](https://github.com/johnendean/herdrcolor)'s rule: a
hash picks one of six, and projects on screen together that would share one
are spread across the rest. So a project wears the colour it wore in the Herdr
TUI's sidebar. `doctor` lists each project's colour, since the board cannot
say. See [ADR 0023](docs/adr/0023-follow-the-herdr-desktop-app.md).

Press a key to focus that agent -- and to bring the Herdr window forward, or
open it, because focusing an agent you cannot see is not focusing it. With the
window closed the keys still show every agent's status.

One row of four holds no agents. Twelve keys is more grid than the agents have
ever asked for, and the fourth row is worth more as keys that do something else.

The **function key** (slot 15) is one of them. Press it to jump to the next agent
that wants you: `blocked` first, then `done`, wrapping from wherever you are. If
nothing wants you it flashes rather than doing nothing, so you know it heard you.
It is also the only key that shows whether the daemon can see Herdr at all --
dark keys otherwise mean "no agents", which is not the same thing.

The **microphone key** (slot 12) is another. Hold it to dictate with Wispr
Flow: the keypad holds down the **dictation chord** for as long as your finger
is down, which is what Flow's push-to-talk listens for, and lets go when you
do. **Tap it instead and the microphone latches open** until you tap again --
for anything longer than a sentence, or when you would rather not hold a key
down.

The chord is Right Option on macOS and Ctrl+Win on Windows (where Right Alt is
AltGr on many layouts), and `dictation_chord` in `config.toml` changes it --
`"ctrl+win"`, `"right_alt"`, `"f13"`. It has to match the binding Flow listens
for, so `doctor` reads Flow's own settings and says when the two disagree.

Steady bright cyan means held; a **pulsing** cyan means latched, because the only
real risk of latching is forgetting it is on. A latch also gives up on its own
after five minutes: nothing on the board can tell whether Flow is still
listening, and a chord held down all afternoon would turn every keystroke into
a shortcut.

There is one microphone, however many boards are attached: open it on either
board and both show it, and either board's keys close it. Whether a press is a
hold or a tap is decided by the daemon, so a keypad showing "no host" will not
dictate. The Keybow types the chord itself, when the daemon tells it to, so it
needs no permission; the CN001 cannot type, so the daemon types for it -- see
below.

The **return key** (slot 13) sits beside it and types Return, so sending what
you just dictated is the key next to the one you dictated with. It is a dimmer
cyan than the microphone -- the two are one tool -- and brightens while pressed.
**Pressed while the microphone is open, it closes the microphone and types
nothing**: Flow has not inserted the text yet, and a Return then would send the
prompt without it. Press again once the text is there.

The **git key** (slot 14) opens the most specific place the focused agent's
repository has, in a browser:

1. **the agent's pull request** -- an open one, draft or not, from the branch its
   directory has checked out;
2. otherwise **the repository's open pull requests**, if there are any -- never
   one of them on its own, because a pull request for another branch is not
   this agent's work;
3. otherwise **the repository's page**, as before.

It follows focus rather than remembering a repository of its own, so what it
opens is whatever you are looking at. Any remote that names a host has a page --
GitHub, GitLab, Bitbucket, a forge of your own -- because the rewrite from
`git@host:o/r` to `https://host/o/r` is the same everywhere; there is no list of
supported hosts to be missing from.

Pull requests are GitHub's, found by asking [`gh`](https://cli.github.com/) when
you press, which takes about half a second. The key goes brighter while it asks,
and the rest of the board carries on. Without `gh`, logged out, offline, on
another host, or after three seconds of waiting, the key opens the page exactly
as it always did -- `gh` is optional, never a dependency. See ADR 0013.

**Bright violet means there is a page; dim violet means there is not** -- so you
know before you press -- though not whether there is a pull request, because
finding that out means asking GitHub, which is done on a press and never in the
background. The key is never dark, which would read as no daemon at all. It
changes as you move between agents.

On the CN001, a page on **github.com, gitlab.com, bitbucket.org or
codeberg.org** wears that service's logo, in white on its brand colour, instead
of the violet, so you also know where a press will take you. While a press is
looking, the logo gets a light border. Any other host -- a self-hosted GitLab,
GitHub Enterprise -- keeps the violet: the host name cannot prove which service
it is, and a wrong logo is worse than none. The Keybow is unchanged. See ADR 0018.

That colour is read straight out of `.git/config` rather than by running git:
the frame is rebuilt on every pass of the loop, at least twice a second, and
`git remote get-url` costs 14.2ms against 0.055ms for the file. A subprocess
there would sit between every status poll and the LEDs, and a git that hung
would freeze all sixteen keys rather than just this one.

Reading the file understands plain remotes and not git's `include.path` or
`insteadOf` rewrites, so a press falls through to git itself when the file says
nothing. The key therefore under-promises rather than over-promises: it can be
dim somewhere that still opens. A press that genuinely finds nothing flashes
*that* key, the way the function key flashes when nothing wants you.

## The Soomfon CN001

The CN001 is a second board: fifteen keys behind one LCD panel. Plug it in and
the daemon finds it; with both boards attached, both show the same agents and a
press on either means the same thing.

```
[ 0      ] [ 1      ] [ 2      ] [ 3      ] [ 4      ] | 5h session
[ 5      ] [ 6      ] [ 7      ] [ 8      ] [ 9      ] | week
[12 mic  ] [13 ret  ] [15 fn   ] [14 git  ] [ plan   ] | reset in
```

Agents read left to right across the top two rows, like the agents pane
beside it, so it shows the first ten; the eleventh and twelfth are on the
Keybow only, though the function key pressed on either board still reaches
them. The feature row is the bottom row: the microphone and return keys at its
left, each drawing its symbol in the microphone's cyan, then the function and
git keys, and in the corner beside the strip the **plan key**. The strip
to the right reports nothing when pressed; it shows a plan's usage, and the
plan key says whose.

**The strip** shows how much of a plan's limits you have used, and **the plan
key** wears that plan's logo. Press it to show the next plan; it starts on the
first every time the daemon does. For **Claude**, the 5-hour session is at the
top and the weekly limit in the middle, each as a gauge with its percentage,
and at the bottom how long until you can work again. For **Copilot**, the top
is the month's premium requests, the middle is dark, and the bottom counts
down to the monthly reset. A gauge turns amber at 80% and red once the limit is
spent, and the countdown turns red with it -- but only if that stops you:
where Copilot lets you pay past the allowance, it stays grey.

Only the plan on the strip is asked about, once a minute while a CN001 is
attached, and straight away when you switch to it if its reading is due.
Claude's usage comes from Anthropic using Claude Code's own sign-in, and
Copilot's from GitHub using the `gh` CLI's login; both are read and never
changed. Claude Code's sign-in is read on macOS from the Keychain -- the first
time, macOS may ask whether `security` may read `Claude Code-credentials`;
allow it -- and on Windows from `%USERPROFILE%\.claude\.credentials.json`,
which `doctor` names. The strip stays dark until a plan's usage is first known,
and goes grey when its reading is more than five minutes old. `doctor` reports
each plan, and `plans` in `config.toml` chooses which are shown and in what
order; `plans = []` turns the strip off. See ADRs 0019 and 0020.

The CN001 cannot type, so the daemon types for it. **On Windows that needs
nothing**, though Windows will not let it type into a window running as
administrator. **On macOS it needs Accessibility permission**. The first time
you press its microphone or return key without it, the daemon asks macOS, the
key flashes, and the log names the binary to allow in System Settings > Privacy
& Security > Accessibility. Until then those two keys draw their symbols in
grey. Once you have allowed it, press either key again: macOS only lets a newly
started process use the grant, so that press restarts the daemon in place, and
the one after it types. The binary is unsigned, so macOS ties the grant to the
exact build, and **every update needs it granting again** -- the grey keys say
so. Dictating on the Keybow never needs it. If the daemon crashes
mid-dictation, Flow keeps listening until the daemon next starts -- the first
thing it does is let go -- or until you tap the chord's keys yourself. See ADR
0017.

It says exactly what the Keybow says -- moving means this agent wants you --
but where the Keybow can only colour a key, the CN001 can draw on it. So every
agent key is its project's colour, as in the sidebar, and a **mark** on a dark
badge says what the agent is doing:

| State     | CN001 |
| --------- | ----- |
| `idle`    | its project's colour, no mark |
| `working` | a spinner, amber, frozen |
| `blocked` | `!`, red, **blinking** |
| `done`    | a tick, green, **blinking** |
| `unknown` | `?`, blue |

A key whose agent has no project colour is grey behind its mark; a focused key
has a light border. Project colours are herdrcolor's palette exactly; the Keybow
has to saturate them to tell them apart on its LEDs, and the LCD does not. Mark
colours are deliberately strong and *not* Catppuccin, which is herdrcolor's
palette: a pastel means *whose*; a saturated colour means *what*. The spinner
does not turn, because on both boards only an agent that wants you moves. See
[ADR 0014](docs/adr/0014-boards-that-cannot-run-our-code-are-drawn-by-the-host.md)
and [ADR 0016](docs/adr/0016-the-cn001-draws-a-mark-for-state.md).

**Quit Soomfon's own Stream Controller app first**: it holds the device, and
`doctor` will say so. Nothing is installed for the CN001 either -- it is
driven through IOKit on macOS and `hid.dll` on Windows, and its keys are drawn
and encoded as JPEGs by herdrkeys itself (ADR 0021).

**A crashed daemon leaves the panel lit.** The Keybow notices six seconds of
silence and shows "no host"; the CN001 keeps whatever it was last sent,
indefinitely. A clean stop -- `herdrkeys stop`, `kill`, ctrl-c -- blanks it.

## Install

On macOS:

```bash
curl -fsSL https://raw.githubusercontent.com/johnendean/herdrkeys/main/install.sh | sh
```

On Windows, in PowerShell:

```powershell
powershell -c "irm https://raw.githubusercontent.com/johnendean/herdrkeys/main/install.ps1 | iex"
```

That is the whole install, x86_64 or arm64, the same pattern Herdr's own
installers use. You need the Herdr desktop app, and nothing else: herdrkeys is
a single binary. The script downloads the latest release for your platform,
refuses it unless its SHA-256 matches `checksums.txt` in the tagged commit, and
runs its `install`, which:

- copies it to `~/.local/bin/herdrkeys`, beside Herdr's `hc` and `herdr-app`
  (`%LOCALAPPDATA%\Programs\herdrkeys\herdrkeys.exe` on Windows);
- on Windows, adds that folder to your user PATH, so `herdrkeys` runs by name in
  any terminal opened afterwards;
- starts it at login: a LaunchAgent, `~/Library/LaunchAgents/dev.herdrkeys.plist`,
  on macOS, and a `herdrkeys` value under
  `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` on Windows;
- starts it now. With a Keybow plugged in, the daemon writes the firmware,
  resets the board so `boot.py` takes effect, and connects, with no replugging.
  A Keybow already running older herdrkeys firmware is brought up to date the
  same way.

Run the line again to reinstall. `HERDRKEYS_VERSION=0.3.5` before it installs a
particular release. See [ADR 0024](docs/adr/0024-an-install-of-its-own.md).

### Update

```bash
herdrkeys update
```

installs the latest release, if it is newer, with the same checksum check, and
starts it. There is one daemon, and a start from a different build asks the
running one to stop and takes over from it.

If Windows does not find `herdrkeys`, open a new terminal. Releases up to 0.3.4
did not add it to your PATH: run the install line again, or use the full path,
for `uninstall` too:

```powershell
& "$env:LOCALAPPDATA\Programs\herdrkeys\herdrkeys.exe" update
```

macOS keeps the permission to type from the CN001 across updates. The one
exception is updating from 0.3.1 or earlier, which were not signed with a
Developer ID: allow it once more, under System Settings > Privacy & Security >
Accessibility:

1. Remove every old `herdrkeys` entry with **−**. Switching one off and on is
   not enough: it is for the build it was added for.
2. Click **+**, press Cmd+Shift+G, enter `~/.local/bin/herdrkeys`, add it and
   check it is switched on.
3. Press the CN001's microphone key. That press restarts the daemon to use the
   permission; the next one types.

### Uninstall

```bash
herdrkeys uninstall
```

stops it starting at login, stops the daemon, blanking the boards, and removes
the binary, and on Windows its PATH entry. Your config and the log are kept.

**Moving from the Herdr TUI plugin.** Before 0.3, herdrkeys was a plugin of the
Herdr TUI. After installing as above, remove it with
`herdr plugin uninstall herdrkeys`. A `config.toml` you kept in the plugin's
config directory is no longer read: `doctor` names it and where to move it.

**If your Keybow already carries firmware of your own**, herdrkeys will not
touch it. The keypad stays dark and the log tells you to run:

```bash
herdrkeys adopt
```

which copies what is on the board into `salvage/` beside your config --
timestamped, so it never overwrites an earlier rescue -- and only then takes the
board over. See [ADR 0004](docs/adr/0004-provision-only-with-consent.md).

From a checkout instead, with Go installed:

```bash
go build -o bin/herdrkeys ./cmd/herdrkeys   # bin/herdrkeys.exe on Windows
bin/herdrkeys run                           # run the daemon in the foreground
bin/herdrkeys install                       # or install this build, started at login
bin/herdrkeys deploy                        # write device/ to the Keybow
```

`herdrkeys doctor` tells you which half is unhappy:

```
config file      /Users/you/.config/herdrkeys/config.toml  (absent, using defaults)
herdr-core       /Users/you/.local/bin/hc  ok  (3 terminals, 2 agents)
herdr window     /Users/you/.local/bin/herdr-app  open, focus on t2
key order        by space, as the Herdr window sorts its agents
colours          from each agent's folder: herdrkeys #a6e3a1, api-server #94e2d5
git key          https://github.com/you/herdrkeys/pulls
keybow           /dev/cu.usbmodem1144403  (console /dev/cu.usbmodem1144401)  in use by the running daemon (pid 24584)
cn001            serial 470B03784011  ok, opens alongside the running daemon (pid 24584)
usage claude     ok  (5H 20%, WEEK 11%; credential: the Keychain item Claude Code-credentials)
usage copilot    ok  (MONTH 12.5%, overage allowed; credential: the gh CLI's login)
dictation chord  right_alt  (matches Wispr Flow's push-to-talk)
install          0.3.5 at /Users/you/.local/bin/herdrkeys, starts at login (LaunchAgent /Users/you/Library/LaunchAgents/dev.herdrkeys.plist)
daemon           running, pid 24584  (0.3.5, /Users/you/.local/bin/herdrkeys)
log              /Users/you/.local/state/herdrkeys/herdrkeys.log
raise            the Herdr window, on a press
```

Only one process can hold the keypad's serial port, so when the daemon is
already running `doctor` reports the port as in use rather than probing it. A
board that is not attached is fine as long as the other one is.

## Developing without hardware

```bash
go test ./...          # no keypad and no running Herdr required
bin/herdrkeys tui      # the whole daemon against a keypad drawn in the terminal;
                       # type 0-9 a-f to simulate a key press
pip install pytest && python -m pytest tests   # the CircuitPython firmware
```

The interesting logic -- key ordering, settling, attention ordering -- is a
pure function of plain data, so it is tested against a real 99-event recording
of a live Herdr session in `internal/state/testdata/`. The Herdr client is
tested against a stand-in herdr-core and window, with event shapes recorded
from herdr-core 0.1.23. Tests that need the hardware are opt-in:
`HERDRKEYS_LIVE_KEYBOW=1` and `HERDRKEYS_KEYBOW_PORT=COM4` talk to a Keybow,
and `HERDRKEYS_LIVE_CN001=1` draws on a CN001.

The firmware stays CircuitPython, so `tests/` still runs `device/code.py` under
CPython against stand-in libraries. `scripts/bake_logos.py` turns
`assets/logos/*.svg` into the masks the CN001's drawing embeds.

Releases are cut on a Mac with the Developer ID Application certificate in its
keychain ([ADR 0025](docs/adr/0025-signed-with-a-developer-id.md)):

1. Set `Version` in `cmd/herdrkeys/main.go` and run
   `go run ./tools/release -sign`, which builds into `dist/`, signs the macOS
   binaries and rewrites `checksums.txt`. Keep `dist/`: signing again gives
   different bytes, and so different sums.
2. Once that commit is on `main`, upload the same binaries to a draft:
   `gh release create v1.2.3 --draft --title v1.2.3 --notes "" dist/*`.
3. Push the `v1.2.3` tag. CI rebuilds from it and publishes the draft, unless a
   binary differs from the sums or, signature aside, from its own build.

## Configuration

Everything has a working default, and the config file is optional.

The config file is `~/.config/herdrkeys/config.toml` on macOS and
`%APPDATA%\herdrkeys\config.toml` on Windows, and `doctor` prints it. The log
always lives in `~/.local/state/herdrkeys/` (`%LOCALAPPDATA%\herdrkeys\` on Windows), so
it is in one place whoever started the daemon. Beside it is the lock that keeps
herdrkeys to one daemon. Nothing else is kept between runs -- the keys are
wherever Herdr's list puts them, so there is nothing to remember.

### Which Herdr

There is one keypad, so there is one daemon, and it follows the herdr-core the
desktop app uses: whichever `hc connect` reaches, so `HC_SESSION` in the
daemon's environment picks another. It finds `hc` and `herdr-app` on PATH, or
where Herdr's installers put them: `~/.local/bin` on macOS,
`%LOCALAPPDATA%\Programs\herdr-core` and `herdr-app` on Windows. It keeps
looking, so Herdr can be installed after herdrkeys. While it cannot reach
herdr-core the function key pulses red, and the log says why.

```toml
settle_ms         = 300     # how long a state must hold before it lights up
status_poll_ms    = 500     # how often to fold what herdr-core has said into the keys
provision         = true    # write firmware to an unprovisioned board
reconcile_seconds = 30      # how often to re-sync against herdr-core
activate_terminal = true    # bring the Herdr window forward when focusing an agent
serial_port       = ""      # override the auto-discovered data port
cn001_brightness  = 80      # the CN001's panel, 0-100
plans             = ["claude", "copilot"]  # the CN001 strip's plans, in order; [] is off (ADR 0020)
dictation_chord   = ""      # the keys Flow listens for; "" is this platform's default
```

`terminal_app` and `socket_path` were for the Herdr TUI and no longer do
anything; `doctor` says so if they are set.

Keys are numbered row-major with key 0 bottom-left, following PMK's own
`number_to_xy`. To turn the board, set `ROTATION` in `device/code.py` to 0, 90,
180 or 270 degrees anticlockwise from the orientation Pimoroni ships it in,
rebuild, then `bin/herdrkeys deploy` -- the firmware travels inside the binary.
Orientation lives on the device and only there; the host knows nothing about it
and only ever talks in slot numbers.

## How it fits together

```
Keybow 2040 ──usb_cdc data, JSON lines──┐
   code.py: palette + animation only    │
                                        │
Soomfon CN001 ──vendor HID, JPEGs───────┤
   internal/cn001: marks + animation,   │
   on the host                          ▼
                                   herdrkeys daemon
                                   ordering, settling, attention
                                        │
                                        ▼
            the Herdr desktop app (ADR 0023)
                  herdr-core, JSON-RPC through `hc connect`:
                    events.subscribe (pushed, the status source)
                  the window, through `herdr-app`:
                    ls + status every 2 s (order and focus)
                    the sort chosen, from its shared.json (ADR 0026)
                    do agent.focus, then raise, on a press
```

The board is deliberately dumb: it renders frames and reports presses. It knows
nothing about agents and holds no policy. A frame is a 16-character string, one character per
key, carrying *meaning* rather than colour -- so what red looks like is decided
in one place, on the device.

Frames are absolute rather than deltas, so a dropped byte or a board reset
self-heals on the next frame.

The CN001 runs no code of ours, so for it the same job -- turning a frame's
meanings into what the keys show -- is done on the host, by `internal/cn001`, and
nowhere else. It is redrawn key by key, only where something changed.

Design decisions worth the context are in [`docs/adr/`](docs/adr/); the
vocabulary is in [`CONTEXT.md`](CONTEXT.md).

## Notes

- The previous firmware on the board (a 4-layer HID keyboard: numpad, media
  keys, mixxx) is saved in [`salvage/`](salvage/). HID is left enabled in
  `boot.py`, so restoring those layers later needs no power cycle.
- Herdr's event backlog is bounded, rate-limited, and not a complete history,
  which is why the daemon reconciles against `session.snapshot` rather than
  trusting the stream, and ignores replayed events entirely. See ADR 0002.
- The Catppuccin pastels herdrcolor uses cannot be shown raw: scaled to idle
  brightness their channel spread is 6-12 counts out of 25, and green against
  teal differs by one -- six dim whites. The firmware saturates them first,
  which puts the closest pair 12 counts apart. See ADR 0010.
- `working` briefly breathed its project colour (ADR 0011) and was reverted a
  day later after testing it on the board: motion spread across the busy states
  does not make a board more informative, it makes the one key that matters
  harder to find. ADR 0012 records what that cost and bought.
- Keys are positions in Herdr's agent list rather than bindings an agent keeps.
  ADR 0002 chose the opposite and ADR 0009 supersedes it: the memory that turned
  out to matter is the position you can see on screen, not a key an agent
  claimed days ago.
- Colour does not wait on that stream at all. Measured against a live session,
  it replays its backlog at ten events a second and then goes quiet -- 140
  seconds, five real status changes, no events -- so agent status is polled with
  `agent.list`, which costs 0.22ms a call. The stream is kept because it is
  instant when it does deliver. See ADR 0005.
- The keypad types two things, the dictation chord held and Return, and only
  when the daemon says to, naming the chord on every hold (protocol 3): the daemon decides hold from tap, the latch and its
  five-minute timeout, for every board at once. The Keybow still lets go by
  itself on a frame that stops naming a microphone and on the host going quiet
  -- a chord left held down by a dead daemon would turn every later keystroke
  into a shortcut. If `adafruit_hid` is missing from the board's `lib/`, the
  grid still works and dictation quietly does not. See ADRs 0006 and 0017.
- The daemon resends the current frame every two seconds even when nothing has
  changed. The board discards a frame older than six seconds and falls back to
  showing no host, so a dead daemon cannot leave stale agent states lit.
- The keypad's port is never waited on for readiness. A daemon that had
  outlived a week of unplugs was once found still writing frames -- so the LEDs
  looked perfect -- while kqueue had stopped reporting its descriptor readable.
  Every press went unread, and because writing still worked, nothing in the log
  said so. On macOS the port is now read on a goroutine of its own with a
  tenth-of-a-second VTIME, so a read returns that often whether or not anything
  says it can; on Windows the read is an overlapped operation that completes
  when a byte arrives. See ADR 0007, which also says what to capture if it ever
  recurs.
- On Windows a read waiting for a key press must never hold up a frame: Go's
  files allow one read or write at a time, which on the first board meant every
  frame waited for a press. The serial port and the CN001 do their own
  overlapped I/O for that reason.
