"""Wiring: Herdr on one side, the boards on the other, the reducer in between.

Every side fails independently and routinely -- you unplug a keypad, Herdr
restarts on update -- so the daemon never exits voluntarily. Herdr and each
board have their own reconnect loop with capped backoff, and launchd's
KeepAlive is only a crash net. Cycling the process for a routine reconnect would drop the connection to
Herdr for no reason, and the keys go dark while it is gone.
"""

from __future__ import annotations

import logging
import selectors
import sys
import threading
import time
from concurrent.futures import Future
from pathlib import Path

from . import activate as activate_app
from . import cn001, discovery, herdr, provision, reducer
from . import usage as usage_module
from . import remote as remote_module
from .config import Config
from .device import Device, DeviceError, SerialDevice
from .herdr_state import HerdrState
from .microphone import Microphone, Typist
from .model import FN_SLOT, GIT_SLOT, MIC_SLOT, PLAN_KEY, RETURN_SLOT, Frame
from .paths import legacy_slot_map_path
from .plans import PLANS
from .settling import OrderSettler, Settler

log = logging.getLogger("herdrkeys")

# How a running daemon is recognised from outside, so `doctor` can tell "the
# firmware is broken" apart from "the daemon already has the port".
PROCESS_MARKER = "herdrkeys run"

IDLE_TIMEOUT = 1.0

# Frames are only pushed when they change, so a steady session can go minutes
# without one. The board treats silence as the daemon having died, so resend the
# current frame periodically to prove otherwise. Must be comfortably shorter
# than HOST_TIMEOUT in device/code.py.
HEARTBEAT_SECONDS = 2.0

# How often the loop looks in on a git key lookup while one is running, so the
# key stops showing it -- or flashes -- promptly rather than a whole idle pass
# later.
LOOKUP_POLL_SECONDS = 0.05


def _in_background(work) -> None:
    threading.Thread(target=work, name="git-key", daemon=True).start()

# Herdr replays a backlog on subscribe, and a replayed event can carry the same
# per-pane revision as the snapshot taken alongside it -- Herdr does not bump
# `revision` for every status change. The revision guard drops strictly-older
# updates but cannot drop those, so history folded after a snapshot overwrites
# it and the grid shows a state the agent was in minutes ago.
#
# The replay is also rate-limited: 94 backlog events took about four seconds to
# arrive on a real session, and how many there are depends on how long that
# session has been alive. So the corrective reconcile waits for the stream to go
# quiet rather than for a fixed delay, which would race a longer backlog.
BACKLOG_QUIET_SECONDS = 0.75

# ...but a busy session might never fall quiet, and the grid has to light up
# eventually. Reconcile regardless once this long has passed since connecting.
BACKLOG_MAX_SECONDS = 10.0


def remove_legacy_slot_map() -> None:
    """Delete the slot map left behind by the versions that kept one.

    Keys are positions in Herdr's list now and nothing persists between runs
    (ADR 0009). The file is ours, in our own state directory, and nothing will
    ever read it again -- but it looks exactly like live state to anyone running
    `doctor` after a puzzling session, and what it says will not match the
    board. Leaving a file that lies is worse than removing one.
    """
    path = legacy_slot_map_path()
    try:
        path.unlink()
    except FileNotFoundError:
        return
    except OSError as exc:
        log.debug("could not remove the old slot map at %s: %s", path, exc)
        return
    log.info("removed the old slot map at %s; keys follow herdr's order now", path)


class Restart(Exception):
    """The daemon wants to start over as a fresh process.

    Raised once it can see that the permission to type has been granted: macOS
    tells a running process about a grant only if it had one when it started,
    so the grant made in the dialog the daemon raised is one only a new process
    can use (ADR 0017).
    """


