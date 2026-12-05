import re
from pathlib import Path

import pytest

from herdrkeys import daemon as daemon_module
from herdrkeys.config import Config
from herdrkeys.daemon import Backoff, Daemon
from herdrkeys import remote as remote_module
from herdrkeys.device import FakeDevice
from herdrkeys.microphone import LATCH_TIMEOUT
from herdrkeys.model import (
    FEATURE_SLOTS,
    FN_SLOT,
    GIT_LOOKING,
    GIT_NO_PAGE,
    GIT_PAGE,
    GIT_SLOT,
    MIC,
    MIC_LATCHED,
    MIC_OPEN,
    MIC_SLOT,
    RETURN_SLOT,
    AgentState,
)


class FakeHostTypist:
    """The daemon's own typist, for a board that cannot type (ADR 0017)."""

    def __init__(self):
        self.allowed = True
        # What a process started now would be told. macOS tells a running
        # process about a grant only if it had one when it started.
        self.allowed_afresh = False
        self.holding = False
        self.holds = []  # every hold(on) it was told, in order
        self.returns = 0
        self.asked = 0

    def can_type(self) -> bool:
        return self.allowed

    def can_type_afresh(self) -> bool:
        return self.allowed_afresh

    def ask(self) -> bool:
        self.asked += 1
        return False

    def hold(self, on: bool) -> None:
        self.holding = on
        self.holds.append(on)

    def type_return(self) -> None:
        self.returns += 1


@pytest.fixture
def rig(tmp_path, monkeypatch):
    """A daemon with a fake keypad and no real socket underneath it."""
    focused = []
    monkeypatch.setattr(daemon_module.herdr, "focus_agent", lambda path, pane_id: focused.append(pane_id))
    monkeypatch.setattr(daemon_module.activate_app, "detect_host_app", lambda: "/Applications/Test.app")
    activated = []
    monkeypatch.setattr(daemon_module.activate_app, "activate", lambda app: activated.append(app))

    config = Config(settle_seconds=0.0, activate_terminal=True)
    device = FakeDevice()
    instance = Daemon(config, device_factory=lambda: device, host_typist=FakeHostTypist())
    instance.boards[0].device = device
    return instance, device, focused, activated


def load(instance, panes, focused_pane_id):
    instance.state.apply_snapshot({"panes": panes, "focused_pane_id": focused_pane_id})
    instance.render(0.0)
    instance.render(1.0)  # a second pass so the settler commits


def agent_pane(pane_id, status, revision=1, focused=False):
    return {"pane_id": pane_id, "agent": "claude", "agent_status": status,
            "revision": revision, "focused": focused}


def test_pressing_a_key_focuses_that_agent_and_raises_the_terminal(rig):
    instance, _device, focused, activated = rig
    load(instance, [agent_pane("w1:p1", "idle"), agent_pane("w2:p1", "working")], "w1:p1")

    instance.handle_press(1)
    assert focused == ["w2:p1"]
    assert activated == ["/Applications/Test.app"], "focusing what you cannot see is not focusing it"


def test_pressing_an_empty_key_does_nothing_at_all(rig):
    instance, device, focused, _ = rig
    load(instance, [agent_pane("w1:p1", "idle")], "w1:p1")
    instance.handle_press(9)
    assert focused == [] and device.flashes == 0


def test_the_function_key_goes_to_the_blocked_agent(rig):
    instance, _device, focused, _ = rig
    load(
        instance,
        [agent_pane("w1:p1", "working"), agent_pane("w2:p1", "blocked"), agent_pane("w3:p1", "done")],
        "w1:p1",
    )
    instance.handle_press(FN_SLOT)
    assert focused == ["w2:p1"], "blocked outranks done"


def test_the_function_key_flashes_when_nothing_wants_you(rig):
    instance, device, focused, _ = rig
    load(instance, [agent_pane("w1:p1", "working")], "w1:p1")
    instance.handle_press(FN_SLOT)
    assert focused == []
    assert device.flashes == 1, "silence is ambiguous; a flash says 'heard you'"


def test_activation_can_be_switched_off(rig):
    instance, _device, focused, activated = rig
    instance.config.activate_terminal = False
    load(instance, [agent_pane("w1:p1", "idle")], "w1:p1")
    instance.handle_press(0)
    assert focused == ["w1:p1"] and activated == []


def press(instance, device, slot, now, *, up_after=None):
    """A key going down on `device`, and -- given `up_after` -- coming up again."""
    device.queued_keys = [(slot, True)]
    instance._pump_boards(now)
    if up_after is not None:
        device.queued_keys = [(slot, False)]
        instance._pump_boards(now + up_after)


def test_the_host_holds_the_microphone_open_for_a_board_that_cannot_type(rig):
    instance, device, focused, _ = rig
    host = instance.host_typist
    load(instance, [agent_pane("w1:p1", "idle"), agent_pane("w2:p1", "blocked")], "w1:p1")

    press(instance, device, MIC_SLOT, 2.0)
    assert host.holding
    assert instance.render(2.0).keys[MIC_SLOT] == MIC_OPEN, "every board shows the one microphone"

    device.queued_keys = [(MIC_SLOT, False)]
    instance._pump_boards(5.0)
    assert not host.holding
    assert instance.render(5.0).keys[MIC_SLOT] == MIC
    assert focused == [] and device.flashes == 0, "the microphone focuses nothing"


def test_return_on_a_board_that_cannot_type_is_typed_by_the_host(rig):
    instance, device, focused, _ = rig
    load(instance, [agent_pane("w1:p1", "idle"), agent_pane("w2:p1", "blocked")], "w1:p1")

    press(instance, device, RETURN_SLOT, 2.0, up_after=0.1)
    assert instance.host_typist.returns == 1
    assert focused == [] and device.flashes == 0


def test_a_board_that_can_type_types_for_itself(rig):
    instance, device, _focused, _ = rig
    device.can_type = True

    press(instance, device, MIC_SLOT, 2.0)
    assert device.holding and not instance.host_typist.holding

    press(instance, device, RETURN_SLOT, 3.0)
    assert not device.holding, "Return closes the microphone first"
    press(instance, device, RETURN_SLOT, 4.0)
    assert device.returns == 1 and instance.host_typist.returns == 0


def test_no_feature_key_can_focus_an_agent(rig):
    instance, _device, focused, _ = rig
    load(instance, [agent_pane(f"w{i}:p1", "idle") for i in range(1, 13)], "w1:p1")
    for slot in FEATURE_SLOTS:
        if slot != FN_SLOT:
            instance.handle_press(slot)
    assert focused == []


