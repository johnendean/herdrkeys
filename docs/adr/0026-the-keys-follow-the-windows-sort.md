# 26. The keys follow the window's sort

Date: 2026-12-29

## Status

Accepted

Amends ADR 0009 (where the order comes from) and ADR 0023 (what the window is
asked).

## Context

Keys are positions in Herdr's agent list (ADR 0009), which only helps if the
window shows that same order. The desktop app's window sorts its agents one of
two ways: grouped by space, or by Priority, whoever needs you most first.
Priority is the default. `herdr-app ls`, where herdrkeys read the order, answers
in spaces, then tabs, whichever is chosen. So on a fresh setup the keys and the
window disagreed.

Two more things set them apart under either sort: the window lists pinned agents
first, and lists sub-agents under their parent, not in the order.

Nothing outside the app can ask for the order it shows. The sort chosen is
`agents.sort` in the app's `shared.json`, saved about 100 ms after a change, and
the rest is in facts herdr-core already sends: status, when it last changed, the
parent, and the `herdr.pinned` label.

## Decision

The keys follow whichever sort the window has, worked out here by the window's
own rules, as read from herdr-app 0.1.21:

- **Pinned agents** first, then the rest.
- **Grouped by space:** spaces, then tabs.
- **Priority:** needs you, done, working, idle; within each, the latest change
  first. Looking at a finished agent is not a change. A parent is as urgent as
  its most urgent sub-agent, except that one being done does not count.
- **A sub-agent has no key** unless it is pinned. Its parent's key says
  `blocked` when it is, and shows focus on it.

The sort is read with the window, every 2 s. No sort saved is Priority, as it is
to Herdr. A file never read is taken as grouped, the order `ls` gives; one that
stops being readable keeps the last sort read. With the window closed the sort
still applies, over address order.

herdrkeys never writes Herdr's setting.

## Considered Options

- **Set Herdr to grouped at install, and keep the keys by space.** Agreed first,
  then dropped. Keys would hold still, but it meant changing an undocumented
  setting in another program, through a temporary mod while the app is open, and
  the keys would still not match for anyone who chose Priority.
- **Hold the order still for a moment after a press.** Not done, for the reason
  ADR 0009 gives against a lockout; worth trying if presses go astray in use.

## Consequences

- In Priority the keys move as agents work. Looking at a finished agent moves
  it, so a second press on that key can reach another; and an agent that needs
  you can move the keys just before a press lands. Grouped by space avoids both.
- With more agents than keys, Priority keeps the ones that need you on the
  board.
- The rules are a copy. If Herdr changes its sort, the keys disagree with the
  window until the copy is changed.
- The window keeps its own times of change, and herdrkeys starts from
  herdr-core's, which can be later for an agent whose status word changed and
  changed back. So agents in the same state can be in a different order until
  they next change.
- Read from the same place on Windows, by Herdr's documentation; not yet tried
  there.
