#!/bin/bash
# Drives the herdrkeys spike mod from outside, the way the daemon would, and
# prints what the mod saw. Run with the Herdr app open.
#   ./probe.sh install   copy the mod into the app's mods folder
#   ./probe.sh test      send a command and drop an inbox file, then report
#   ./probe.sh report    summarise state.json
#   ./probe.sh remove    delete the mod and its data
set -euo pipefail

HOME_DIR="${HERDR_APP_HOME:-$HOME/.config/herdr-app}"
MOD="$HOME_DIR/mods/herdrkeys-spike"
DATA="$HOME_DIR/data/herdrkeys-spike"
HERE="$(cd "$(dirname "$0")" && pwd)"

report() {
  python3 - "$DATA/state.json" <<'EOF'
import json, sys
s = json.load(open(sys.argv[1]))
print("starts:   ", *s["starts"][-5:], sep="\n  ")
print("commands: ", *(f'{c["at"]}  {c["command"]!r}' for c in s["commands"]) or ["(none)"], sep="\n  ")
print("inbox:    ", *(f'{c["at"]}  {c["name"]}  {c["body"]!r}' for c in s["inbox"]) or ["(none)"], sep="\n  ")
print("agents:   ", *(f'{a.get("terminal") or a.get("address")}  {a["status"]}  focused={a["focused"]}' for a in s["agents"]) or ["(none)"], sep="\n  ")
def colourish(obj, path=""):
    if isinstance(obj, dict):
        for k, v in obj.items():
            p = f"{path}.{k}"
            if any(w in k.lower() for w in ("color", "colour", "tint", "tile", "token")):
                yield p, v
            yield from colourish(v, p)
    elif isinstance(obj, list):
        for i, v in enumerate(obj):
            yield from colourish(v, f"{path}[{i}]")
found = sorted({(p.split("[")[0] + "…" + p.split("]")[-1], json.dumps(v)) for p, v in colourish({k: s[k] for k in ("agents", "spaces", "panes", "terminals")})})
print("colour-like fields:", *(f"{p} = {v}" for p, v in found) or ["(none)"], sep="\n  ")
print("agent keys:", sorted(s["agents"][0]) if s["agents"] else "(no agents)")
print("space keys:", sorted(s["spaces"][0]) if s["spaces"] else "(no spaces)")
EOF
}

case "${1:-}" in
  install)
    mkdir -p "$MOD"
    cp "$HERE/main.js" "$HERE/mod.json" "$MOD/"
    herdr-app check "$MOD"
    echo "installed; quit and reopen the app, then run: $0 test" ;;
  test)
    echo "-- herdr-app do herdrkeys-spike.ping"
    herdr-app do herdrkeys-spike.ping || true
    echo "-- herdr-app do herdrkeys-spike.press '{\"slot\":3}'  (do args survive?)"
    herdr-app do herdrkeys-spike.press '{"slot":3}' || true
    echo "-- inbox drop"
    printf '{"press":3}' > "$DATA/inbox/press-$(date +%s).json"
    sleep 2
    report ;;
  report) report ;;
  remove) rm -rf "$MOD" "$DATA"; echo removed ;;
  *) echo "usage: $0 install|test|report|remove"; exit 2 ;;
esac