def test_nothing_about_the_keys_is_persisted(rig, tmp_path, monkeypatch):
    # Keys are positions in Herdr's list (ADR 0009), so a restarted daemon
    # rebuilds them from Herdr rather than from a file. Nothing is written.
    monkeypatch.setenv("XDG_STATE_HOME", str(tmp_path))
    instance, _device, _focused, _ = rig
    load(instance, [agent_pane("w1:p1", "idle"), agent_pane("w2:p1", "idle")], "w1:p1")
    assert list(tmp_path.glob("**/*.json")) == []


def test_a_slot_map_left_by_an_older_version_is_removed(tmp_path, monkeypatch):
    monkeypatch.setenv("XDG_STATE_HOME", str(tmp_path))
    stale = tmp_path / "herdrkeys" / "slots.json"
    stale.parent.mkdir(parents=True)
    stale.write_text('{"version": 1, "slots": {"1": "w9:p1"}}')

    daemon_module.remove_legacy_slot_map()
    assert not stale.exists(), "a file nothing reads, saying keys it does not own"


def test_removing_the_slot_map_when_there_is_none_is_not_an_error(tmp_path, monkeypatch):
    monkeypatch.setenv("XDG_STATE_HOME", str(tmp_path))
    daemon_module.remove_legacy_slot_map()  # the second start, and every one after


def test_a_frame_is_only_pushed_when_it_changes(rig):
    instance, device, _focused, _ = rig
    load(instance, [agent_pane("w1:p1", "idle")], "w1:p1")

    frame = instance.render(2.0)
    instance._push(frame, 2.0)
    instance._push(instance.render(3.0), 3.0)
    assert len(device.frames) == 1

    instance.state.apply_snapshot({"panes": [agent_pane("w1:p1", "blocked", revision=2)],
                                  "focused_pane_id": "w1:p1"})
    instance._push(instance.render(4.0), 4.0)
    assert len(device.frames) == 2
    assert device.last_frame.keys[0] == "B"


def test_disconnected_from_herdr_is_visible_on_the_function_key(rig):
    instance, _device, _focused, _ = rig
    assert instance.stream is None
    assert instance.render(0.0).keys[FN_SLOT] == "x"


def test_settled_state_reaches_the_frame(rig):
    instance, _device, _focused, _ = rig
    load(instance, [agent_pane("w1:p1", "done")], None)
    assert instance.state.agent_panes()["w1:p1"].state is AgentState.DONE
    assert instance.render(2.0).keys[0] == "d"


# -- reconnect backoff ---------------------------------------------------


def test_backoff_widens_on_failure_and_resets_on_success():
    backoff = Backoff(0.5, 4.0)
    assert backoff.ready(0.0)
    backoff.failed(0.0)
    assert not backoff.ready(0.4) and backoff.ready(0.5)
    backoff.failed(0.5)
    assert not backoff.ready(1.4) and backoff.ready(1.5)
    backoff.succeeded()
    assert backoff.ready(1.5)


def test_backoff_is_capped():
    backoff = Backoff(0.5, 2.0)
    for _ in range(10):
        backoff.failed(0.0)
    assert backoff.wait_for(0.0) <= 2.0


def test_the_backlog_is_re_reconciled_once_the_stream_goes_quiet(rig, monkeypatch):
    # The replay is rate limited -- ~94 events over four seconds on a real
    # session, growing with session age -- so a fixed delay would race it. The
    # second snapshot is what picks up anything that changed while it drained.
    instance, _device, _focused, _ = rig
    instance.config.reconcile_seconds = 30.0
    snapshots = []

    class Stream:
        def __init__(self, path, **kwargs):
            pass

        def fileno(self):
            return 0

        def read_events(self):
            return []

        def close(self):
            pass

    def snapshot(path):
        snapshots.append(True)
        status = "idle" if len(snapshots) == 1 else "blocked"
        return {"panes": [agent_pane("w1:p1", status, revision=36)], "focused_pane_id": None}

    monkeypatch.setattr(daemon_module.herdr, "EventStream", Stream)
    monkeypatch.setattr(daemon_module.herdr, "snapshot", snapshot)

    instance._connect_herdr(100.0)
    assert len(snapshots) == 1 and instance._backlog_settling
    assert instance.state.panes["w1:p1"].state is AgentState.IDLE

    instance._pump_herdr(100.5)  # quiet, but not long enough
    assert instance._backlog_settling and len(snapshots) == 1

    instance._pump_herdr(101.0)  # quiet for longer than BACKLOG_QUIET_SECONDS
    assert not instance._backlog_settling
    assert len(snapshots) == 2
    assert instance.state.panes["w1:p1"].state is AgentState.BLOCKED, "picks up what changed"


def test_losing_herdr_clears_the_backlog_wait(rig, monkeypatch):
    instance, _device, _focused, _ = rig
    instance._backlog_settling = True
    instance.stream = None
    instance._drop_herdr(0.0, "gone")
    assert not instance._backlog_settling


def test_same_revision_updates_are_not_discarded():
    # Herdr does not bump `revision` for every status change: a pane observed at
    # revision 36 was `working` in the event backlog and `idle` in a snapshot
    # taken later. Filtering on `<=` would drop the newer value.
    from herdrkeys.herdr_state import HerdrState

    state = HerdrState()
    state.apply_snapshot({"panes": [agent_pane("w1:p1", "working", revision=36)],
                          "focused_pane_id": None})
    state.apply_event({"data": {"type": "pane_updated", "pane": agent_pane("w1:p1", "idle", revision=36)}})
    assert state.panes["w1:p1"].state is AgentState.IDLE


def test_an_unchanged_frame_is_resent_as_a_heartbeat(rig):
    # Frames are only pushed on change, so a steady session can go minutes
    # without one -- and the board reads silence as the daemon having died.
    instance, device, _focused, _ = rig
    load(instance, [agent_pane("w1:p1", "idle")], "w1:p1")

    instance._push(instance.render(10.0), 10.0)
    assert len(device.frames) == 1

    instance._push(instance.render(11.0), 11.0)
    assert len(device.frames) == 1, "unchanged and not yet due"

    instance._push(instance.render(12.5), 12.5)
    assert len(device.frames) == 2, "unchanged but due"
    assert device.frames[-1] == device.frames[0]


def test_the_heartbeat_keeps_the_loop_awake(rig):
    instance, _device, _focused, _ = rig
    instance.boards[0].last_push_at = 100.0
    assert instance._timeout(100.0) <= daemon_module.HEARTBEAT_SECONDS


def test_heartbeat_is_faster_than_the_boards_staleness_timeout():
    # The board discards a frame nobody has refreshed; if these two ever cross,
    # a healthy session would flicker to "no host".
    device_source = (Path(__file__).parent.parent / "device" / "code.py").read_text()
    match = re.search(r"^HOST_TIMEOUT = ([\d.]+)", device_source, re.M)
    assert match, "device/code.py must declare HOST_TIMEOUT"
    assert daemon_module.HEARTBEAT_SECONDS < float(match.group(1)) / 2


