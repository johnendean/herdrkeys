# Spike: can herdrkeys live in the Herdr app as mod + daemon?

Run 2026-12-24 against herdr-app 0.1.21, hc 0.1.23, macOS. The mod is
`main.js` + `mod.json`; `probe.sh` drives it from outside as the daemon would.

## 1. Does a mod start with the app?

No. A mod starts only when it is first **shown**, then stays alive while its
block exists, even hidden.

- Installing the folder did not dock it anywhere: the shipped `main` layout
  is read-only and rebuilt on every start, so it never takes third-party mods.
  Docking needs a personal layout (`layout.clone`).
- Opened as a background tab (`tab.new {mod, focus:false}`) it did not start
  until the tab was selected once. After switching away it kept running.
- Not tested: whether it starts again after an app restart without the tab
  being shown. The guide implies it does not.

## 2. Can an outside process reach it?

| Channel | Hidden | Shown | Carries data |
|---|---|---|---|
| `herdr-app do herdrkeys-spike.<cmd>` → `nextCommand()` | no: "unknown command … need the mod loaded" | yes | no: the JSON args are dropped, only the name arrives |
| file in `data/herdrkeys-spike/inbox/` → `watchFolder()` | yes | yes | yes |

The file inbox is the channel. Mod → daemon goes the same way (`state.json`).

## 3. Is the project colour visible?

No. `agents()` gives address, status, focused, space/tab name and index,
pane, title, since; `spaces()` gives name, folder, branch, machine, status.
The only colours anywhere are the **program icon's** (`program.color/tile/tint`,
e.g. Claude Code's green), not the space's. ADR 0010/0011 would need the
colour from somewhere else: derived from the folder, or herdrcolor ported.

## Consequences for the design

- The mod must be shown once per app launch to start, so it needs a home
  people see: a strip in a personal layout, or a tab. A pure background
  bridge is not possible.
- Key presses go daemon → mod by file drop, then the mod calls
  `run("agent.focus", {terminal})`. Focus does not need the mod at all:
  the daemon can call `herdr-app do agent.focus '{"terminal":"t1"}'`
  directly whenever a window is open (accepted with `{"ok": true}`; only
  tried on the agent that already had focus, so switching is untested).
- State goes mod → daemon by file. Alternatively the daemon reads
  `hc events.subscribe` and needs no mod, at the cost of the app's
  seen/unseen `done`.
