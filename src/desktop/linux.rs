use super::{MENU, icon};
use ksni::blocking::TrayMethods;
use std::{
    env, fs, io,
    path::{Path, PathBuf},
    process::Command,
    sync::{OnceLock, mpsc::Sender},
};

struct Tray(Sender<String>);
static TRAY: OnceLock<ksni::blocking::Handle<Tray>> = OnceLock::new();

impl ksni::Tray for Tray {
    fn id(&self) -> String {
        "walllive".into()
    }
    fn title(&self) -> String {
        "WallLive".into()
    }
    fn activate(&mut self, _: i32, _: i32) {
        let _ = self.0.send("show".into());
    }
    fn icon_pixmap(&self) -> Vec<ksni::Icon> {
        [16, 22, 24, 32, 48, 64]
            .into_iter()
            .map(|size| {
                let mut data = icon(size);
                for rgba in data.as_chunks_mut::<4>().0 {
                    rgba.rotate_right(1);
                }
                ksni::Icon {
                    width: size as i32,
                    height: size as i32,
                    data,
                }
            })
            .collect()
    }
    fn menu(&self) -> Vec<ksni::MenuItem<Self>> {
        MENU.into_iter()
            .map(|(command, label)| {
                ksni::menu::StandardItem {
                    label: label.to_owned(),
                    activate: Box::new(move |this: &mut Self| {
                        let _ = this.0.send(command.into());
                    }),
                    ..Default::default()
                }
                .into()
            })
            .collect()
    }
}

pub fn tray(tx: Sender<String>) -> Result<(), String> {
    // At login the watcher (e.g. GNOME's AppIndicator extension) may start after us.
    let handle = Tray(tx)
        .assume_sni_available(true)
        .spawn()
        .map_err(|e| e.to_string())?;
    TRAY.set(handle).map_err(|_| "Трей уже запущен".into())
}

pub fn shutdown_tray() {
    if let Some(handle) = TRAY.get() {
        handle.shutdown().wait();
    }
}

pub fn autostart(enabled: bool) -> Result<(), String> {
    let root = env::var_os("XDG_CONFIG_HOME")
        .map(PathBuf::from)
        .filter(|p| p.is_absolute())
        .or_else(|| env::var_os("HOME").map(|p| PathBuf::from(p).join(".config")))
        .ok_or("Не указан каталог настроек")?;
    let exe = env::current_exe().map_err(|e| e.to_string())?;
    write_autostart(&root, &exe, enabled).map_err(|e| e.to_string())
}

fn write_autostart(root: &Path, exe: &Path, enabled: bool) -> io::Result<()> {
    let dir = root.join("autostart");
    let file = dir.join("walllive.desktop");
    if !enabled {
        return match fs::remove_file(file) {
            Err(e) if e.kind() == io::ErrorKind::NotFound => Ok(()),
            result => result,
        };
    }
    let exe = exe
        .to_str()
        .filter(|s| !s.contains(['\n', '\r']))
        .ok_or_else(|| {
            io::Error::new(
                io::ErrorKind::InvalidInput,
                "Некорректный путь к приложению",
            )
        })?;
    // Exec is first unescaped as a desktop entry string, then parsed as a quoted argument.
    let mut escaped = String::new();
    for c in exe.chars() {
        if matches!(c, '\\' | '"' | '$' | '`') {
            escaped.push('\\');
        }
        escaped.push(c);
    }
    let escaped = escaped.replace('\\', "\\\\").replace('%', "%%");
    fs::create_dir_all(dir)?;
    fs::write(
        file,
        format!(
            "[Desktop Entry]\nType=Application\nName=WallLive\nExec=\"{escaped}\" --background\n"
        ),
    )
}

fn run(program: &str, args: &[&str]) -> Result<String, String> {
    let output = Command::new("timeout")
        .args(["-k", "1s", "8s", program])
        .args(args)
        .output()
        .map_err(|e| format!("timeout: {e}"))?;
    if !output.status.success() {
        return Err(format!(
            "{program} ({}): {}",
            output.status,
            String::from_utf8_lossy(&output.stderr).trim()
        ));
    }
    Ok(String::from_utf8_lossy(&output.stdout).into_owned())
}

pub fn wallpaper(path: &Path) -> Result<(), String> {
    let desktop = env::var("XDG_CURRENT_DESKTOP")
        .unwrap_or_default()
        .to_ascii_lowercase();
    install(&desktop, path, run)
}