def test_history_is_discarded_rather_than_applied(rig, monkeypatch):
    # Replaying the backlog would walk the session's past across the keys: focus
    # strobing between agents every ~50ms, agents appearing and vanishing.
    # Observed live before this gate existed. The connect-time snapshot is
    # already truth, so the grid can light up at once and simply ignore history.
    instance, device, _focused, _ = rig
    history = [{"data": {"type": "pane_focused", "pane_id": "w2:p1", "workspace_id": "w2"}}]

    class Stream:
        def __init__(self, path, **kwargs):
            pass

        def fileno(self):
            return 0

        def read_events(self):
            return [history.pop(0)] if history else []

        def close(self):
            pass

    monkeypatch.setattr(daemon_module.herdr, "EventStream", Stream)
    monkeypatch.setattr(
        daemon_module.herdr,
        "snapshot",
        lambda path: {"panes": [agent_pane("w1:p1", "idle", focused=True)], "focused_pane_id": "w1:p1"},
    )

    instance._connect_herdr(0.0)
    assert instance._backlog_settling
    instance._push(instance.render(0.1), 0.1)
    assert len(device.frames) == 1, "the connect snapshot is truth; show it at once"

    instance._pump_herdr(0.2)  # a replayed focus change arrives
    assert instance.state.focused_pane_id == "w1:p1", "history must not move focus"

    instance._pump_herdr(1.5)  # quiet: reconcile and start trusting the stream
    assert not instance._backlog_settling
    instance.state.apply_event(
        {"data": {"type": "pane_focused", "pane_id": "w9:p9", "workspace_id": "w9"}}
    )
    assert instance.state.focused_pane_id == "w9:p9", "live events are applied normally"


def test_a_busy_session_still_lights_up_eventually(rig, monkeypatch):
    # If events never stop arriving, waiting for quiet would wait forever.
    instance, _device, _focused, _ = rig
    monkeypatch.setattr(daemon_module.herdr, "snapshot", lambda path: {"panes": [], "focused_pane_id": None})
    instance._backlog_settling = True
    instance._last_event_at = 100.0
    instance._backlog_deadline = 100.0 + daemon_module.BACKLOG_MAX_SECONDS

    assert not instance._backlog_done(100.5), "still arriving, deadline not reached"
    assert instance._backlog_done(100.0 + daemon_module.BACKLOG_MAX_SECONDS)


def test_a_stale_descriptor_drops_the_keypad_rather_than_the_daemon(rig, monkeypatch):
    # kqueue refuses a descriptor that has gone stale -- the keypad unplugged, or
    # re-enumerated by a deploy -- with EINVAL, at registration rather than at
    # read time. Uncaught, that killed a daemon documented as never exiting
    # voluntarily, and the keypad stayed dark until someone noticed.
    instance, device, _focused, _ = rig

    class Stop(Exception):
        """Ends run_forever from the clock, since nothing else ever does."""

    def stale_fileno():
        raise OSError(22, "Invalid argument")

    device.fileno = stale_fileno
    instance._herdr_backoff = Backoff(0.0, 0.0)
    instance.boards[0].backoff = Backoff(0.0, 0.0)
    monkeypatch.setattr(daemon_module.herdr, "EventStream", lambda path, **kw: (_ for _ in ()).throw(OSError("no herdr")))

    ticks = iter([0.0, 0.01, 0.02, 0.03])

    def clock():
        try:
            return next(ticks)
        except StopIteration:
            raise Stop

    instance.clock = clock
    with pytest.raises(Stop):
        instance.run_forever()

    assert instance.boards[0].device is None, "the keypad was dropped; the daemon kept running"
    assert device.closed


def test_presses_are_read_even_when_the_selector_never_reports_the_keypad(rig, monkeypatch):
    # Found on a live board: a daemon that had outlived a week of unplugs was
    # still writing frames -- so the LEDs looked perfect -- while kqueue had
    # stopped reporting its descriptor readable. Waiting to be told the keypad
    # was readable meant every press was dropped, silently and for good, because
    # writing still worked and so nothing ever surfaced an error.
    instance, device, focused, _ = rig
    load(instance, [agent_pane("w1:p1", "working")], "w1:p1")

    class Stop(Exception):
        """Ends run_forever from the clock, since nothing else ever does."""

    class DeafSelector:
        """Accepts any registration and then never reports it ready."""

        def register(self, fileno, events, data):
            pass

        def select(self, timeout):
            return []

        def close(self):
            pass

    monkeypatch.setattr(daemon_module.selectors, "DefaultSelector", DeafSelector)
    monkeypatch.setattr(daemon_module.herdr, "EventStream",
                        lambda path, **kw: (_ for _ in ()).throw(OSError("no herdr")))
    device.fileno = lambda: 0
    device.queued_keys = [(0, True)]

    ticks = iter([0.0, 0.01, 0.02])

    def clock():
        try:
            return next(ticks)
        except StopIteration:
            raise Stop

    instance.clock = clock
    with pytest.raises(Stop):
        instance.run_forever()

    assert focused == ["w1:p1"], "the press was read without the selector announcing it"


# -- status polling ------------------------------------------------------


def agent_row(pane_id, status, revision=1, focused=False):
    """One row of `agent.list`, shaped as Herdr returns it."""
    return {"pane_id": pane_id, "agent": "claude", "agent_status": status,
            "revision": revision, "focused": focused}


def test_status_comes_from_the_poll_when_no_event_ever_arrives(rig, monkeypatch):
    # Measured live: the stream replays its backlog at ten events a second and
    # then goes quiet, delivering nothing for the next two minutes while five
    # real status changes happened. Colour cannot wait on it. See ADR 0005.
    instance, device, _focused, _ = rig
    load(instance, [agent_pane("w1:p1", "working")], "w1:p1")
    monkeypatch.setattr(daemon_module.herdr, "agents", lambda path: [agent_row("w1:p1", "blocked", focused=True)])

    instance._poll_status(10.0)
    instance._push(instance.render(10.0), 10.0)
    assert device.last_frame.keys[0] == "B", "no event arrived, and the key changed anyway"


def test_the_poll_paces_itself_and_keeps_the_loop_awake(rig, monkeypatch):
    instance, _device, _focused, _ = rig
    monkeypatch.setattr(daemon_module.herdr, "agents", lambda path: [])
    instance.stream = object()
    instance.config.status_poll_seconds = 0.5
    instance.boards[0].last_push_at = 100.0
    instance._next_reconcile = 130.0

    instance._poll_status(100.0)
    assert instance._next_status_poll == 100.5
    assert instance._timeout(100.0) == 0.5, "the loop must wake for its own poll"


