//! Spike: can Rust talk to the Keybow 2040 the way the daemon does?
//!
//! Finds the board's data port by USB ID (the higher of its two CDC
//! interfaces; the console is the lower), handshakes, sends a frame that lights
//! every kind of key, flashes one, then prints presses. The protocol is
//! src/herdrkeys/device.py's: newline-delimited JSON at 115200 baud.
//!
//! It never sends `hold` or `return`, which make the board type on this machine.
//!
//!   cargo run --release --bin keybow -- [seconds to listen, default 30]

use std::io::{Read, Write};
use std::time::{Duration, Instant};

use serde_json::{json, Value};
use serialport::{SerialPort, SerialPortType, TTYPort, UsbPortInfo};

const KEYBOW_VID: u16 = 0x16D0;
const KEYBOW_PID: u16 = 0x08C6;
const PROTOCOL: u64 = 3; // protocol 3 (go-port firmware) changes only `hold`

// Slots 0-11 are agents, 12 the microphone, 13 return, 14 git, 15 function.
// Idle, working, blocked, done, unknown, then a focused idle; mic closed,
// return, git with a page, function connected.
const FRAME: &str = "iwbduI------merf";

type Result<T> = std::result::Result<T, Box<dyn std::error::Error>>;

fn find_data_port() -> Result<String> {
    let mut ports: Vec<(String, u8)> = serialport::available_ports()?
        .into_iter()
        .filter_map(|p| match p.port_type {
            SerialPortType::UsbPort(UsbPortInfo { vid, pid, interface, .. }) if vid == KEYBOW_VID && pid == KEYBOW_PID => {
                Some((p.port_name, interface.unwrap_or(0)))
            }
            _ => None,
        })
        // macOS lists each port twice, as /dev/tty.* and /dev/cu.*; the daemon uses cu.
        .filter(|(name, _)| !name.starts_with("/dev/tty."))
        .collect();
    ports.sort_by_key(|(name, iface)| (*iface, name.clone()));
    for (name, iface) in &ports {
        println!("  keybow port {name} (interface {iface})");
    }
    match ports.len() {
        0 => Err("no Keybow 2040 found".into()),
        1 => Err("only one Keybow port: boot.py has not enabled the data channel".into()),
        _ => Ok(ports.last().unwrap().0.clone()),
    }
}

fn send(port: &mut TTYPort, message: Value) -> Result<()> {
    let mut line = message.to_string();
    println!("  -> {line}");
    line.push('\n');
    port.write_all(line.as_bytes())?;
    Ok(())
}

fn main() -> Result<()> {
    let listen = Duration::from_secs(std::env::args().nth(1).map(|a| a.parse()).transpose()?.unwrap_or(30));

    let path = find_data_port()?;
    // TTYPort: macOS and Linux. Windows would use COMPort; the rest is the same.
    let mut port = TTYPort::open(&serialport::new(&path, 115_200).timeout(Duration::from_millis(100)))?;
    // serialport takes the port exclusively by default on Unix; the daemon doesn't.
    port.set_exclusive(false)?;
    port.clear(serialport::ClearBuffer::Input)?;
    let mut reader = Lines::default();

    // Handshake: the same check the daemon makes before it trusts a port.
    let started = Instant::now();
    send(&mut port, json!({"v": PROTOCOL, "t": "hello"}))?;
    let hello = loop {
        if started.elapsed() > Duration::from_secs(3) {
            return Err("no hello from the keypad: is device/code.py deployed?".into());
        }
        if let Some(m) = reader.next(&mut port)? {
            if m["t"] == "hello" {
                break m;
            }
        }
    };
    println!("  <- {hello}  ({:?})", started.elapsed());
    if hello["proto"].as_u64() != Some(PROTOCOL) {
        return Err(format!("firmware speaks protocol {}, expected {PROTOCOL}", hello["proto"]).into());
    }

    send(&mut port, json!({"v": PROTOCOL, "t": "frame", "k": FRAME}))?;
    std::thread::sleep(Duration::from_millis(500));
    // The firmware flashes only the function key (no slot) and the git key
    // (slot 14); anything else is ignored. The flash is a grey (FN_FLASH) for
    // 0.35 s, so alternate the two every few seconds.
    let mut flashes = 0u32;

    println!("press keys for {}s...", listen.as_secs());
    // The firmware drops a frame older than HOST_TIMEOUT (6 s) and blinks the
    // function key for "no host", so resend it as the daemon's heartbeat does.
    let deadline = Instant::now() + listen;
    let mut last_frame = Instant::now();
    let mut last_flash: Option<Instant> = None;
    while Instant::now() < deadline {
        if last_frame.elapsed() > Duration::from_secs(2) {
            port.write_all(format!("{}\n", json!({"v": PROTOCOL, "t": "frame", "k": FRAME})).as_bytes())?;
            last_frame = Instant::now();
        }
        if last_flash.map_or(true, |t| t.elapsed() > Duration::from_secs(3)) {
            let flash = if flashes % 2 == 0 {
                json!({"v": PROTOCOL, "t": "flash"})
            } else {
                json!({"v": PROTOCOL, "t": "flash", "k": 14})
            };
            send(&mut port, flash)?;
            flashes += 1;
            last_flash = Some(Instant::now());
        }
        if let Some(m) = reader.next(&mut port)? {
            match m["t"].as_str() {
                Some("key") => println!("  key {:>2} down", m["k"]),
                Some("up") => println!("  key {:>2} up", m["k"]),
                _ => println!("  <- {m}"),
            }
        }
    }
    println!("done");
    Ok(())
}

/// Splits what the port sends into JSON lines, keeping a partial line across reads.
#[derive(Default)]
struct Lines {
    buffer: Vec<u8>,
}

impl Lines {
    /// The next message, or None if a whole line hasn't arrived within the
    /// port's timeout. Lines that aren't JSON (debug prints) are skipped.
    fn next(&mut self, port: &mut TTYPort) -> Result<Option<Value>> {
        loop {
            if let Some(end) = self.buffer.iter().position(|&b| b == b'\n') {
                let line: Vec<u8> = self.buffer.drain(..=end).collect();
                match serde_json::from_slice(&line) {
                    Ok(v) => return Ok(Some(v)),
                    Err(_) => continue,
                }
            }
            let mut chunk = [0u8; 512];
            match port.read(&mut chunk) {
                Ok(0) => return Ok(None),
                Ok(n) => self.buffer.extend_from_slice(&chunk[..n]),
                Err(e) if e.kind() == std::io::ErrorKind::TimedOut => return Ok(None),
                Err(e) => return Err(e.into()),
            }
        }
    }
}
