# Context

herdrkeys binds a Pimoroni Keybow 2040 macro keypad, a Soomfon CN001, or both,
to a running Herdr session: their keys show agent lifecycle state, and pressing
one focuses its agent.

## Glossary

### Herdr terms

These are Herdr's own terms and are used here exactly as Herdr defines them.

**Workspace** — Herdr's outermost container. Contains tabs. Public ID `w1`.

**Tab** — Contains panes. Public ID `w1:t1`.

**Pane** — One terminal. In the desktop app, herdr-core's terminal, whose
address (`t7`) is its ID (ADR 0023); in the TUI it was `w1:p1`. IDs are stable
and never reused.
A pane keeps its ID when the program inside it exits and a new one starts, so a
pane outlives the agents that occupy it.

**Agent** — A coding agent in a pane, reporting its status to herdr-core
(OSC 7501). A pane has an agent only while one is reporting.

**Agent list** — Every agent Herdr currently knows, in the order the desktop
app's window lists them: **pinned agents** first, then the rest by the window's
**sort**. A **sub-agent** is not in it unless pinned.
Spoken of as "the agents pane", but **pane** already means one terminal here, so
the list is the list.

**Sort** — How the window orders its agents, chosen in the window. **Grouped by
space** is by space, then tab, and holds still. **Priority**, Herdr's default,
puts the agent that needs you most first, so its order moves as agents work.

**Pinned agent** — An agent the person has fixed to the top of the window's
agents, whichever sort is chosen.

**Sub-agent** — An agent started by another, its parent. The window lists it
under its parent, whose key stands for both: it says `blocked` when either is.

**Agent state** — Herdr's lifecycle classification of an agent. A closed set:
`idle`, `working`, `blocked`, `done`, `unknown`. `done` is the same underlying
idle state as `idle`, distinguished only by the work having finished unseen;
focusing the agent marks it seen and it becomes `idle`. `blocked` means Herdr
recognised an approval or question prompt. `unknown` means an agent is present
but unclassifiable — it does not mean the agent finished.

### herdrkeys terms

**Agent pane** — A pane that currently has an agent. Only agent panes appear in
the agent list, so only they reach the keypad; plain shell panes do not. A pane
survives its agent leaving; its key does not.

**Slot** — One of the frame's 16 positions, together with whatever it shows.
Slots 0–11 are the **grid** and hold agents; slots 12–15 are the **feature row**
and never do. A slot is not a key: each **board** puts slots on its own keys, and
a board with fewer keys shows fewer slots.

**Grid** — Slots 0–11: the slots that hold agents. Holds twelve; an agent past
the twelfth in the agent list is on no board and the function key cannot reach
it. A board may show fewer: the CN001 shows the first ten, so the eleventh and
twelfth agents are on the Keybow only — but still reachable by the function key
pressed on either board, since both press into the same frame.

**Feature row** — Slots 12–15, which carry no agents: 12 is the **microphone
key**, 13 the **return key**, 14 the **git key** and 15 the **function key**.
None is spare. Which row
this is physically depends on how the board is turned, which only the device
knows. There is no "function row": the row is the feature row, and the function
key is one key in it.

**Key order** — Which agent is on which key: position in the **agent list**, and
nothing else. The first agent Herdr lists is slot 0, the second slot 1. An agent
leaving the list frees its key and the agents after it move up; one appearing
above another moves it down. No agent owns a key, nothing is remembered between
runs, and a dark key in the grid is a free key.

**Project colour** — The colour a project gets by herdrcolor's rule, derived from its name (ADR 0023). On the Keybow it is
worn by a key whose agent is `idle` or `done` — the two states where which agent
it is matters more than what it is doing. On the CN001, whose keys can draw
what an agent is doing rather than colour it, it is worn in every state: there
colour only ever says whose. A
**project** there is a directory's name, so two agents in one repository share a
colour and a worktree is its own project. herdrkeys works it out from the
folder by herdrcolor's rule (ADR 0023), so every agent has one. It is not an *agent* colour: nothing colours agents.

**Mark** — The shape a CN001 key draws to say what its agent is doing: a frozen
spinner for `working`, `!` for `blocked`, a tick for `done`, `?` for `unknown`,
and none for `idle`. It sits on a dark badge in the state's own strong colour, so
on that board a pastel always means whose and a saturated colour always means
what. A mark never moves; the Keybow has none, and says the same things with
hue.

**Blinking** — What a key does when its agent wants you: `done` and `blocked`,
which are exactly the states the function key walks. Nothing else on the grid
moves, so movement can be read before colour is.

**Frame** — One complete description of what all 16 keys should show: a
16-character string, one character per key, and a **project colour** per key
where there is one. A frame is absolute, never a delta, so any frame fully
determines the keypad's appearance. The characters carry meaning and the device
decides what each one looks like; the colours are data, because what colour a
project is cannot be worked out on the board.