def test_an_agent_leaving_frees_its_key_and_the_rest_move_up(rig, monkeypatch):
    # `agent.list` only lists agent panes, so absence means the agent left --
    # never that the pane did. The pane survives; its key does not (ADR 0009).
    instance, _device, _focused, _ = rig
    load(
        instance,
        [agent_pane("w1:p1", "idle"), agent_pane("w2:p1", "working"), agent_pane("w3:p1", "blocked")],
        "w1:p1",
    )
    assert instance.render(1.0).keys[:3] == "Iwb"
    monkeypatch.setattr(
        daemon_module.herdr,
        "agents",
        lambda path: [agent_row("w1:p1", "idle", focused=True), agent_row("w3:p1", "blocked")],
    )

    instance._poll_status(10.0)
    assert instance.render(10.0).keys[:3] == "Ib-", "w3:p1 takes the key w2:p1 had"


def test_the_order_holds_still_through_a_single_bad_poll(rig, monkeypatch):
    # One poll omitting an agent would otherwise renumber every key below it,
    # and the next poll half a second later would renumber them back.
    instance, _device, _focused, _ = rig
    instance.order.settle_seconds = 1.0
    load(
        instance,
        [agent_pane("w1:p1", "idle"), agent_pane("w2:p1", "working"), agent_pane("w3:p1", "blocked")],
        "w1:p1",
    )
    rows = [agent_row("w1:p1", "idle", focused=True), agent_row("w3:p1", "blocked")]
    monkeypatch.setattr(daemon_module.herdr, "agents", lambda path: rows)

    instance._poll_status(10.0)
    assert instance.render(10.0).keys[:3] == "I-b", (
        "w3:p1 has not moved: one missing row is not yet a departure"
    )
    assert instance._timeout(10.0) <= 1.0, "the loop must wake to commit the new order"

    rows.insert(1, agent_row("w2:p1", "working"))
    instance._poll_status(10.2)
    assert instance.render(10.2).keys[:3] == "Iwb", "and the blip cost nobody a key"


def test_an_agent_the_poll_finds_first_gets_a_key(rig, monkeypatch):
    instance, _device, _focused, _ = rig
    load(instance, [agent_pane("w1:p1", "idle")], "w1:p1")
    monkeypatch.setattr(
        daemon_module.herdr,
        "agents",
        lambda path: [agent_row("w1:p1", "idle", focused=True), agent_row("w5:p2", "working")],
    )

    instance._poll_status(10.0)
    frame = instance.render(10.0)
    assert frame.keys[1] == "w", "a new agent need not wait for the next reconcile"


def test_the_keys_take_the_order_herdr_lists_agents_in(rig, monkeypatch):
    # Not pane ID order, and not the order they were discovered in: the order
    # `agent.list` answers with, which is what the agents pane shows.
    instance, _device, focused, _ = rig
    load(instance, [agent_pane("w1:p1", "idle"), agent_pane("w2:p1", "idle")], "w1:p1")
    monkeypatch.setattr(
        daemon_module.herdr,
        "agents",
        lambda path: [agent_row("w2:p1", "working"), agent_row("w1:p1", "blocked", focused=True)],
    )

    instance._poll_status(10.0)
    assert instance.render(10.0).keys[:2] == "wB", "w2:p1 is listed first, so it is key 0"
    instance.handle_press(0)
    assert focused == ["w2:p1"], "and the key goes where the board says it does"



def test_the_poll_releases_focus_it_can_see_has_moved(rig, monkeypatch):
    # Focus is brightness. `agent.list` cannot name a shell pane, but a row
    # saying "not me" is enough to stop a key claiming focus it lost.
    instance, _device, _focused, _ = rig
    load(instance, [agent_pane("w1:p1", "idle", focused=True)], "w1:p1")
    assert instance.render(10.0).keys[0] == "I"

    monkeypatch.setattr(daemon_module.herdr, "agents", lambda path: [agent_row("w1:p1", "idle")])
    instance._poll_status(10.0)
    assert instance.render(10.0).keys[0] == "i"


def test_a_failed_poll_drops_herdr_like_any_other_request(rig, monkeypatch):
    instance, _device, _focused, _ = rig

    class Stream:
        def close(self):
            pass

    instance.stream = Stream()

    def gone(path):
        raise daemon_module.herdr.HerdrError("agent.list: connection closed before a reply")

    monkeypatch.setattr(daemon_module.herdr, "agents", gone)
    instance._poll_status(5.0)
    assert instance.stream is None, "the function key must show Herdr is gone"


def test_a_replayed_event_cannot_undo_a_poll():
    # The revision guard drops updates older than what we hold, so the poll has
    # to leave the high-water revision behind it -- a row carrying a lower one
    # would otherwise let stale history win the moment the replay resumed.
    from herdrkeys.herdr_state import HerdrState

    state = HerdrState()
    state.apply_snapshot({"panes": [agent_pane("w1:p1", "working", revision=36)], "focused_pane_id": None})
    state.apply_agents([agent_row("w1:p1", "blocked", revision=0)])
    state.apply_event({"data": {"type": "pane_updated", "pane": agent_pane("w1:p1", "idle", revision=12)}})
    assert state.panes["w1:p1"].state is AgentState.BLOCKED


# -- provisioning --------------------------------------------------------


@pytest.fixture
def board(tmp_path, monkeypatch):
    """A daemon with no keypad attached, and a fake board on a fake drive."""
    drive = tmp_path / "CIRCUITPY"
    drive.mkdir()
    calls = {"copied": [], "reset": []}
    monkeypatch.setattr(daemon_module.provision, "copy_firmware", lambda d: calls["copied"].append(d))
    monkeypatch.setattr(daemon_module.provision, "hard_reset", lambda p: calls["reset"].append(p) or True)
    monkeypatch.setattr(
        daemon_module.discovery, "find_ports",
        lambda: [type("P", (), {"device": "/dev/console", "interface": 0})()],
    )
    return drive, calls


def set_board(monkeypatch, drive, state):
    from herdrkeys.provision import Board

    monkeypatch.setattr(
        daemon_module.provision, "inspect",
        lambda *a, **k: None if state is None else Board(drive=drive, state=state),
    )


def test_a_board_running_our_firmware_is_provisioned(rig, board, monkeypatch):
    from herdrkeys.provision import DriveState

    instance, _device, _focused, _ = rig
    drive, calls = board
    set_board(monkeypatch, drive, DriveState.OURS)

    instance._maybe_provision(0.0)
    assert calls["copied"] == [drive]
    assert calls["reset"] == ["/dev/console"], "boot.py needs a re-enumeration to take effect"


