# 20. The CN001's corner key switches plans

Date: 2026-11-29

## Status

Accepted

Amends ADR 0019: the strip shows the usage of whichever **plan** is shown, not
only Claude's. Moves the CN001's function key (ADR 0014's layout). The frame,
the Keybow and the TUI are unchanged.

## Context

The strip shows how much of the Claude plan has gone, but the agents on the
grid are not all Claude's. Copilot has a quota of its own, and ChatGPT (which
Codex spends) will likely follow. Nothing on the strip says which plan's usage
it is showing.

The plans are not alike. Claude has a 5-hour and a weekly window, and at 100%
you are stopped until the reset. Copilot has one monthly quota of premium
requests, and its chat and completions are unlimited. With overage permitted,
reaching 100% means you start paying, not that you stop.

The CN001's bottom row has five keys, and only four were in use: microphone,
return, nothing, git, function.

## Decision

**The bottom-right key becomes the plan key, and the function key moves to the
middle of the row.** The plan key wears the shown plan's logo, and a press
shows the next plan. It holds no slot, like the strip, so the frame does not
change and slot 15 remains the function key on both boards. Putting the plan
key in the empty middle instead was rejected: the corner sits beside the
strip, which the key labels. Dropping the function key from the CN001 was
rejected too, because it is the only key on that board that says whether Herdr
can be seen.

**Plans are configured, in order:** `plans = ["claude", "copilot"]`. The first
is shown on every start, and nothing is remembered between runs. `plans = []`
turns the strip off. The old `usage = false` means the same unless `plans` is
also set. A plan that cannot be read stays in the cycle and shows its logo over
a dark strip, with `doctor` saying why, so a press never silently skips. With
one plan, a press does nothing.

**Only the shown plan is polled**, once a minute as before, and again straight
away on a switch. Each plan keeps its last reading, so switching back shows
what was known, greyed if stale (ADR 0019). A request is still made only while
there is somewhere to show the answer.

**Each plan says what goes on the strip:** up to two gauges and a reset to
count down to. The strip draws what it is given, so adding a plan adds a
source, not a layout. Claude is unchanged: `5H`, `WEEK`, `RESET`. Copilot shows
`MONTH` (premium requests used), a dark middle display, and `RESET` counting
down to the monthly reset.

**Spent means stopped only where it does.** A gauge turns red at 100% on every
plan, because the allowance has gone. The countdown turns red only on a plan
that stops you there. With overage permitted, Copilot's countdown stays neutral.

**Copilot's credential is the `gh` login, read and never written.** It comes
from `gh auth token` and is passed to GitHub's `copilot_internal/user`. The
Copilot CLI's own Keychain item would also work, but the `gh` login is one the
user already keeps alive, and reading it raises no Keychain dialog. The
endpoint is undocumented and is treated as ADR 0019 treats Anthropic's:
anything that does not parse means "unknown" and is logged once per reason.

**Logos are baked like the forges' (ADR 0018):** Simple Icons SVGs, rasterised
once into masks, drawn white on the brand colour. The key never moves (ADR
0012). A press flashes it, as any press does.

## Consequences

The CN001's function key is no longer in the corner, which is where the
Keybow's is. Muscle memory carried from one board to the other will press the
wrong key once.

There are now two outside sources of usage, each with an undocumented endpoint
and a borrowed credential. Both are read only while their plan is on the strip.

Adding a plan means adding a credential reader, a parser into gauges and a
reset, and an SVG, then rerunning the bake script.
