import pytest

from herdrkeys import config as config_module
from herdrkeys.config import Config
from herdrkeys.paths import ConfigLocation


@pytest.fixture
def load(tmp_path, monkeypatch):
    path = tmp_path / "config.toml"
    # The real lookup asks Herdr where its plugin keeps config.
    monkeypatch.setattr(config_module, "resolve_config", lambda: ConfigLocation(path=path, exists=True))

    def load(text):
        path.write_text(text)
        return Config.load(path)

    return load


def test_both_plans_are_shown_by_default_claude_first(load):
    assert load("").plans == ("claude", "copilot")


def test_plans_are_configured_in_order_and_none_turns_the_strip_off(load):
    assert load('plans = ["copilot", "claude"]').plans == ("copilot", "claude")
    off = load("plans = []")
    assert off.plans == () and not off.usage


def test_the_old_switch_still_turns_the_strip_off(load):
    # Someone who turned the strip off must not get it back by upgrading.
    assert load("usage = false").plans == ()
    assert load("usage = true").plans == ("claude", "copilot")
    assert load('usage = false\nplans = ["copilot"]').plans == ("copilot",), "plans wins"


def test_an_unknown_or_repeated_plan_is_left_out_and_a_wrong_shape_is_the_default(load, caplog):
    assert load('plans = ["chatgpt", "claude", "claude"]').plans == ("claude",)
    assert "no plan called 'chatgpt'" in caplog.text
    assert load('plans = "claude"').plans == ("claude", "copilot")


def test_a_plan_that_is_not_a_name_is_left_out_not_a_crash(load, caplog):
    # A nested array or inline table is valid TOML, and unhashable.
    assert load('plans = [["claude"], {name = "copilot"}, 3, "claude"]').plans == ("claude",)
    assert "no plan called" in caplog.text