class Board:
    """One keypad: how to reach it, and what it was last shown.

    Every board is shown the same frame and every board's press means the same
    thing, so the daemon holds one of these per kind of keypad and treats them
    alike (CONTEXT.md, "Board"). Absent is a normal state for any of them.
    """

    def __init__(self, name: str, connect, backoff: Backoff) -> None:
        self.name = name
        # (now) -> Device, or None when no such board is attached. Raises
        # OSError or DeviceError when one is attached and will not talk.
        self.connect = connect
        self.backoff = backoff
        self.device: Device | None = None
        self.last_frame: Frame | None = None
        self.last_push_at = 0.0
        self.last_error: str | None = None


class Backoff:
    def __init__(self, minimum: float, maximum: float) -> None:
        self.minimum, self.maximum = minimum, maximum
        self._next_attempt = 0.0
        self._delay = minimum

    def ready(self, now: float) -> bool:
        return now >= self._next_attempt

    def failed(self, now: float) -> None:
        self._next_attempt = now + self._delay
        self._delay = min(self.maximum, self._delay * 2)

    def succeeded(self) -> None:
        self._delay = self.minimum
        self._next_attempt = 0.0

    def wait_for(self, now: float) -> float:
        return max(0.0, self._next_attempt - now)


def _go_to_git(cwd: str) -> bool:
    """The git key's whole journey, run off the loop. False if there was nowhere."""
    page = remote_module.page_for(cwd)
    if page is None:
        return False
    pulls = remote_module.open_pull_requests(page)
    url = remote_module.destination(page, remote_module.current_branch(cwd), pulls)
    log.info("opening %s", url)
    remote_module.open_url(url)
    return True