fn install(
    desktop: &str,
    path: &Path,
    mut run: impl FnMut(&str, &[&str]) -> Result<String, String>,
) -> Result<(), String> {
    let uri = url::Url::from_file_path(path).map_err(|_| "Нужен абсолютный путь к обоям")?;
    if desktop.contains("kde") || desktop.contains("plasma") {
        let quoted = serde_json::to_string(uri.as_str()).map_err(|e| e.to_string())?;
        let script = format!(
            r#"desktops().forEach(function(d){{d.wallpaperPlugin="org.kde.image";d.currentConfigGroup=["Wallpaper","org.kde.image","General"];d.writeConfig("Image",{quoted});}});"#
        );
        run(
            "gdbus",
            &[
                "call",
                "--session",
                "--dest",
                "org.kde.plasmashell",
                "--object-path",
                "/PlasmaShell",
                "--method",
                "org.kde.PlasmaShell.evaluateScript",
                &script,
            ],
        )?;
    } else if desktop.contains("gnome") || desktop.contains("cinnamon") {
        let schema = if desktop.contains("cinnamon") {
            "org.cinnamon.desktop.background"
        } else {
            "org.gnome.desktop.background"
        };
        let keys = run("gsettings", &["list-keys", schema])?;
        run("gsettings", &["set", schema, "picture-uri", uri.as_str()])?;
        if keys.lines().any(|key| key == "picture-uri-dark") {
            run(
                "gsettings",
                &["set", schema, "picture-uri-dark", uri.as_str()],
            )?;
        }
    } else if desktop.contains("xfce") {
        let file = path.to_str().ok_or("Путь к обоям должен быть в UTF-8")?;
        let keys = run("xfconf-query", &["-c", "xfce4-desktop", "-l"])?;
        let mut found = false;
        for key in keys.lines().filter(|k| k.ends_with("/last-image")) {
            run(
                "xfconf-query",
                &["-c", "xfce4-desktop", "-p", key, "-s", file],
            )?;
            found = true;
        }
        if !found {
            return Err("Не найдены настройки фона Xfce".into());
        }
    } else {
        return Err(format!(
            "Неизвестный рабочий стол ({desktop}). Нужен GNOME, Cinnamon, Plasma или Xfce"
        ));
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use ksni::Tray as _;

    #[test]
    fn tray_commands_and_hidpi_icons() {
        let (tx, rx) = std::sync::mpsc::channel();
        let mut tray = Tray(tx);
        tray.activate(0, 0);
        for item in tray.menu() {
            if let ksni::MenuItem::Standard(entry) = item {
                (entry.activate)(&mut tray);
            }
        }
        assert_eq!(
            rx.try_iter().collect::<Vec<_>>(),
            ["show", "show", "previous", "next", "pause", "quit"]
        );
        let icons = tray.icon_pixmap();
        assert!(icons.iter().any(|i| i.width == 64));
        for icon in icons {
            assert_eq!(icon.data.len(), (icon.width * icon.height * 4) as usize);
            assert_eq!(icon.data[0], 0);
            assert!(icon.data.as_chunks::<4>().0.contains(&[255, 161, 233, 190]));
        }
    }

    #[test]
    fn autostart_escapes_exec_and_can_be_disabled_twice() {
        let dir = tempfile::tempdir().unwrap();
        let exe = Path::new("/home/test/a path/50% $test/walllive");
        write_autostart(dir.path(), exe, true).unwrap();
        let file = dir.path().join("autostart/walllive.desktop");
        let text = fs::read_to_string(&file).unwrap();
        assert!(text.contains(r#"Exec="/home/test/a path/50%% \\$test/walllive" --background"#));
        write_autostart(dir.path(), exe, false).unwrap();
        write_autostart(dir.path(), exe, false).unwrap();
        assert!(!file.exists());
    }

    #[test]
    fn gnome_sets_both_themes_with_escaped_original_path() {
        let mut keys = vec![];
        install(
            "ubuntu:gnome",
            Path::new("/tmp/ф #?.jpg"),
            |program, args| {
                assert_eq!(program, "gsettings");
                if args[0] == "list-keys" {
                    return Ok("picture-uri\npicture-uri-dark\n".into());
                }
                assert_eq!(args[1], "org.gnome.desktop.background");
                assert_eq!(args[3], "file:///tmp/%D1%84%20%23%3F.jpg");
                keys.push(args[2].to_string());
                Ok(String::new())
            },
        )
        .unwrap();
        assert_eq!(keys, ["picture-uri", "picture-uri-dark"]);
    }

    #[test]
    fn xfce_sets_each_monitor_and_propagates_errors() {
        let path = Path::new("/tmp/a b.jpg");
        let mut calls = vec![];
        let result = install("xfce", path, |_, args| {
            if args[2] == "-l" {
                return Ok("/a/last-image\n/a/other\n/b/last-image\n".into());
            }
            calls.push(args[3].to_owned());
            assert_eq!(args[5], "/tmp/a b.jpg");
            if calls.len() == 2 {
                return Err("failed".into());
            }
            Ok(String::new())
        });
        assert_eq!(calls, ["/a/last-image", "/b/last-image"]);
        assert_eq!(result.unwrap_err(), "failed");
    }
}
