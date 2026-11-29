"""How much of the Copilot plan has gone, for the CN001's strip (ADR 0020).

Asked of GitHub with the `gh` CLI's own login, read and never written: the
same rule as Claude's credential (ADR 0019). The endpoint, `copilot_internal/
user`, is the one Copilot's own clients ask for their quota. It is
undocumented, so anything it says that does not parse is "usage unknown".

Copilot has one limit that can run out, a monthly allowance of premium
requests. Chat and completions are unlimited on a paid plan. Where overage is
permitted, spending the allowance means paying for what follows, not stopping,
so the plan does not "stop" you there.
"""

from __future__ import annotations

import math
import shutil
import subprocess
import urllib.request
from datetime import datetime, timezone
from pathlib import Path

from .usage import CredentialRefused, Gauge, Limit, Usage, UsageError, get_json

URL = "https://api.github.com/copilot_internal/user"

# launchd starts the daemon with a bare PATH, which has no Homebrew in it.
GH_FALLBACKS = ("/opt/homebrew/bin/gh", "/usr/local/bin/gh")

# `gh auth token` reads a file or the Keychain and asks nothing, so a run this
# long has stalled. Unlike `security`, there is no dialog it may be waiting on.
GH_TIMEOUT = 10.0


def find_gh() -> str | None:
    found = shutil.which("gh")
    if found:
        return found
    return next((path for path in GH_FALLBACKS if Path(path).is_file()), None)


def read_token(*, run=subprocess.run, find=find_gh) -> str:
    """The `gh` CLI's token for github.com.

    No `gh` at all is a CredentialRefused: it will not appear mid-run. Being
    logged out is only unknown for now, since logging in fixes it, and asking
    `gh` raises no dialog to be careful of.
    """
    gh = find()
    if gh is None:
        raise CredentialRefused("no gh CLI found; install it and run `gh auth login`")
    try:
        result = run(
            [gh, "auth", "token", "--hostname", "github.com"],
            capture_output=True,
            text=True,
            timeout=GH_TIMEOUT,
        )
    except subprocess.TimeoutExpired as exc:
        raise UsageError(f"gh auth token did not answer in {GH_TIMEOUT:g}s") from exc
    except OSError as exc:
        raise CredentialRefused(f"cannot run gh: {exc}") from exc
    token = result.stdout.strip()
    if result.returncode != 0 or not token:
        raise UsageError("gh is not logged in to github.com; run `gh auth login`")
    return token


def fetch(token: str, *, opener=urllib.request.urlopen) -> object:
    return get_json(
        URL,
        {"Authorization": f"token {token}", "Accept": "application/json"},
        opener=opener,
        where="GitHub",
        refused="run `gh auth login` again",
    )


def _reset(payload: dict) -> float:
    utc = payload.get("quota_reset_date_utc")
    if isinstance(utc, str):
        try:
            moment = datetime.fromisoformat(utc)
        except ValueError as exc:
            raise UsageError(f"unexpected quota_reset_date_utc: {utc!r}") from exc
        if moment.tzinfo is None:
            raise UsageError(f"quota_reset_date_utc has no timezone: {utc!r}")
        return moment.timestamp()
    # The date alone is the UTC one: GitHub's quotas reset at midnight UTC.
    day = payload.get("quota_reset_date")
    if isinstance(day, str):
        try:
            return datetime.fromisoformat(day).replace(tzinfo=timezone.utc).timestamp()
        except ValueError as exc:
            raise UsageError(f"unexpected quota_reset_date: {day!r}") from exc
    raise UsageError("unexpected response: no quota reset date")


def parse(payload: object) -> Usage:
    """The usage a response describes. Raises UsageError for any other shape."""
    if not isinstance(payload, dict):
        raise UsageError("unexpected response: not an object")
    snapshots = payload.get("quota_snapshots")
    premium = snapshots.get("premium_interactions") if isinstance(snapshots, dict) else None
    if not isinstance(premium, dict):
        raise UsageError("unexpected response: no premium_interactions quota")
    overage = premium.get("overage_permitted") is True
    if premium.get("unlimited") is True:
        return Usage((Gauge("MONTH", None),), stops=not overage)
    remaining = premium.get("percent_remaining")
    # bool is an int, and True is not a percentage.
    if isinstance(remaining, bool) or not isinstance(remaining, (int, float)):
        raise UsageError(f"unexpected percent_remaining: {remaining!r}")
    try:
        used = 100.0 - float(remaining)
    except OverflowError:
        used = math.nan
    if not math.isfinite(used):
        raise UsageError("unexpected percent_remaining: not a finite number")
    return Usage((Gauge("MONTH", Limit(max(0.0, used), _reset(payload))),), stops=not overage)


def current() -> Usage:
    """Copilot's usage as GitHub has it now. Blocks; raises UsageError."""
    return parse(fetch(read_token()))
