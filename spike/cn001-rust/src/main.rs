//! Spike: can Rust drive the Soomfon CN001 on every OS herdrkeys wants?
//!
//! Finds the board's vendor HID interface with hidapi, draws one key with a
//! pure-Rust JPEG encoder, then prints key presses for a while. The protocol
//! is the one src/herdrkeys/cn001.py speaks: 1024-byte output reports that
//! start `CRT\0\0` + a command, 512-byte input reports that start
//! `ACK\0\0OK\0\0`, then the key and whether it went down.
//!
//! It sends no wake or clear, so it can run beside the herdrkeys daemon
//! without blanking what the daemon drew.
//!
//!   cargo run --release -- [hardware key, 1-15, default 2] [seconds to listen, default 15]

use std::time::{Duration, Instant};

use hidapi::{HidApi, HidDevice};
use jpeg_encoder::{ColorType, Encoder};

const VENDOR_ID: u16 = 0x1500;
const PRODUCT_ID: u16 = 0x3003;
const USAGE_PAGE: u16 = 0xFFA0; // the vendor interface, never the boot keyboard
const REPORT_SIZE: usize = 1024;
const INPUT_SIZE: usize = 512;
const KEY_PIXELS: u16 = 96;

type Result<T> = std::result::Result<T, Box<dyn std::error::Error>>;

fn command(name: &[u8], args: &[u8]) -> Vec<u8> {
    let mut r = b"CRT\0\0".to_vec();
    r.extend_from_slice(name);
    r.extend_from_slice(args);
    r.resize(REPORT_SIZE, 0);
    r
}

/// hidapi wants the report ID first; this board uses none, so it is 0.
fn write(dev: &HidDevice, report: &[u8]) -> Result<()> {
    let mut buf = Vec::with_capacity(report.len() + 1);
    buf.push(0);
    buf.extend_from_slice(report);
    dev.write(&buf)?;
    Ok(())
}

/// A test card that shows orientation at a glance: red grows left to right,
/// blue top to bottom, a white block marks the top-left corner, and a white
/// diagonal runs from there to the bottom-right.
fn test_card() -> Vec<u8> {
    let n = KEY_PIXELS as usize;
    let mut rgb = Vec::with_capacity(n * n * 3);
    for y in 0..n {
        for x in 0..n {
            let corner = x < 20 && y < 20;
            let diagonal = x.abs_diff(y) < 3;
            if corner || diagonal {
                rgb.extend_from_slice(&[255, 255, 255]);
            } else {
                rgb.extend_from_slice(&[(x * 255 / n) as u8, 40, (y * 255 / n) as u8]);
            }
        }
    }
    rgb
}

/// The panel turns every image 90 degrees clockwise, so draw it a quarter
/// anticlockwise first: what should show at (x, y) goes to (y, n-1-x).
/// The same turn as `_turned` in src/herdrkeys/cn001.py.
fn turned(shown: &[u8]) -> Vec<u8> {
    let n = KEY_PIXELS as usize;
    let mut out = vec![0u8; n * n * 3];
    for y in 0..n {
        for x in 0..n {
            let from = (y * n + x) * 3;
            let to = ((n - 1 - x) * n + y) * 3;
            out[to..to + 3].copy_from_slice(&shown[from..from + 3]);
        }
    }
    out
}

fn encode(rgb: &[u8]) -> Result<Vec<u8>> {
    let mut jpeg = Vec::new();
    Encoder::new(&mut jpeg, 90).encode(rgb, KEY_PIXELS, KEY_PIXELS, ColorType::Rgb)?;
    Ok(jpeg)
}

fn draw(dev: &HidDevice, key: u8, jpeg: &[u8]) -> Result<()> {
    let size = (jpeg.len() as u32).to_be_bytes();
    write(dev, &command(b"BAT", &[size[0], size[1], size[2], size[3], key]))?;
    for chunk in jpeg.chunks(REPORT_SIZE) {
        let mut r = chunk.to_vec();
        r.resize(REPORT_SIZE, 0);
        write(dev, &r)?;
    }
    write(dev, &command(b"STP", &[]))
}

fn main() -> Result<()> {
    let mut args = std::env::args().skip(1);
    let key: u8 = args.next().map(|a| a.parse()).transpose()?.unwrap_or(2);
    let listen = Duration::from_secs(args.next().map(|a| a.parse()).transpose()?.unwrap_or(15));
    if !(1..=15).contains(&key) {
        return Err("key must be 1-15".into());
    }

    let mut api = HidApi::new()?;
    // Shared, not seized: the herdrkeys daemon may have the board open too.
    #[cfg(target_os = "macos")]
    api.set_open_exclusive(false);
    api.refresh_devices()?;

    let info = api
        .device_list()
        .find(|d| d.vendor_id() == VENDOR_ID && d.product_id() == PRODUCT_ID && d.usage_page() == USAGE_PAGE)
        .ok_or("no CN001 vendor interface found")?;
    println!(
        "found {} at {:?} (usage page {:#06x}, interface {})",
        info.product_string().unwrap_or("?"),
        info.path(),
        info.usage_page(),
        info.interface_number()
    );
    let dev = info.open_device(&api)?;

    let started = Instant::now();
    let jpeg = encode(&turned(&test_card()))?;
    let encoded = started.elapsed();
    draw(&dev, key, &jpeg)?;
    println!(
        "drew key {key}: {} byte JPEG, encoded in {encoded:?}, sent in {:?}",
        jpeg.len(),
        started.elapsed() - encoded
    );

    println!("press keys for {}s...", listen.as_secs());
    let deadline = Instant::now() + listen;
    let mut buf = [0u8; INPUT_SIZE + 1];
    while Instant::now() < deadline {
        let n = dev.read_timeout(&mut buf, 200)?;
        if n == 0 {
            continue;
        }
        // Some platforms hand back the report ID first; skip it if so.
        let report = if buf[0] == 0 { &buf[1..n] } else { &buf[..n] };
        if report.starts_with(b"ACK\0\0OK\0\0") && report.len() >= 11 && report[9] != 0 {
            let state = if report[10] == 1 { "down" } else { "up" };
            println!("  key {:>2} {state}", report[9]);
        }
    }
    println!("done");
    Ok(())
}