def test_an_empty_board_is_provisioned(rig, board, monkeypatch):
    from herdrkeys.provision import DriveState

    instance, _device, _focused, _ = rig
    drive, calls = board
    set_board(monkeypatch, drive, DriveState.BLANK)
    instance._maybe_provision(0.0)
    assert calls["copied"] == [drive]


def test_somebody_elses_board_is_never_written_to(rig, board, monkeypatch, caplog):
    from herdrkeys.provision import DriveState

    instance, _device, _focused, _ = rig
    drive, calls = board
    set_board(monkeypatch, drive, DriveState.FOREIGN)

    with caplog.at_level("WARNING"):
        instance._maybe_provision(0.0)
    assert calls["copied"] == [] and calls["reset"] == []
    assert "adopt" in caplog.text, "and the user is told how to take it over deliberately"


def test_the_refusal_is_not_repeated_every_retry(rig, board, monkeypatch, caplog):
    from herdrkeys.provision import DriveState

    instance, _device, _focused, _ = rig
    drive, _calls = board
    set_board(monkeypatch, drive, DriveState.FOREIGN)

    with caplog.at_level("WARNING"):
        for tick in range(0, 600, 60):
            instance._provision_backoff.succeeded()
            instance._maybe_provision(float(tick))
    assert caplog.text.count("leaving it alone") == 1, "a reconnect loop must not become a log flood"


def test_provisioning_can_be_switched_off(rig, board, monkeypatch):
    from herdrkeys.provision import DriveState

    instance, _device, _focused, _ = rig
    drive, calls = board
    set_board(monkeypatch, drive, DriveState.OURS)
    instance.config.provision = False
    instance._maybe_provision(0.0)
    assert calls["copied"] == []


def test_no_keybow_attached_does_nothing_at_all(rig, monkeypatch):
    instance, _device, _focused, _ = rig
    monkeypatch.setattr(daemon_module.discovery, "find_ports", lambda: [])
    called = []
    monkeypatch.setattr(daemon_module.provision, "inspect", lambda *a, **k: called.append(True))
    instance._maybe_provision(0.0)
    assert called == [], "no board means nothing to inspect"


# -- the git key ---------------------------------------------------------


@pytest.fixture
def git_rig(rig, monkeypatch):
    """The daemon rig, with git, GitHub and the browser replaced by recordings.

    The lookup runs inline rather than on a thread, so a press has finished by
    the time `handle_press` returns. GitHub has no open pull requests unless a
    test says otherwise, through `pulls`.
    """
    instance, device, _focused, _activated = rig
    asked, opened = [], []
    pulls = {"answer": []}

    def fake_remote(cwd, *, remote="origin", timeout=5.0):
        asked.append(cwd)
        return {"/code/herdrkeys": "git@github.com:johnendean/herdrkeys.git"}.get(cwd)

    monkeypatch.setattr(daemon_module.remote_module, "remote_url", fake_remote)
    monkeypatch.setattr(daemon_module.remote_module, "open_url", lambda url, **kw: opened.append(url))
    monkeypatch.setattr(daemon_module.remote_module, "open_pull_requests", lambda page, **kw: pulls["answer"])
    monkeypatch.setattr(daemon_module.remote_module, "current_branch", lambda cwd: "feature")
    instance._spawn = lambda work: work()
    instance.pulls = pulls
    return instance, device, asked, opened


def git_pane(pane_id, cwd, *, focused=False):
    return {"pane_id": pane_id, "agent": "claude", "agent_status": "idle",
            "revision": 1, "focused": focused, "cwd": cwd}


def test_the_git_key_opens_the_focused_agents_repository(git_rig):
    instance, _device, _asked, opened = git_rig
    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")

    instance.handle_press(GIT_SLOT)

    assert opened == ["https://github.com/johnendean/herdrkeys"]


def test_the_git_key_follows_focus_rather_than_a_slot(git_rig):
    # Every other feature key is contextless; this one acts on whatever you are
    # looking at, so moving focus must move what it opens.
    instance, _device, _asked, opened = git_rig
    load(
        instance,
        [
            git_pane("w1:p1", "/elsewhere"),
            git_pane("w2:p1", "/code/herdrkeys", focused=True),
        ],
        "w2:p1",
    )

    instance.handle_press(GIT_SLOT)

    assert opened == ["https://github.com/johnendean/herdrkeys"]


def test_a_pane_outside_a_repository_flashes_its_own_key(git_rig):
    # Not the function key. Flashing that would say "nothing wants your
    # attention", which is a different statement about a different key.
    instance, device, _asked, opened = git_rig
    load(instance, [git_pane("w1:p1", "/elsewhere", focused=True)], "w1:p1")

    instance.handle_press(GIT_SLOT)

    assert opened == []
    assert device.flashed_slots == [GIT_SLOT]


def test_no_focused_agent_flashes_rather_than_guessing(git_rig):
    # An unfocused agent pane is not a default. Opening someone else's repo
    # because it happens to be the only one is worse than doing nothing.
    instance, device, asked, opened = git_rig
    load(instance, [git_pane("w1:p1", "/code/herdrkeys")], None)

    instance.handle_press(GIT_SLOT)

    assert opened == [] and asked == [], "git is not run when there is nothing to ask about"
    assert device.flashed_slots == [GIT_SLOT]


def test_a_focused_pane_with_no_directory_flashes(git_rig):
    instance, device, asked, opened = git_rig
    load(instance, [git_pane("w1:p1", None, focused=True)], "w1:p1")

    instance.handle_press(GIT_SLOT)

    assert opened == [] and asked == []
    assert device.flashed_slots == [GIT_SLOT]


def test_the_git_key_opens_the_agents_own_pull_request(git_rig):
    instance, _device, _asked, opened = git_rig
    instance.pulls["answer"] = [
        remote_module.PullRequest("https://github.com/johnendean/herdrkeys/pull/7", "other"),
        remote_module.PullRequest("https://github.com/johnendean/herdrkeys/pull/9", "feature"),
    ]
    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")

    instance.handle_press(GIT_SLOT)

    assert opened == ["https://github.com/johnendean/herdrkeys/pull/9"]


def test_other_branches_pull_requests_open_the_list_not_one_of_them(git_rig):
    instance, _device, _asked, opened = git_rig
    instance.pulls["answer"] = [
        remote_module.PullRequest("https://github.com/johnendean/herdrkeys/pull/7", "other"),
    ]
    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")

    instance.handle_press(GIT_SLOT)

    assert opened == ["https://github.com/johnendean/herdrkeys/pulls"]


def test_not_finding_out_about_pull_requests_still_opens_the_page(git_rig):
    # No gh, not logged in, offline: all None, and all the page. The key is
    # never worse than it was before it knew about pull requests.
    instance, device, _asked, opened = git_rig
    instance.pulls["answer"] = None
    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")

    instance.handle_press(GIT_SLOT)

    assert opened == ["https://github.com/johnendean/herdrkeys"]
    assert device.flashed_slots == []


