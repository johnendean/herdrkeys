# Spike: can Rust drive the CN001?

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

Not covered: the Keybow's serial port (the `serialport` crate) and the
herdr-core socket / Windows named pipe.
