import io
import json
import subprocess
import urllib.error
from datetime import datetime, timezone

import pytest

from herdrkeys import copilot
from herdrkeys.usage import CredentialRefused, Gauge, Limit, RateLimited, Usage, UsageError

RESET = datetime(2026, 12, 1, tzinfo=timezone.utc).timestamp()

# Trimmed from a real response for an individual Pro plan: the endpoint
# returns many more fields, and every one but these is ignored.
RESPONSE = {
    "copilot_plan": "individual_pro",
    "quota_reset_date": "2026-12-01",
    "quota_reset_date_utc": "2026-12-01T00:00:00.000Z",
    "quota_snapshots": {
        "chat": {"entitlement": 0, "percent_remaining": 100.0, "unlimited": True, "overage_permitted": False},
        "completions": {"entitlement": 0, "percent_remaining": 100.0, "unlimited": True, "overage_permitted": False},
        "premium_interactions": {
            "entitlement": 7000,
            "remaining": 5573,
            "percent_remaining": 79.6,
            "unlimited": False,
            "overage_permitted": True,
            "overage_count": 0,
        },
    },
}


def premium(**changes):
    snapshot = {**RESPONSE["quota_snapshots"]["premium_interactions"], **changes}
    return {**RESPONSE, "quota_snapshots": {**RESPONSE["quota_snapshots"], "premium_interactions": snapshot}}


# -- what a response says ----------------------------------------------------


def test_the_month_is_premium_requests_used_counting_to_the_reset():
    read = copilot.parse(RESPONSE)
    (gauge,) = read.gauges
    assert gauge.label == "MONTH"
    assert gauge.limit.percent == pytest.approx(20.4)
    assert gauge.limit.resets_at == RESET


def test_overage_permitted_means_a_spent_month_does_not_stop_you():
    assert copilot.parse(RESPONSE).stops is False
    assert copilot.parse(premium(overage_permitted=False)).stops is True


def test_the_date_alone_resets_at_midnight_utc():
    payload = {k: v for k, v in RESPONSE.items() if k != "quota_reset_date_utc"}
    assert copilot.parse(payload).gauges[0].limit.resets_at == RESET


def test_an_unlimited_allowance_has_no_window():
    assert copilot.parse(premium(unlimited=True)) == Usage((Gauge("MONTH", None),), stops=False)


def test_overage_past_the_allowance_reads_as_spent():
    assert copilot.parse(premium(percent_remaining=-5.0)).gauges[0].limit.spent


@pytest.mark.parametrize(
    "payload",
    [
        None,
        [],
        {},
        {**RESPONSE, "quota_snapshots": None},
        {**RESPONSE, "quota_snapshots": {"chat": {}}},
        premium(percent_remaining="79"),
        premium(percent_remaining=True),
        premium(percent_remaining=None),
        {**RESPONSE, "quota_reset_date_utc": "soon"},
        {**RESPONSE, "quota_reset_date_utc": "2026-12-01T00:00:00"},
        {k: v for k, v in RESPONSE.items() if not k.startswith("quota_reset")},
    ],
)
def test_any_other_shape_is_usage_unknown(payload):
    with pytest.raises(UsageError):
        copilot.parse(payload)


@pytest.mark.parametrize("remaining", ["NaN", "Infinity", "1e309"])
def test_a_percentage_that_is_not_a_finite_number_is_usage_unknown(remaining):
    payload = premium()
    payload["quota_snapshots"]["premium_interactions"] = json.loads(
        '{"percent_remaining": %s, "unlimited": false}' % remaining
    )
    with pytest.raises(UsageError):
        copilot.parse(payload)


# -- the credential ----------------------------------------------------------


class runner:
    def __init__(self, *, stdout="", returncode=0):
        self.stdout, self.returncode, self.calls = stdout, returncode, []

    def __call__(self, args, **kwargs):
        self.calls.append(args)
        return subprocess.CompletedProcess(args, self.returncode, self.stdout, "")


def test_the_token_is_gh_s_own_for_github_com():
    run = runner(stdout="gho_abc\n")
    assert copilot.read_token(run=run, find=lambda: "/opt/homebrew/bin/gh") == "gho_abc"
    assert run.calls == [["/opt/homebrew/bin/gh", "auth", "token", "--hostname", "github.com"]]


def test_no_gh_is_refused_for_the_run_but_logged_out_is_only_unknown_for_now():
    with pytest.raises(CredentialRefused, match="gh"):
        copilot.read_token(run=runner(), find=lambda: None)
    with pytest.raises(UsageError) as caught:
        copilot.read_token(run=runner(returncode=1), find=lambda: "gh")
    assert not isinstance(caught.value, CredentialRefused)
    with pytest.raises(UsageError):
        copilot.read_token(run=runner(stdout="\n"), find=lambda: "gh")


def test_a_stalled_gh_is_only_unknown_for_now_not_a_hang():
    calls = []

    def stalls(args, **kwargs):
        calls.append(kwargs)
        raise subprocess.TimeoutExpired(args, kwargs["timeout"])

    with pytest.raises(UsageError, match="gh") as caught:
        copilot.read_token(run=stalls, find=lambda: "gh")
    assert not isinstance(caught.value, CredentialRefused)
    assert calls[0]["timeout"] == copilot.GH_TIMEOUT


def test_gh_is_found_where_homebrew_puts_it_when_launchd_s_path_has_none(monkeypatch, tmp_path):
    gh = tmp_path / "gh"
    gh.write_text("")
    monkeypatch.setattr(copilot.shutil, "which", lambda name: None)
    monkeypatch.setattr(copilot, "GH_FALLBACKS", ("/nowhere/gh", str(gh)))
    assert copilot.find_gh() == str(gh)


# -- asking GitHub ------------------------------------------------------------


def test_the_request_carries_the_token_and_the_answer_is_parsed():
    seen = []

    def opener(request, timeout):
        seen.append(request)
        return io.BytesIO(json.dumps(RESPONSE).encode())

    assert copilot.parse(copilot.fetch("gho_abc", opener=opener)).gauges[0].limit.percent == pytest.approx(20.4)
    assert seen[0].full_url == copilot.URL
    assert seen[0].get_header("Authorization") == "token gho_abc"


def test_a_429_is_rate_limited_and_a_refused_token_says_to_log_in_again():
    def failing(code):
        def opener(request, timeout):
            raise urllib.error.HTTPError(copilot.URL, code, "no", {}, io.BytesIO(b""))

        return opener

    with pytest.raises(RateLimited):
        copilot.fetch("t", opener=failing(429))
    with pytest.raises(UsageError, match="gh auth login"):
        copilot.fetch("t", opener=failing(401))