def test_the_key_shows_it_is_looking_until_the_lookup_lands(git_rig):
    instance, device, _asked, opened = git_rig
    parked = []
    instance._spawn = parked.append  # a lookup that has not finished yet
    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")

    instance.handle_press(GIT_SLOT)
    assert instance.render(2.0).keys[GIT_SLOT] == GIT_LOOKING

    instance.handle_press(GIT_SLOT)
    assert len(parked) == 1, "a second press while looking is ignored, not queued"

    parked[0]()
    instance._collect_git_lookup()
    assert instance.render(3.0).keys[GIT_SLOT] != GIT_LOOKING
    assert opened == ["https://github.com/johnendean/herdrkeys"]


def test_a_lookup_that_finds_nowhere_flashes_once_it_lands(git_rig):
    # The flash writes to the keypad, so it comes from the loop's thread when
    # the result is collected, never from the worker.
    instance, device, _asked, _opened = git_rig
    parked = []
    instance._spawn = parked.append
    load(instance, [git_pane("w1:p1", "/elsewhere", focused=True)], "w1:p1")

    instance.handle_press(GIT_SLOT)
    parked[0]()
    assert device.flashed_slots == [], "not from the worker"

    instance._collect_git_lookup()
    assert device.flashed_slots == [GIT_SLOT]


def test_a_lookup_that_crashes_does_not_leave_the_key_looking(git_rig, monkeypatch):
    instance, device, _asked, _opened = git_rig

    def boom(page, **kw):
        raise RuntimeError("gh exploded")

    monkeypatch.setattr(daemon_module.remote_module, "open_pull_requests", boom)
    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")

    instance.handle_press(GIT_SLOT)

    assert instance._git_lookup is None
    assert device.flashed_slots == [GIT_SLOT]


def test_a_lookup_that_cannot_start_does_not_take_the_daemon_down(git_rig):
    instance, device, _asked, opened = git_rig

    def no_threads_left(work):
        raise RuntimeError("can't start new thread")

    instance._spawn = no_threads_left
    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")

    instance.handle_press(GIT_SLOT)

    assert instance._git_lookup is None, "not left looking"
    assert device.flashed_slots == [GIT_SLOT] and opened == []

    instance._spawn = lambda work: work()
    instance.handle_press(GIT_SLOT)
    assert opened == ["https://github.com/johnendean/herdrkeys"], "and the next press still works"


def test_git_is_never_run_while_rendering(git_rig):
    # The key is steady rather than lit-when-available precisely so that no
    # frame costs a subprocess. A regression here would put git between every
    # status poll and the LEDs.
    instance, _device, asked, _opened = git_rig
    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")

    for tick in range(10):
        instance.render(float(tick))

    assert asked == [], "rendering must not ask git anything"


PAGES = {
    "/code/herdrkeys": "https://github.com/johnendean/herdrkeys",
    "/code/elsewhere": "https://git.example.com/team/repo",
}


def test_the_frame_names_the_focused_agents_forge(rig, monkeypatch):
    instance, _device, _focused, _activated = rig
    monkeypatch.setattr(
        daemon_module.remote_module, "page_from_config", lambda cwd, **kw: PAGES.get(cwd)
    )

    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")
    assert instance.render(2.0).forge == "github"

    # A page on a host we cannot be sure of is a page, with no forge.
    load(instance, [git_pane("w1:p1", "/code/elsewhere", focused=True)], "w1:p1")
    frame = instance.render(4.0)
    assert frame.keys[GIT_SLOT] == GIT_PAGE and frame.forge is None

    load(instance, [git_pane("w1:p1", "/nowhere", focused=True)], "w1:p1")
    assert instance.render(6.0).forge is None


def test_the_frame_says_whether_the_focused_agent_has_a_page(rig, monkeypatch):
    instance, _device, _focused, _activated = rig
    monkeypatch.setattr(
        daemon_module.remote_module, "page_from_config", lambda cwd, **kw: PAGES.get(cwd)
    )

    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")
    assert instance.render(2.0).keys[GIT_SLOT] == GIT_PAGE

    load(instance, [git_pane("w1:p1", "/elsewhere", focused=True)], "w1:p1")
    assert instance.render(4.0).keys[GIT_SLOT] == GIT_NO_PAGE


def test_the_frame_follows_focus_between_repositories(rig, monkeypatch):
    instance, _device, _focused, _activated = rig
    monkeypatch.setattr(
        daemon_module.remote_module, "page_from_config", lambda cwd, **kw: PAGES.get(cwd)
    )
    panes = [git_pane("w1:p1", "/elsewhere", focused=True), git_pane("w2:p1", "/code/herdrkeys")]

    load(instance, panes, "w1:p1")
    assert instance.render(2.0).keys[GIT_SLOT] == GIT_NO_PAGE

    instance.state.focused_pane_id = "w2:p1"
    assert instance.render(3.0).keys[GIT_SLOT] == GIT_PAGE


def test_rendering_spawns_no_process(rig, monkeypatch):
    # The whole reason the colour is read from .git/config: render runs on
    # every pass of the loop, at least twice a second. A subprocess here would
    # sit between every status poll and the LEDs -- 14.2ms against 0.055ms --
    # and a git that hangs would freeze all sixteen keys, not just this one.
    def forbidden(*args, **kwargs):
        raise AssertionError("rendering must not spawn a process")

    instance, _device, _focused, _activated = rig
    monkeypatch.setattr(daemon_module.remote_module.subprocess, "run", forbidden)
    load(instance, [git_pane("w1:p1", "/code/herdrkeys", focused=True)], "w1:p1")

    for tick in range(10):
        instance.render(float(tick))


# -- more than one board ----------------------------------------------------


@pytest.fixture
def two_boards(rig):
    """The rig's daemon with a second fake board beside the first."""
    instance, first, focused, activated = rig
    second = FakeDevice()
    extra = daemon_module.Board("second", lambda now: second, Backoff(0.0, 0.0))
    extra.device = second
    instance.boards.append(extra)
    return instance, first, second, focused


def test_every_board_is_shown_the_same_frame(two_boards):
    instance, first, second, _ = two_boards
    load(instance, [agent_pane("w1:p1", "blocked")], None)
    instance._push(instance.render(2.0), 2.0)
    assert first.last_frame is not None
    assert first.last_frame == second.last_frame


def test_a_press_on_either_board_means_the_same_thing(two_boards):
    instance, _first, second, focused = two_boards
    load(instance, [agent_pane("w1:p1", "idle"), agent_pane("w2:p1", "idle")], None)
    second.queued_keys = [(1, True)]
    instance._pump_boards(2.0)
    assert focused == ["w2:p1"]


