use super::{MENU, icon};
use std::{
    env,
    ffi::{OsStr, OsString},
    io,
    os::windows::ffi::OsStrExt,
    path::Path,
    ptr::{null, null_mut},
    sync::{
        Mutex, OnceLock,
        mpsc::{self, Sender},
    },
    thread,
};
use windows_sys::{
    Win32::{
        Foundation::*,
        System::{LibraryLoader::GetModuleHandleW, Registry::*},
        UI::{Shell::*, WindowsAndMessaging::*},
    },
    core::w,
};

fn wide(value: &OsStr) -> Vec<u16> {
    value.encode_wide().chain([0]).collect()
}

pub fn wallpaper(path: &Path) -> Result<(), String> {
    let mut name = wide(path.as_os_str());
    // The string is writable, NUL-terminated and lives through this synchronous call.
    let ok = unsafe {
        SystemParametersInfoW(
            SPI_SETDESKWALLPAPER,
            0,
            name.as_mut_ptr().cast(),
            SPIF_UPDATEINIFILE | SPIF_SENDCHANGE,
        )
    };
    if ok == 0 {
        return Err(io::Error::last_os_error().to_string());
    }
    Ok(())
}

pub fn autostart(enabled: bool) -> Result<(), String> {
    let key = w!("Software\\Microsoft\\Windows\\CurrentVersion\\Run");
    let value = w!("WallLive");
    let status = if enabled {
        let mut command = OsString::from("\"");
        command.push(env::current_exe().map_err(|e| e.to_string())?);
        command.push("\" --background");
        let text = wide(&command);
        // Include the UTF-16 terminator in the registry value size.
        unsafe {
            RegSetKeyValueW(
                HKEY_CURRENT_USER,
                key,
                value,
                REG_SZ,
                text.as_ptr().cast(),
                (text.len() * 2) as u32,
            )
        }
    } else {
        unsafe { RegDeleteKeyValueW(HKEY_CURRENT_USER, key, value) }
    };
    if status == ERROR_SUCCESS || (!enabled && status == ERROR_FILE_NOT_FOUND) {
        Ok(())
    } else {
        Err(io::Error::from_raw_os_error(status as i32).to_string())
    }
}

const TRAY_EVENT: u32 = WM_APP + 1;
const RESTORE: u32 = WM_APP + 2;
const STOP: u32 = WM_APP + 3;
static TASKBAR_CREATED: OnceLock<u32> = OnceLock::new();
static WORKER: Mutex<Option<(usize, thread::JoinHandle<()>)>> = Mutex::new(None);

pub fn tray(tx: Sender<String>) -> Result<(), String> {
    let (ready, rx) = mpsc::channel();
    let worker = thread::Builder::new()
        .name("tray".into())
        .spawn(move || {
            if let Err(error) = message_loop(tx, &ready) {
                let _ = ready.send(Err(error));
            }
        })
        .map_err(|e| e.to_string())?;
    let hwnd = rx.recv().map_err(|e| e.to_string())??;
    *WORKER.lock().unwrap() = Some((hwnd, worker));
    Ok(())
}

pub fn shutdown_tray() {
    if let Some((hwnd, worker)) = WORKER.lock().unwrap().take() {
        // Only the owning thread destroys the window and its icon.
        if unsafe { PostMessageW(hwnd as HWND, STOP, 0, 0) } != 0 {
            let _ = worker.join();
        }
    }
}

unsafe extern "system" fn window_proc(hwnd: HWND, msg: u32, wp: WPARAM, lp: LPARAM) -> LRESULT {
    // Explorer broadcasts TaskbarCreated synchronously after a restart.
    if Some(&msg) == TASKBAR_CREATED.get() {
        unsafe {
            PostMessageW(hwnd, RESTORE, 0, 0);
        }
        return 0;
    }
    if msg == WM_CLOSE {
        unsafe {
            PostQuitMessage(0);
        }
        return 0;
    }
    unsafe { DefWindowProcW(hwnd, msg, wp, lp) }
}