**Settling** — Holding a change briefly before it reaches a frame, so that the
flapping Herdr emits while an agent starts does not reach the LEDs. Two things
settle: what a key shows, and the **key order** — which carries each key's
**project colour**, since a recolour is something an unrelated agent did, and
flickers for the same reasons a reorder would. A transition into `blocked` is
never settled.

**Function key** — Slot 15. Focuses the next agent needing attention, and is the
only key that shows whether the daemon can see Herdr at all. On the CN001 it
sits in the middle of the bottom row, giving the corner to the plan key.

**Git key** — Slot 14. Opens, in a browser, the most specific place the focused
agent's repository has to offer: its **pull request** if it has one; otherwise
the repository's open pull requests, if there are any; otherwise its **page**.
It follows focus rather than holding a repository of its own, so what it opens
changes as you move around. Its colour says only whether there is a page --
which of the three a press will reach is found out by pressing. On the CN001 a
page whose **forge** is known wears that forge's logo instead, so the key also
says where a press will go. Never dark: "no page here" is a state it reports,
not an absence. Formerly the repo key.

**Page** — The web address a repository's remote names. A remote that names no
host — a local clone, a path — has no page, and neither does a directory
outside a repository. A press that finds none is answered with a flash rather
than treated as a failure.

**Forge** — The service a **page** is on: GitHub, GitLab, Bitbucket or
Codeberg. Known only when the page's host is that service's own public host
exactly; a self-hosted or unrecognised host has a page but no known forge, and
is treated as no forge rather than guessed at. Only a page has a forge.

**Pull request** — An open pull request whose head is the branch the agent's
directory has checked out, in that same repository: a fork's branch of the same
name is someone else's work. An agent has at most one that matters; a pull request
for some other branch is never *its* pull request, however few others there are.
A draft counts. Only GitHub's are known about; elsewhere, and whenever finding
out fails or is slow, the git key behaves as if there were none.

**Microphone** — Wispr Flow listening because a keypad is holding down the
**dictation chord**. There is one, however many boards are attached: opened
on one board it is open on all of them, and any board's microphone or return
key closes it.

**Dictation chord** — The keys Wispr Flow treats as push-to-talk, which
whatever types for a board holds down while the microphone is open. It is a
setting of the host, not of a board: every board holds the same chord. Not "the
hotkey": the chord is what herdrkeys holds, and it only works if it matches
the binding Flow listens for.

**Microphone key** — Slot 12. Held, it opens the **microphone** for as long as
it is held; tapped, it **latches** it open until the next tap. The frame says
which key it is; what keystroke that means is decided by whatever types for the
board -- the board itself where it can, the daemon where it cannot.

**Return key** — Slot 13, beside the microphone key. Types Return, for sending
what was just dictated. It is the second half of dictation rather than a key of
its own, which is why it sits where it does and wears the microphone's hue. While
the microphone is open, a press closes it and types nothing: the dictated text
has not landed yet, and Return then would send the prompt without it.

**Latch** — The microphone held open with no finger on any key. Every
microphone key pulses while it is latched, and ends on a second tap, on a five-minute timeout, or on anything that
would otherwise release the key.

**Strip** — The three small displays to the right of the CN001's keys. They
report nothing when pressed, so they hold no slot and are not part of the
frame; only the CN001 has one. Not "the screen": it is three displays, each
drawn on its own.

**Plan** — A subscription whose limits the strip can show: Claude, Copilot,
and later others such as ChatGPT. A plan is not an agent: Codex and ChatGPT
spend one plan, and a Copilot plan belongs to a GitHub account whether or not
any agent is running. Which plans there are is configured; one is **shown** at
a time, and the first is shown on every start.

**Plan key** — The CN001's bottom-right key. It wears the shown plan's logo,
so it says whose usage the strip is showing, and a press shows the next plan.
It holds no slot and is not part of the frame: like the strip, only the CN001
has one. With one plan configured it says whose and a press does nothing.

**Usage** — How much of the shown plan's limits you have used: the share of
each limit spent, and when it resets. It belongs to the plan, not to any agent,
so it is the same whichever agent is focused and however many are running. It is not a token count and not how full an
agent's context is; Herdr's pane `tokens` are colours and unrelated. Shown on
the **strip**, which is dark until usage has been known once. After that the
strip always shows the last usage known, and says when that is out of date
rather than going dark: an old reading is still worth reading.

**Board** — One attached keypad: a Keybow 2040 or a Soomfon CN001. Every board
shows the same frame and any board's press means the same thing, so two boards
are two views of one agent list, not two lists. A board says what each meaning
looks like on its own keys; whether that is decided on the board or on the host
depends only on whether the board can run code of ours.

**Daemon** — The host process. It is the only component that talks to Herdr, and
the only component that decides anything; the keypad renders frames and reports
key presses. A board that can type does so for its own microphone and return
keys; for a board that cannot, the daemon types them.
