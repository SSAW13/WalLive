//! Desktop integration for the background process. No windowing toolkit is initialized here.
#[cfg(target_os = "linux")]
mod linux;
#[cfg(target_os = "linux")]
pub use linux::*;
#[cfg(windows)]
mod windows;
#[cfg(windows)]
pub use windows::*;

const MENU: [(&str, &str); 5] = [
    ("show", "Открыть WallLive"),
    ("previous", "Предыдущие обои"),
    ("next", "Следующие обои"),
    ("pause", "Пауза / Продолжить"),
    ("quit", "Выйти из WallLive"),
];

/// Render the embedded vector mark at the exact requested pixel size.
pub fn icon(size: u32) -> Vec<u8> {
    use resvg::{tiny_skia, usvg};
    let tree = usvg::Tree::from_data(
        include_bytes!("../packaging/walllive.svg"),
        &usvg::Options::default(),
    )
    .expect("invalid bundled icon");
    let mut buffer = tiny_skia::Pixmap::new(size, size).expect("invalid icon size");
    let scale = size as f32 / tree.size().width();
    resvg::render(
        &tree,
        tiny_skia::Transform::from_scale(scale, scale),
        &mut buffer.as_mut(),
    );
    buffer
        .pixels()
        .iter()
        .flat_map(|pixel| {
            let c = pixel.demultiply();
            [c.red(), c.green(), c.blue(), c.alpha()]
        })
        .collect()
}