class Daemon:
    def __init__(
        self, config: Config, *, clock=time.monotonic, device_factory=None, host_typist=None
    ) -> None:
        self.config = config
        self.clock = clock
        self.device_factory = device_factory
        self.socket_path: Path = config.socket_path or herdr.default_socket_path()
        self.state = HerdrState()
        self.settler = Settler(config.settle_seconds)
        self.order = OrderSettler(config.settle_seconds)

        self.stream: herdr.EventStream | None = None

        self._herdr_backoff = Backoff(config.reconnect_min_seconds, config.reconnect_max_seconds)

        def backoff() -> Backoff:
            return Backoff(config.reconnect_min_seconds, config.reconnect_max_seconds)

        if device_factory is not None:
            self.boards = [Board("keypad", lambda now: device_factory(), backoff())]
        else:
            self.boards = [
                Board("keybow", self._open_keybow, backoff()),
                Board("cn001", self._open_cn001, backoff()),
            ]
        self._next_reconcile = 0.0
        self._next_status_poll = 0.0
        self._backlog_settling = False
        self._last_event_at = 0.0
        self._backlog_deadline = 0.0
        self._provision_backoff = Backoff(5.0, 60.0)
        self._refused: str | None = None
        self._host_app: str | None = config.terminal_app
        # The git key's lookup, while one is running. Its result is whether
        # anything was found: False is answered with a flash, which writes to
        # the keypad, so it is collected here on the loop's own thread rather
        # than done from the worker.
        self._git_lookup: Future | None = None
        self._spawn = _in_background
        # Each plan's usage, for any board with a strip to show it on (ADRs
        # 0019, 0020). Only the shown plan is asked about; the others keep
        # their last reading for when they are shown again. The first is
        # shown on every start: nothing is remembered between runs.
        self.usage: dict[str, usage_module.Poller] = {
            name: usage_module.Poller(ask=PLANS[name].ask, name=name) for name in config.plans
        }
        self.shown_plan: str | None = config.plans[0] if config.plans else None
        # The one microphone, and what types for a board that cannot (ADR 0017).
        if host_typist is None:
            from .macos import HostTypist

            host_typist = HostTypist()
        self.host_typist = host_typist
        self.microphone = Microphone()
        self._asked_to_type = False
        # A daemon that crashed holding the hotkey left Flow listening, and
        # launchd restarting it is what brings us here: let go before anything
        # else. A release with nothing held does nothing, so this costs nothing
        # on an ordinary start. Unless it cannot type: then nothing it posts
        # lands, and posting anyway makes macOS ask for the permission before
        # anyone has tried to dictate.
        if host_typist.can_type():
            self._quietly(lambda: host_typist.hold(False))

    # -- connections -----------------------------------------------------

    def _connect_herdr(self, now: float) -> None:
        try:
            self.stream = herdr.EventStream(self.socket_path)
            self._reconcile(now)
            self._backlog_settling = True
            self._last_event_at = now
            self._backlog_deadline = now + BACKLOG_MAX_SECONDS
            self._herdr_backoff.succeeded()
            log.info("connected to herdr at %s", self.socket_path)
        except (OSError, herdr.HerdrError) as exc:
            self.stream = None
            self._herdr_backoff.failed(now)
            log.debug("herdr connect failed: %s", exc)

    def _drop_herdr(self, now: float, reason: str) -> None:
        log.warning("herdr connection lost: %s", reason)
        if self.stream is not None:
            self.stream.close()
        self.stream = None
        self.state = HerdrState()
        self._backlog_settling = False
        self._herdr_backoff.failed(now)

    def _connect_board(self, board: Board, now: float) -> None:
        try:
            device = board.connect(now)
        except (OSError, DeviceError) as exc:
            board.device = None
            board.backoff.failed(now)
            # Once per distinct reason: a board that will not talk usually
            # keeps not talking for the same reason -- another app holding the
            # CN001, say -- and a line every backoff says nothing new.
            if str(exc) != board.last_error:
                board.last_error = str(exc)
                log.warning("%s connect failed: %s", board.name, exc)
            return
        if device is None:
            board.backoff.failed(now)
            return
        board.device = device
        board.backoff.succeeded()
        board.last_error = None
        board.last_frame = None  # force a full frame onto a fresh board
        log.info("connected to %s (%s)", board.name, device.firmware)

    def _open_keybow(self, now: float) -> Device | None:
        port = self.config.serial_port or discovery.find_data_port()
        if port is None:
            self._maybe_provision(now)
            return None
        return SerialDevice(port)

    def _open_cn001(self, now: float) -> Device | None:
        return cn001.open_cn001(
            brightness=self.config.cn001_brightness, can_type=self.host_typist.can_type
        )

    def _maybe_provision(self, now: float) -> None:
        """Put the firmware on a board that has no data channel yet.

        Only a board already running herdrkeys, or carrying nothing, is written
        to. Somebody else's firmware is left alone: it may be the only copy they
        have, and installing herdrkeys is not consent to destroy it days later
        when a different board gets plugged in.
        """
        if not self.config.provision or not self._provision_backoff.ready(now):
            return
        ports = discovery.find_ports()
        if not ports:
            return  # no Keybow attached at all
        board = provision.inspect()
        if board is None:
            self._provision_backoff.failed(now)
            log.warning("keybow present but its CIRCUITPY drive is not mounted")
            return
        if not board.may_write:
            self._provision_backoff.failed(now)
            if self._refused != str(board.drive):
                self._refused = str(board.drive)
                log.warning(
                    "%s carries firmware that is not herdrkeys; leaving it alone. "
                    "Run 'herdrkeys adopt' to save it and take the board over.",
                    board.drive,
                )
            return
        self._refused = None
        try:
            provision.copy_firmware(board.drive)
        except (OSError, FileNotFoundError) as exc:
            self._provision_backoff.failed(now)
            log.warning("could not write firmware to %s: %s", board.drive, exc)
            return
        log.info("wrote firmware to %s; resetting the board", board.drive)
        if not provision.hard_reset(ports[0].device):
            log.warning("could not reset the board; unplug and replug it to finish")
        self._provision_backoff.failed(now)

    def _quietly(self, typing) -> None:
        """Type something that must not take the daemon down if it will not go."""
        try:
            typing()
        except (OSError, DeviceError) as exc:
            log.warning("could not type: %s", exc)

    def _drop_board(self, board: Board, now: float, reason: str) -> None:
        log.warning("%s connection lost: %s", board.name, reason)
        if board.device is not None:
            # A CN001 unplugged mid-dictation would otherwise leave the host
            # holding Right Option for a board that is no longer there.
            typist = self._typist(board.device)
            self._quietly(lambda: self.microphone.lost(typist))
            board.device.close()
        board.device = None
        board.last_frame = None
        board.backoff.failed(now)

    def _connected(self) -> list[Board]:
        return [board for board in self.boards if board.device is not None]

    def _flash(self, slot: int | None = None) -> None:
        """Flash a key on every board: a flash is part of what the boards show."""
        for board in self._connected():
            try:
                board.device.flash(slot)
            except DeviceError as exc:
                self._drop_board(board, self.clock(), str(exc))

    def close(self) -> None:
        """Let every board go. The CN001 blanks itself; a Keybow notices silence."""
        self._quietly(self.microphone.close)
        for board in self._connected():
            board.device.close()
            board.device = None

    # -- herdr ingest ----------------------------------------------------

    def _reconcile(self, now: float) -> None:
        """Take a snapshot as truth.

        Needed on every reconnect, and periodically: the backlog Herdr replays on
        subscribe is not guaranteed to reach back to session start, so folding
        events alone could leave a pane the daemon never heard about.
        """
        snapshot = herdr.snapshot(self.socket_path)
        self.state.apply_snapshot(snapshot)
        self._next_reconcile = now + self.config.reconcile_seconds

    def _poll_status(self, now: float) -> None:
        """Ask Herdr what every agent is doing.

        The event stream cannot be relied on for this. Measured against a live
        session: `events.subscribe` replays its backlog at about ten events a
        second and then goes quiet, delivering nothing for the next two minutes
        while five real status changes happened. Rendering what the stream says
        therefore means rendering the last reconcile, up to thirty seconds stale.
        Asking costs 0.22ms, so ask often and treat the stream as a bonus.
        """
        try:
            self.state.apply_agents(herdr.agents(self.socket_path))
        except (OSError, herdr.HerdrError) as exc:
            self._drop_herdr(now, str(exc))
            return
        self._next_status_poll = now + self.config.status_poll_seconds

    def _pump_herdr(self, now: float) -> None:
        if self.stream is None:
            return
        try:
            events = self.stream.read_events()
        except (OSError, herdr.HerdrError) as exc:
            self._drop_herdr(now, str(exc))
            return
        if events:
            self._last_event_at = now
        if self._backlog_settling:
            # Herdr is replaying history. Applying it animates the session's past
            # across the keys -- focus strobing between agents, agents appearing
            # and vanishing -- so drop it. The snapshot taken at connect is
            # already truth, and another one follows once the replay stops, so
            # nothing is lost by ignoring the stream until then.
            events = []
        for event in events:
            self.state.apply_event(event)
        if self._backlog_done(now):
            self._settle_backlog(now)

    def _backlog_done(self, now: float) -> bool:
        if not self._backlog_settling:
            return False
        return now - self._last_event_at >= BACKLOG_QUIET_SECONDS or now >= self._backlog_deadline

    def _settle_backlog(self, now: float) -> None:
        """Re-apply truth once the replayed history has stopped arriving."""
        self._backlog_settling = False
        try:
            self._reconcile(now)
        except (OSError, herdr.HerdrError) as exc:
            self._drop_herdr(now, str(exc))

    # -- key presses -----------------------------------------------------

    def _focus(self, pane_id: str) -> None:
        try:
            herdr.focus_agent(self.socket_path, pane_id)
        except (OSError, herdr.HerdrError) as exc:
            log.warning("focus %s failed: %s", pane_id, exc)
            return
        if not self.config.activate_terminal:
            return
        if self._host_app is None:
            self._host_app = activate_app.detect_host_app()
        if self._host_app:
            activate_app.activate(self._host_app)

    def _focused_pane(self):
        return next(
            (pane for pane in self.state.agent_panes().values() if pane.focused), None
        )

    def _open_git(self) -> None:
        """Open the most specific place the focused agent's repository has.

        Git and GitHub are asked here and nowhere else. Resolving either on the
        render path would put a subprocess -- and for GitHub a network round
        trip -- between every status poll and the LEDs, to answer a question
        nothing is asking until a finger lands on the key.

        Even here they are asked off the loop's thread. Half a second is what
        GitHub takes on a good day, and the loop is what animates every other
        key; a press must not freeze the board while it waits (ADR 0013). A
        second press while one is still looking is ignored rather than queued.

        A flash covers every way this can come to nothing -- no focused agent,
        no directory, not a repository, no `origin`, a remote that names no web
        host -- because the key does the same thing in all of them, and none of
        them is an error worth a log line every time you lean on the board.
        """
        if self._git_lookup is not None:
            return
        focused = self._focused_pane()
        cwd = focused.cwd if focused else None
        if cwd is None:
            self._flash_git()
            return
        lookup: Future = Future()
        self._git_lookup = lookup

        def work() -> None:
            try:
                lookup.set_result(_go_to_git(cwd))
            except Exception as exc:  # a thread that dies silently leaves the key stuck looking
                log.warning("git key lookup failed: %s", exc)
                lookup.set_result(False)

        try:
            self._spawn(work)
        except RuntimeError as exc:
            # The system would not give us a thread. Outside `work`, so nothing
            # else would clear the lookup, and the daemon must outlive this.
            log.warning("git key lookup could not start: %s", exc)
            self._git_lookup = None
            self._flash_git()
            return
        self._collect_git_lookup()

    def _collect_git_lookup(self) -> None:
        lookup = self._git_lookup
        if lookup is None or not lookup.done():
            return
        self._git_lookup = None
        if not lookup.result():
            self._flash_git()

    def _flash_git(self) -> None:
        # This key, not the function key: flashing that would say "nothing
        # wants your attention", a different statement.
        self._flash(GIT_SLOT)

    def _typist(self, device: Device) -> Typist:
        """Whatever types for this board: the board itself where it can."""
        return device if device.can_type else self.host_typist

    def _can_type(self, typist: Typist) -> bool:
        # A board types for itself without asking anyone; only the host needs
        # the permission.
        return typist is not self.host_typist or self.host_typist.can_type()

    def _ask_to_type(self) -> None:
        """Ask macOS, once a run, to let the daemon type for the CN001.

        From here and nowhere else: the permission goes to whichever process
        asks, so a command run in a terminal would grant the terminal, not the
        daemon. And only on a press: someone who has just tried to dictate has
        asked for it, which is the consent ADR 0004 wants.
        """
        if self._asked_to_type:
            return
        self._asked_to_type = True
        log.warning(
            "the cn001 cannot type: allow %s in System Settings > Privacy & Security > Accessibility",
            sys.executable,
        )
        self._quietly(self.host_typist.ask)

    def handle_key(self, board: Board, slot: int | str, down: bool, now: float) -> None:
        device = board.device
        if slot == PLAN_KEY:
            if down:
                self._next_plan()
                try:
                    device.flash(PLAN_KEY)  # heard you, even with one plan to show
                except DeviceError as exc:
                    self._drop_board(board, now, str(exc))
            return
        if slot in (MIC_SLOT, RETURN_SLOT) and down:
            # Without the permission macOS drops what we post without a word,
            # so a press that cannot type says so on the key you pressed
            # rather than lighting a microphone nobody is listening to.
            if not self._can_type(self._typist(device)):
                # However it was granted -- in the dialog we raised, one macOS
                # raised, or in System Settings -- only a new process can use it.
                if self.host_typist.can_type_afresh():
                    log.info("allowed to type now; restarting to use it")
                    raise Restart
                self._ask_to_type()
                try:
                    device.flash(slot)
                except DeviceError as exc:
                    self._drop_board(board, now, str(exc))
                return
        if slot == MIC_SLOT:
            typist = self._typist(device)
            if down:
                self.microphone.down(typist, now)
            else:
                self.microphone.up(typist, now)
            return
        if not down:
            return  # every other key acts as it goes down
        if slot == RETURN_SLOT:
            self.microphone.press_return(self._typist(device))
            return
        self.handle_press(slot)

    def handle_press(self, slot: int) -> None:
        agent_panes = self.state.agent_panes()
        # The settled grid, which is the one the keys were drawn from. Reading
        # the live order here would mean a press landing on an agent that is
        # not yet under that key.
        grid = self.order.settled()
        if slot == GIT_SLOT:
            self._open_git()
            return
        if slot == FN_SLOT:
            target = reducer.next_attention_target(agent_panes, grid, self.settler)
            if target is None:
                self._flash()  # heard you; nothing wants you
                return
            self._focus(target)
            return
        pane_id = reducer.pane_for_slot(slot, agent_panes, grid)
        if pane_id is not None:
            self._focus(pane_id)

    def _pump_boards(self, now: float) -> None:
        for board in self._connected():
            # A press on an earlier board can drop this one -- a flash that
            # finds it unplugged -- so check again rather than trust the list.
            if board.device is None:
                continue
            device = board.device
            try:
                keys = device.read_keys()
            except DeviceError as exc:
                self._drop_board(board, now, str(exc))
                continue
            for slot, down in keys:
                if board.device is not device:
                    break  # dropped by an earlier key in this same read
                try:
                    self.handle_key(board, slot, down, now)
                except DeviceError as exc:
                    # A Keybow told to type, unplugged under the telling.
                    self._drop_board(board, now, str(exc))

    # -- rendering -------------------------------------------------------

    def render(self, now: float) -> Frame:
        self._quietly(lambda: self.microphone.tick(now))
        agent_panes = self.state.agent_panes()
        live = self.state.live_pane_ids()
        for pane_id, pane in agent_panes.items():
            self.settler.observe(pane_id, pane.state, now)
        self.settler.retain(live)
        self.settler.tick(now)
        # Which key each agent is and what colour it wears, settled on the same
        # clock as what each key shows: the order is Herdr's list order, so one
        # poll that omits an agent would otherwise renumber every key below it
        # and renumber them back half a second later.
        self.order.observe(agent_panes.values(), now)
        self.order.tick(now)
        focused = self._focused_pane()
        # Read from `.git/config`, never `git` itself: this runs on every pass
        # of the loop, and a subprocess here would sit between every status
        # poll and the LEDs. Measured at 0.055ms against 14.2ms.
        # The forge comes out of the same read, so it costs nothing more.
        page = remote_module.page_from_config(focused.cwd if focused else None)
        return reducer.render(
            agent_panes,
            self.order.settled(),
            self.settler,
            connected=self.stream is not None,
            git_page=page is not None,
            git_looking=self._git_lookup is not None,
            forge=remote_module.forge(page),
            mic=self.microphone.state,
        )

    def _next_plan(self) -> None:
        """Show the next plan on the strip. Its poller asks at once if its reading is due."""
        plans = list(self.usage)
        if self.shown_plan in plans:
            self.shown_plan = plans[(plans.index(self.shown_plan) + 1) % len(plans)]
            log.info("strip shows %s usage", self.shown_plan)

    def _shows_usage(self, device: Device) -> bool:
        return self.shown_plan is not None and hasattr(device, "show_usage")

    def _poll_usage(self, now: float) -> None:
        """Keep the shown plan's usage fresh, but only while a board has somewhere to show it.

        Every poller is ticked, so an answer that was on its way when its plan
        stopped being shown is still collected.
        """
        wanted = any(self._shows_usage(board.device) for board in self._connected())
        for name, poller in self.usage.items():
            poller.tick(now, wanted=wanted and name == self.shown_plan)

    def _push(self, frame: Frame, now: float) -> None:
        for board in self._connected():
            due = now - board.last_push_at >= HEARTBEAT_SECONDS
            try:
                if self._shows_usage(board.device):
                    shown = self.usage[self.shown_plan]
                    board.device.show_usage(self.shown_plan, shown.reading, stale=shown.stale(now))
                if frame != board.last_frame or due:
                    board.device.send_frame(frame)
                    board.last_frame = frame
                    board.last_push_at = now
                # Boards the host draws move only when redrawn: a blink is
                # this, every pass, not a new frame.
                board.device.animate(now)
            except DeviceError as exc:
                self._drop_board(board, now, str(exc))

    # -- loop ------------------------------------------------------------

    def _timeout(self, now: float) -> float:
        candidates = [IDLE_TIMEOUT]
        for board in self.boards:
            if board.device is None:
                candidates.append(board.backoff.wait_for(now))
                continue
            candidates.append(max(0.0, board.last_push_at + HEARTBEAT_SECONDS - now))
            change = board.device.next_change(now)
            if change is not None:
                candidates.append(change)
        for settle in (self.settler.next_deadline(now), self.order.next_deadline(now)):
            if settle is not None:
                candidates.append(settle)
        if self.stream is None:
            candidates.append(self._herdr_backoff.wait_for(now))
        else:
            candidates.append(max(0.0, self._next_status_poll - now))
            candidates.append(max(0.0, self._next_reconcile - now))
            if self._backlog_settling:
                candidates.append(max(0.0, self._last_event_at + BACKLOG_QUIET_SECONDS - now))
                candidates.append(max(0.0, self._backlog_deadline - now))
        if self._git_lookup is not None:
            candidates.append(LOOKUP_POLL_SECONDS)
        latch = self.microphone.next_change(now)
        if latch is not None:
            candidates.append(latch)
        return max(0.01, min(candidates))

    def run_forever(self) -> None:
        log.info("herdrkeys starting; socket=%s", self.socket_path)
        remove_legacy_slot_map()
        while True:
            now = self.clock()

            if self.stream is None and self._herdr_backoff.ready(now):
                self._connect_herdr(now)
            for board in self.boards:
                if board.device is None and board.backoff.ready(now):
                    self._connect_board(board, now)
            if self.stream is not None and now >= self._next_status_poll:
                self._poll_status(now)
            if self.stream is not None and now >= self._next_reconcile:
                try:
                    self._reconcile(now)
                except (OSError, herdr.HerdrError) as exc:
                    self._drop_herdr(now, str(exc))

            self._collect_git_lookup()
            self._poll_usage(now)

            # Render before sleeping, never after: rendering is what starts a
            # state settling, so doing it on the far side of the select would
            # add a whole select's worth of delay to everything the poll
            # learned. It is also what puts the settle deadline into _timeout.
            self._push(self.render(now), now)

            selector = selectors.DefaultSelector()
            # Registering a descriptor that has gone stale -- the keypad
            # unplugged, or re-enumerated by a deploy -- raises EINVAL from
            # kqueue rather than failing later at read time. Uncaught, that
            # killed a daemon that is supposed to outlive both its connections.
            if self.stream is not None:
                try:
                    selector.register(self.stream.fileno(), selectors.EVENT_READ, "herdr")
                except (OSError, ValueError) as exc:
                    self._drop_herdr(now, str(exc))
            for board in self._connected():
                try:
                    selector.register(board.device.fileno(), selectors.EVENT_READ, board.name)
                except (OSError, ValueError) as exc:
                    self._drop_board(board, now, str(exc))
            try:
                ready = selector.select(self._timeout(now))
            finally:
                selector.close()

            now = self.clock()
            woken = {key.data for key, _ in ready}
            if "herdr" in woken:
                self._pump_herdr(now)
            elif self._backlog_done(now):
                self._settle_backlog(now)
            # Read the keypad every pass, not only when the selector named it.
            # A daemon that had outlived a week of unplugs was found still
            # writing frames -- so the LEDs looked perfect -- while kqueue had
            # quietly stopped reporting its descriptor readable. Every press
            # went unread, and because writing still worked, nothing in the log
            # said so. Reads never block and the loop already wakes for the
            # status poll, so asking unprompted costs one syscall and turns the
            # worst case from "presses stop forever" into "a press arrives a
            # poll late".
            self._pump_boards(now)