fn message_loop(tx: Sender<String>, ready: &Sender<Result<usize, String>>) -> Result<(), String> {
    let class = w!("WallLiveTray");
    // All window handles belong to this thread and remain live through GetMessageW.
    unsafe {
        let instance = GetModuleHandleW(null());
        let registration = WNDCLASSW {
            hInstance: instance,
            lpfnWndProc: Some(window_proc),
            lpszClassName: class,
            ..Default::default()
        };
        if RegisterClassW(&registration) == 0 {
            return Err(io::Error::last_os_error().to_string());
        }
        let message = RegisterWindowMessageW(w!("TaskbarCreated"));
        if message != 0 {
            let _ = TASKBAR_CREATED.set(message);
        }
        let hwnd = CreateWindowExW(
            0,
            class,
            w!("WallLive"),
            0,
            0,
            0,
            0,
            0,
            null_mut(),
            null_mut(),
            instance,
            null(),
        );
        if hwnd.is_null() {
            return Err(io::Error::last_os_error().to_string());
        }
        let mut pixels = icon(32);
        for rgba in pixels.as_chunks_mut::<4>().0 {
            rgba.swap(0, 2);
        }
        let image = CreateIcon(
            instance,
            32,
            32,
            1,
            32,
            [0u8; 128].as_ptr(),
            pixels.as_ptr(),
        );
        let mut tip = [0; 128];
        for (c, unit) in tip.iter_mut().zip("WallLive".encode_utf16()) {
            *c = unit;
        }
        let data = NOTIFYICONDATAW {
            cbSize: size_of::<NOTIFYICONDATAW>() as u32,
            hWnd: hwnd,
            uID: 1,
            uFlags: NIF_ICON | NIF_MESSAGE | NIF_TIP,
            uCallbackMessage: TRAY_EVENT,
            hIcon: image,
            szTip: tip,
            ..Default::default()
        };
        if image.is_null() || Shell_NotifyIconW(NIM_ADD, &data) == 0 {
            let error = io::Error::last_os_error().to_string();
            DestroyIcon(image);
            DestroyWindow(hwnd);
            return Err(error);
        }
        let _ = ready.send(Ok(hwnd as usize));
        let mut event = MSG::default();
        while GetMessageW(&mut event, null_mut(), 0, 0) > 0 {
            match event.message {
                STOP => break,
                RESTORE => {
                    Shell_NotifyIconW(NIM_ADD, &data);
                }
                TRAY_EVENT => match event.lParam as u32 {
                    WM_LBUTTONUP => {
                        let _ = tx.send("show".into());
                    }
                    WM_RBUTTONUP => popup(hwnd, &tx),
                    _ => {}
                },
                _ => {
                    TranslateMessage(&event);
                    DispatchMessageW(&event);
                }
            }
        }
        Shell_NotifyIconW(NIM_DELETE, &data);
        DestroyIcon(image);
        DestroyWindow(hwnd);
    }
    Ok(())
}

unsafe fn popup(hwnd: HWND, tx: &Sender<String>) {
    // TrackPopupMenu owns no handles and returns the selected command, or zero on cancel.
    unsafe {
        let menu = CreatePopupMenu();
        if menu.is_null() {
            return;
        }
        for (index, (_, label)) in MENU.iter().enumerate() {
            AppendMenuW(menu, MF_STRING, index + 1, wide(OsStr::new(label)).as_ptr());
        }
        let mut pos = POINT::default();
        GetCursorPos(&mut pos);
        SetForegroundWindow(hwnd);
        let id = TrackPopupMenu(
            menu,
            TPM_RETURNCMD | TPM_RIGHTBUTTON,
            pos.x,
            pos.y,
            0,
            hwnd,
            null(),
        );
        PostMessageW(hwnd, WM_NULL, 0, 0);
        DestroyMenu(menu);
        if id > 0
            && let Some((command, _)) = MENU.get(id as usize - 1)
        {
            let _ = tx.send((*command).into());
        }
    }
}
