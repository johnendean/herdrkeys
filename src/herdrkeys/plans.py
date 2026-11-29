"""The plans whose usage the CN001's strip can show (ADR 0020).

A plan is a name, the logo its key wears and the colour behind it, and how to
ask for its usage. Adding one is adding a source module, an SVG in
`assets/logos/` named after it, and a line here.
"""

from __future__ import annotations

from typing import Callable, NamedTuple

from . import copilot, usage

RGB = tuple[int, int, int]


class Plan(NamedTuple):
    name: str
    colour: RGB  # the brand's, behind the white logo
    ask: Callable[[], usage.Usage]  # blocks; raises usage.UsageError


# Each `ask` looks its source up when called, so a test can stand in for it.
PLANS: dict[str, Plan] = {
    "claude": Plan("claude", (0xD9, 0x77, 0x57), lambda: usage.current()),
    "copilot": Plan("copilot", (0x18, 0x17, 0x17), lambda: copilot.current()),
}
DEFAULT = ("claude", "copilot")