def test_a_flash_shows_on_every_board(two_boards):
    instance, first, second, _ = two_boards
    load(instance, [agent_pane("w1:p1", "idle")], None)
    instance.handle_press(FN_SLOT)  # nothing wants you
    assert first.flashes == 1 and second.flashes == 1


def test_losing_one_board_leaves_the_other_lit(two_boards):
    instance, first, second, _ = two_boards
    load(instance, [agent_pane("w1:p1", "idle")], None)

    def unplugged(frame):
        raise daemon_module.DeviceError("gone")

    first.send_frame = unplugged
    instance._push(instance.render(2.0), 2.0)
    assert instance.boards[0].device is None
    assert second.last_frame is not None, "the other board never noticed"


def test_a_board_the_host_draws_keeps_the_loop_awake_while_it_moves(two_boards):
    instance, _first, second, _ = two_boards
    for board in instance.boards:
        board.last_push_at = 100.0
    second.next_change = lambda now: 0.2
    instance._herdr_backoff = Backoff(60.0, 60.0)
    instance._herdr_backoff.failed(100.0)  # nothing else due for a minute
    assert instance._timeout(100.0) == pytest.approx(0.2)


def test_an_absent_board_is_waited_for_not_an_error(rig):
    instance, _device, _focused, _ = rig
    board = daemon_module.Board("absent", lambda now: None, Backoff(1.0, 1.0))
    instance._connect_board(board, 5.0)
    assert board.device is None
    assert not board.backoff.ready(5.5)


def test_closing_the_daemon_lets_every_board_go(two_boards):
    instance, first, second, _ = two_boards
    instance.close()
    assert first.closed and second.closed
    assert all(board.device is None for board in instance.boards)


def test_a_board_dropped_by_an_earlier_press_is_not_read(two_boards):
    # A function-key press on the first board with nothing wanting you
    # flashes every board; the second is unplugged, so the flash drops it
    # partway through reading presses.
    instance, first, second, _ = two_boards
    load(instance, [agent_pane("w1:p1", "idle")], None)

    def unplugged(slot=None):
        raise daemon_module.DeviceError("gone")

    second.flash = unplugged
    first.queued_keys = [(FN_SLOT, True)]
    instance._pump_boards(2.0)
    assert instance.boards[1].device is None
    assert instance.boards[0].device is first, "the daemon and the first board carry on"


# -- the one microphone across boards (ADR 0017) -----------------------------


def test_return_on_one_board_closes_the_microphone_the_other_holds(two_boards):
    instance, keybow, cn001, _ = two_boards
    keybow.can_type = True
    press(instance, keybow, MIC_SLOT, 2.0, up_after=0.1)  # latched on the Keybow

    press(instance, cn001, RETURN_SLOT, 3.0)
    assert not keybow.holding, "there is one microphone, whichever board holds it"
    assert instance.host_typist.returns == 0 and keybow.returns == 0


def test_losing_the_board_that_opened_the_microphone_closes_it(two_boards):
    instance, keybow, cn001, _ = two_boards
    press(instance, cn001, MIC_SLOT, 2.0, up_after=0.1)
    assert instance.host_typist.holding

    instance._drop_board(instance.boards[1], 3.0, "unplugged")
    assert not instance.host_typist.holding, "a CN001 unplugged mid-dictation must not leave Flow listening"


def test_a_starting_daemon_lets_go_of_what_a_crashed_one_held():
    # A crash leaves Flow listening -- measured, not supposed -- and launchd
    # restarts us, so starting is the moment to let go (ADR 0017).
    host = FakeHostTypist()
    Daemon(Config(), device_factory=FakeDevice, host_typist=host)
    assert host.holds == [False]


def test_a_daemon_starting_without_the_permission_posts_nothing():
    # Posting without it makes macOS raise its own dialog, asking before anyone
    # has tried to dictate -- and nothing it posts would land anyway.
    host = FakeHostTypist()
    host.allowed = False
    Daemon(Config(), device_factory=FakeDevice, host_typist=host)
    assert host.holds == []


def test_closing_the_daemon_closes_the_microphone(rig):
    instance, device, _focused, _ = rig
    press(instance, device, MIC_SLOT, 2.0, up_after=0.1)

    instance.close()
    assert not instance.host_typist.holding


def test_without_the_permission_a_press_flashes_rather_than_pretending(rig):
    instance, device, _focused, _ = rig
    instance.host_typist.allowed = False

    press(instance, device, MIC_SLOT, 2.0, up_after=0.1)
    press(instance, device, RETURN_SLOT, 3.0)
    assert not instance.host_typist.holding and instance.host_typist.returns == 0
    assert instance.render(3.0).keys[MIC_SLOT] == MIC, "the frame must not claim a microphone that is not open"
    assert device.flashed_slots == [MIC_SLOT, RETURN_SLOT]


def test_a_board_that_types_for_itself_needs_no_permission(rig):
    instance, device, _focused, _ = rig
    device.can_type = True
    instance.host_typist.allowed = False

    press(instance, device, MIC_SLOT, 2.0)
    assert device.holding and device.flashes == 0


def test_a_latch_times_out_on_its_own_and_the_loop_wakes_for_it(rig):
    instance, device, _focused, _ = rig
    press(instance, device, MIC_SLOT, 2.0, up_after=0.1)
    assert instance.render(3.0).keys[MIC_SLOT] == MIC_LATCHED
    assert instance._timeout(2.1 + LATCH_TIMEOUT - 0.005) <= 0.01

    instance.render(2.1 + LATCH_TIMEOUT + 1)
    assert not instance.host_typist.holding
    assert instance.render(2.1 + LATCH_TIMEOUT + 1).keys[MIC_SLOT] == MIC


def test_the_first_press_that_needs_the_permission_asks_for_it_once(rig):
    # macOS gives the permission to whichever process asks, so the daemon asks
    # itself -- and only when you have just tried to dictate (ADR 0017).
    instance, device, _focused, _ = rig
    instance.host_typist.allowed = False
    assert instance.host_typist.asked == 0, "nothing is asked for before it is wanted"

    press(instance, device, MIC_SLOT, 2.0, up_after=0.1)
    press(instance, device, RETURN_SLOT, 3.0)
    press(instance, device, MIC_SLOT, 4.0, up_after=0.1)
    assert instance.host_typist.asked == 1, "one dialog, not one per press"


