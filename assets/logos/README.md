# Logos

The marks the CN001 draws: a forge's on the git key for a page on that forge
(ADR 0018), and a plan's on the plan key for the plan the strip is showing (ADR
0020).

From [Simple Icons](https://simpleicons.org), which publishes them under CC0:
the forges from 13.0.0, and `claude.svg` and `copilot.svg` (Simple Icons'
`githubcopilot`) from 14.0.0. The logos remain their owners' trademarks and are
used only to say which service a link goes to, or whose usage is shown.

They are not read at run time. `scripts/bake_logos.py` rasterises them into
`src/herdrkeys/logos.py`, which is what ships; rerun it after changing a file
here:

    python3 scripts/bake_logos.py
