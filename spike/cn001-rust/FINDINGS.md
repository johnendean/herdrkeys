# Spike: can Rust drive the CN001 and the Keybow?

## Soomfon CN001 (`cargo run --release`)

Yes. Run 2026-12-24 on macOS with Rust 1.101, hidapi 2.6.7
(`macos-shared-device`) and jpeg-encoder 0.7.1, while the herdrkeys daemon
also had the board open.

| Check | Result |
|---|---|
| Find the vendor interface (usage page 0xFFA0) | found it, not the boot keyboard |
| Open beside the daemon | works: `set_open_exclusive(false)` |
| Encode a 96x96 key | 3.5 KB JPEG in 0.1–0.4 ms |
| Draw it (BAT + 4 chunks + STP) | 2.3 ms, no errors |
| Orientation | right once turned a quarter anticlockwise, as `_turned` in cn001.py does |
| Read presses | every press arrives as down then up, with the numbers cn001.py uses; the daemon also gets them |
| Binary | 700 KB release build, no runtime |

About 140 lines of Rust. hidapi uses each OS's own HID stack (IOKit,
hidraw, hid.dll), so the same code should build for Linux and Windows. Only
macOS was run.

## Keybow 2040 (`cargo run --release --bin keybow`)

Yes. serialport 4.10.1 and serde_json, with the daemon stopped (serial
input goes to whichever process reads first, so the two cannot share it).

| Check | Result |
|---|---|
| Find the data port by USB ID | interface 3, not the console on 1 |
| Handshake | hello answered in 3–6 ms; protocol 3, herdrkeys-device/0.10.0 |
| Frame | every state showed the right colour, confirmed by eye |
| Presses | 26 events from 13 keys, each down then up; overlapping presses kept their order |
| Flash | works on the function key (no slot) and the git key (slot 14) |

Two firmware rules any port must keep, both learnt the hard way here:

- A frame older than `HOST_TIMEOUT` (6 s) is dropped and the function key
  blinks for "no host", so the host must resend frames as a heartbeat.
- Only the function and git keys flash. A flash for any other slot is ignored.

The board runs the go-port branch's protocol 3 firmware. At the time,
`main`'s Python daemon spoke 2 and refused it, leaking the port on every
retry (`SerialDevice.__init__` did not close it when the handshake failed).
Moot since the Go port merged (PR #33): `main` speaks 3 and the Python
daemon is gone.

Not covered: the herdr-core socket / Windows named pipe.
