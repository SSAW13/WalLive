#![cfg_attr(windows, windows_subsystem = "windows")]

mod core;
mod desktop;
mod media;
mod textures;
mod ui;

use core::{Command, State};
use std::{
    env, fs,
    io::{self, BufRead, Write},
    path::PathBuf,
    process::{Child, Stdio},
    sync::mpsc,
    thread,
    time::{Duration, Instant},
};

fn directory() -> Result<PathBuf, String> {
    #[cfg(windows)]
    let root = env::var_os("APPDATA").map(PathBuf::from);
    #[cfg(not(windows))]
    let root = env::var_os("XDG_CONFIG_HOME")
        .map(PathBuf::from)
        .filter(|p| p.is_absolute())
        .or_else(|| env::var_os("HOME").map(|h| PathBuf::from(h).join(".config")));
    let dir = root.ok_or("Каталог настроек не найден")?.join("WallLive");
    fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    Ok(dir)
}

// Only the scheduler owns the state file. Closing the child releases its
// graphics context, decoded images and allocator arenas, including on Windows.
fn open_window(tx: mpsc::Sender<String>) -> io::Result<Child> {
    let mut child = std::process::Command::new(env::current_exe()?)
        .arg("--window")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .spawn()?;
    let output = child.stdout.take().unwrap();
    thread::spawn(move || {
        for line in io::BufReader::new(output).lines().map_while(Result::ok) {
            if tx.send(line).is_err() {
                break;
            }
        }
    });
    Ok(child)
}

fn run(dir: PathBuf) -> Result<(), String> {
    let hidden = env::args_os().any(|a| a == "--background");
    let show = dir.join("show");
    let lock = fs::File::options()
        .create(true)
        .truncate(false)
        .read(true)
        .write(true)
        .open(dir.join("instance.lock"))
        .map_err(|e| e.to_string())?;
    match lock.try_lock() {
        Ok(()) => {}
        Err(fs::TryLockError::WouldBlock) => {
            if !hidden {
                fs::write(show, []).map_err(|e| e.to_string())?;
            }
            return Ok(());
        }
        Err(e) => return Err(e.to_string()),
    }
    let mut state = State::load(&dir)?;
    let (tx, rx) = mpsc::channel();
    if let Err(e) = desktop::tray(tx.clone()) {
        eprintln!("Трей: {e}")
    }
    if !hidden {
        tx.send("show".into()).unwrap()
    }
    let mut window: Option<Child> = None;
    let mut next = Instant::now();
    let mut startup = true;
    loop {
        let mut publish = false;
        if Instant::now() >= next {
            next = Instant::now() + Duration::from_secs(1);
            if show.exists() && fs::remove_file(&show).is_ok() {
                let _ = tx.send("show".into());
            }
            if window
                .as_mut()
                .is_some_and(|c| matches!(c.try_wait(), Ok(Some(_))))
            {
                window = None;
            }
            if state.tick(startup) {
                if let Err(e) = state.save(&dir) {
                    state.message = e;
                }
                publish = true;
            }
            startup = false;
        }
        let mut focus = false;
        if !publish
            && let Ok(event) = rx.recv_timeout(next.saturating_duration_since(Instant::now()))
        {
            let cmd = match event.as_str() {
                "quit" => break,
                "show" => {
                    if let Some(c) = &mut window
                        && matches!(c.try_wait(), Ok(Some(_)))
                    {
                        window = None
                    }
                    if window.is_none() {
                        window = Some(open_window(tx.clone()).map_err(|e| e.to_string())?)
                    }
                    focus = true;
                    None
                }
                "next" => Some(Command::Next),
                "previous" => Some(Command::Previous),
                "pause" => Some(Command::Pause),
                line => serde_json::from_str(line).ok(),
            };
            if let Some(cmd) = cmd {
                if let Err(e) = state.execute(cmd).and_then(|_| state.save(&dir)) {
                    state.message = e;
                }
                publish = true;
            }
        }
        if (publish || focus)
            && let Some(input) = window.as_mut().and_then(|c| c.stdin.as_mut())
        {
            let _ = writeln!(
                input,
                "{}",
                serde_json::to_string(&(&state, focus)).unwrap()
            );
        }
    }
    desktop::shutdown_tray();
    if let Some(mut c) = window {
        drop(c.stdin.take());
        let _ = c.wait();
    }
    Ok(())
}

fn main() {
    let result = if env::args_os().any(|a| a == "--window") {
        ui::run()
    } else {
        directory().and_then(run)
    };
    if let Err(error) = result {
        eprintln!("{error}");
        if let Ok(dir) = directory()
            && let Ok(mut log) = fs::OpenOptions::new()
                .create(true)
                .append(true)
                .open(dir.join("walllive.log"))
        {
            let _ = writeln!(log, "{} {error}", chrono::Local::now());
        }
        std::process::exit(1)
    }
}
