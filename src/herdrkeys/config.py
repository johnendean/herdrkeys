"""Configuration and where things live on disk."""

from __future__ import annotations

import tomllib
import logging
from dataclasses import dataclass
from pathlib import Path


from .paths import resolve_config, xdg_config_dir
from .plans import DEFAULT as DEFAULT_PLANS, PLANS

log = logging.getLogger("herdrkeys")


@dataclass
class Config:
    settle_seconds: float = 0.3
    status_poll_seconds: float = 0.5
    reconcile_seconds: float = 30.0
    reconnect_min_seconds: float = 0.5
    reconnect_max_seconds: float = 15.0
    activate_terminal: bool = True
    terminal_app: str | None = None
    socket_path: Path | None = None
    serial_port: str | None = None
    salvage_dir: Path | None = None  # defaults beside the config file in effect
    provision: bool = True
    # The CN001's panel, 0-100. Its LCD is far brighter than the Keybow's LEDs
    # at the same meaning, and the room decides how bright is right.
    cn001_brightness: int = 80
    # The plans the CN001's strip can show, in the order its plan key steps
    # through them; the first is shown on start, and none turns the strip off
    # (ADRs 0019, 0020).
    plans: tuple[str, ...] = DEFAULT_PLANS

    @property
    def usage(self) -> bool:
        return bool(self.plans)

    def __post_init__(self) -> None:
        if self.salvage_dir is None:
            self.salvage_dir = xdg_config_dir() / "salvage"

    @classmethod
    def load(cls, path: Path | None = None) -> Config:
        location = resolve_config()
        path = path or location.path
        config = cls()
        config.salvage_dir = path.parent / "salvage"
        try:
            raw = tomllib.loads(path.read_text())
        except (OSError, tomllib.TOMLDecodeError):
            return config
        if "settle_ms" in raw:
            config.settle_seconds = float(raw["settle_ms"]) / 1000.0
        if "status_poll_ms" in raw:
            config.status_poll_seconds = float(raw["status_poll_ms"]) / 1000.0
        if "reconcile_seconds" in raw:
            config.reconcile_seconds = float(raw["reconcile_seconds"])
        if "provision" in raw:
            config.provision = bool(raw["provision"])
        if raw.get("salvage_dir"):
            config.salvage_dir = Path(str(raw["salvage_dir"])).expanduser()
        if "activate_terminal" in raw:
            config.activate_terminal = bool(raw["activate_terminal"])
        if raw.get("terminal_app"):
            config.terminal_app = str(raw["terminal_app"])
        if raw.get("socket_path"):
            config.socket_path = Path(str(raw["socket_path"])).expanduser()
        if "cn001_brightness" in raw:
            config.cn001_brightness = max(0, min(100, int(raw["cn001_brightness"])))
        if "plans" in raw:
            config.plans = _plans(raw["plans"])
        elif "usage" in raw and not raw["usage"]:
            # Before there were plans, this turned the strip off. Someone who
            # did must not get it back by upgrading.
            config.plans = ()
        if raw.get("serial_port"):
            config.serial_port = str(raw["serial_port"])
        # `state_path` is accepted and ignored: it configured the slot map,
        # which no longer exists (ADR 0009). An old config file must not stop
        # the daemon starting.
        return config


def _plans(value: object) -> tuple[str, ...]:
    """The configured plans this daemon knows, in order, each once."""
    if not isinstance(value, list):
        log.warning("config: plans should be a list, like [\"claude\", \"copilot\"]; using the default")
        return DEFAULT_PLANS
    plans: list[str] = []
    for name in value:
        # A nested array or inline table is valid TOML but unhashable, so it
        # cannot be looked up: it is not a plan's name either way.
        if not isinstance(name, str) or name not in PLANS:
            log.warning("config: no plan called %r; known plans are %s", name, ", ".join(PLANS))
        elif name not in plans:
            plans.append(name)
    return tuple(plans)