def test_a_press_after_the_permission_is_granted_restarts_the_daemon_to_use_it(rig):
    # A grant made in the dialog the daemon raised never reaches the daemon
    # itself: only a process started afterwards can type (ADR 0017).
    instance, device, _focused, _ = rig
    host = instance.host_typist
    host.allowed = False
    press(instance, device, MIC_SLOT, 2.0, up_after=0.1)

    host.allowed_afresh = True
    with pytest.raises(daemon_module.Restart):
        press(instance, device, MIC_SLOT, 3.0)
    assert not host.holding


def test_a_permission_granted_without_the_daemon_asking_still_restarts_it(rig):
    # Allowed in System Settings, or in a dialog macOS raised on its own.
    instance, device, _focused, _ = rig
    instance.host_typist.allowed = False
    instance.host_typist.allowed_afresh = True
    with pytest.raises(daemon_module.Restart):
        press(instance, device, MIC_SLOT, 2.0)
    assert instance.host_typist.asked == 0


def test_a_press_before_the_permission_is_granted_does_not_restart(rig):
    instance, device, _focused, _ = rig
    instance.host_typist.allowed = False
    press(instance, device, MIC_SLOT, 2.0, up_after=0.1)
    press(instance, device, MIC_SLOT, 3.0, up_after=0.1)
    assert device.flashed_slots == [MIC_SLOT, MIC_SLOT]


def test_a_keybow_that_cannot_be_told_to_type_is_dropped_not_the_daemon(two_boards):
    instance, keybow, cn001, _ = two_boards
    keybow.can_type = True

    def unplugged(on):
        raise daemon_module.DeviceError("gone")

    keybow.hold = unplugged
    press(instance, keybow, MIC_SLOT, 2.0)
    assert instance.boards[0].device is None
    assert instance.render(2.0).keys[MIC_SLOT] == MIC, "a microphone nobody holds is not open"


# -- usage on the strip (ADR 0019) ------------------------------------------------

from herdrkeys import usage as usage_module  # noqa: E402
from herdrkeys.model import PLAN_KEY  # noqa: E402


class StripDevice(FakeDevice):
    """A board with a strip and a plan key, like the CN001."""

    def __init__(self):
        super().__init__()
        self.shown = []

    def show_usage(self, plan, reading, *, stale):
        self.shown.append((plan, reading, stale))


def plan_reading(percent):
    return usage_module.Usage((usage_module.Gauge("5H", usage_module.Limit(percent, None)),))


READING = plan_reading(7.0)
COPILOT = plan_reading(20.0)


def usage_rig(rig, *, plans=("claude", "copilot")):
    instance, keybow, _, _ = rig
    instance.config.plans = plans
    asked = []

    def asking(name, answer):
        def ask():
            asked.append(name)
            return answer

        return ask

    answers = {"claude": READING, "copilot": COPILOT}
    instance.usage = {
        name: usage_module.Poller(ask=asking(name, answers[name]), spawn=lambda work: work(), name=name)
        for name in plans
    }
    instance.shown_plan = plans[0] if plans else None
    return instance, keybow, asked


def with_strip(instance):
    strip = StripDevice()
    board = daemon_module.Board("cn001", lambda now: strip, Backoff(0.0, 0.0))
    board.device = strip
    instance.boards.append(board)
    return strip


def test_usage_is_not_asked_for_with_no_board_to_show_it_on(rig):
    instance, _keybow, asked = usage_rig(rig)
    instance._poll_usage(0.0)
    assert asked == []


def test_a_board_with_a_strip_is_shown_the_first_plans_usage_and_how_old_it_is(rig):
    instance, _keybow, asked = usage_rig(rig)
    strip = with_strip(instance)
    instance._poll_usage(0.0)
    assert asked == ["claude"], "only the shown plan is asked about"
    instance._push(instance.render(0.0), 0.0)
    assert strip.shown[-1] == ("claude", READING, False)
    instance._push(instance.render(400.0), 400.0)
    assert strip.shown[-1] == ("claude", READING, True), "five minutes without a reading is stale"


def test_usage_can_be_turned_off(rig):
    instance, _keybow, asked = usage_rig(rig, plans=())
    strip = with_strip(instance)
    instance._poll_usage(0.0)
    instance._push(instance.render(0.0), 0.0)
    assert asked == [] and strip.shown == []


def test_the_plan_key_shows_the_next_plan_and_asks_about_it_straight_away(rig):
    instance, _keybow, asked = usage_rig(rig)
    strip = with_strip(instance)
    instance._poll_usage(0.0)
    press(instance, strip, PLAN_KEY, 10.0, up_after=0.1)
    assert instance.shown_plan == "copilot"
    assert strip.flashed_slots == [PLAN_KEY], "heard you, on the key you pressed"
    instance._poll_usage(10.2)
    assert asked == ["claude", "copilot"]
    instance._push(instance.render(10.2), 10.2)
    assert strip.shown[-1] == ("copilot", COPILOT, False)
    instance._poll_usage(70.0)
    assert asked == ["claude", "copilot"], "Claude is not asked about while Copilot is shown"


def test_switching_back_shows_the_last_reading_and_asks_only_when_it_is_due(rig):
    instance, _keybow, asked = usage_rig(rig)
    strip = with_strip(instance)
    instance._poll_usage(0.0)
    press(instance, strip, PLAN_KEY, 10.0)
    instance._poll_usage(10.0)
    press(instance, strip, PLAN_KEY, 20.0)
    assert instance.shown_plan == "claude", "the last plan wraps round to the first"
    instance._poll_usage(20.0)
    assert asked == ["claude", "copilot"], "a reading from 20 seconds ago is not due again"
    instance._push(instance.render(20.0), 20.0)
    assert strip.shown[-1] == ("claude", READING, False)
    instance._poll_usage(60.0)
    assert asked == ["claude", "copilot", "claude"]


def test_with_one_plan_the_plan_key_only_says_it_heard_you(rig):
    instance, _keybow, _asked = usage_rig(rig, plans=("copilot",))
    strip = with_strip(instance)
    press(instance, strip, PLAN_KEY, 0.0)
    assert instance.shown_plan == "copilot"
    assert strip.flashed_slots == [PLAN_KEY]


def test_the_plan_key_is_not_an_agent_key(rig):
    instance, _keybow, _asked = usage_rig(rig)
    strip = with_strip(instance)
    load(instance, [agent_pane("w1:p1", "done")], None)
    focused = rig[2]
    press(instance, strip, PLAN_KEY, 2.0)
    assert focused == []


def test_an_answer_on_its_way_when_its_plan_is_put_away_is_still_collected(rig):
    instance, _keybow, _asked = usage_rig(rig)
    with_strip(instance)
    pending = []
    instance.usage["claude"] = usage_module.Poller(ask=lambda: READING, spawn=pending.append, name="claude")
    instance._poll_usage(0.0)
    instance._next_plan()
    pending.pop()()
    instance._poll_usage(1.0)
    assert instance.usage["claude"].reading == READING
