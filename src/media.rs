use crate::{core::Picture, desktop};
use image::{
    DynamicImage, ImageDecoder, ImageFormat, ImageReader, RgbaImage, imageops::FilterType,
};
use resvg::{tiny_skia, usvg};
use sha2::{Digest, Sha256};
use std::{
    collections::HashSet,
    env, fs,
    io::{BufWriter, Cursor, Read, Write},
    path::{Path, PathBuf},
    sync::Mutex,
    time::Duration,
};
use url::Url;

const MAX_BYTES: u64 = 32 << 20;
const MAX_SVG: usize = 4 << 20;
const MAX_PIXELS: u64 = 40_000_000;
const EXTENSIONS: &[&str] = &["png", "jpg", "jpeg", "gif", "webp", "bmp", "svg"];
// Serialize full-sized pixel buffers, including resizing and encoding.
static DECODER: Mutex<()> = Mutex::new(());

fn err(e: impl std::fmt::Display) -> String {
    e.to_string()
}

fn remote(source: &str) -> bool {
    source.starts_with("https://") || source.starts_with("http://")
}

fn read_limited(reader: impl Read) -> Result<Vec<u8>, String> {
    let mut bytes = Vec::new();
    reader
        .take(MAX_BYTES + 1)
        .read_to_end(&mut bytes)
        .map_err(err)?;
    if bytes.len() as u64 > MAX_BYTES {
        return Err("Максимум 32 МиБ".into());
    }
    Ok(bytes)
}

fn read(pic: &Picture) -> Result<Vec<u8>, String> {
    if remote(&pic.source) {
        let mut response = ureq::get(&pic.source)
            .config()
            .timeout_global(Some(Duration::from_secs(25)))
            .build()
            .call()
            .map_err(|_| format!("Не удалось загрузить {}", pic.name))?;
        if response.status() != 200 {
            return Err(format!("Ошибка HTTP {}", response.status()));
        }
        read_limited(response.body_mut().as_reader())
    } else {
        let file = fs::File::open(&pic.source).map_err(|e| format!("{} · {e}", pic.name))?;
        if !file.metadata().map_err(err)?.is_file() {
            return Err("Ожидается обычный файл".into());
        }
        read_limited(file)
    }
}

fn svg(data: &[u8], width: u32, height: u32) -> Result<DynamicImage, String> {
    if data.len() > MAX_SVG {
        return Err("Максимум 4 МиБ для SVG".into());
    }
    // Never let an imported SVG access local files or expand embedded images.
    let mut options = usvg::Options::default();
    options.image_href_resolver.resolve_string = Box::new(|_, _| None);
    options.image_href_resolver.resolve_data = Box::new(|_, _, _| None);
    let text = std::str::from_utf8(data).map_err(|_| "Неподдерживаемый формат")?;
    let tree = usvg::Tree::from_str(text, &options).map_err(err)?;
    let size = tree.size();
    let scale = (width as f32 / size.width()).min(height as f32 / size.height());
    let w = ((size.width() * scale).round() as u32).max(1);
    let h = ((size.height() * scale).round() as u32).max(1);
    let mut pixels = tiny_skia::Pixmap::new(w, h).ok_or("Недопустимый размер SVG")?;
    resvg::render(
        &tree,
        tiny_skia::Transform::from_scale(scale, scale),
        &mut pixels.as_mut(),
    );
    // tiny-skia stores premultiplied RGBA, image and the UI expect straight alpha.
    for p in pixels.data_mut().as_chunks_mut::<4>().0 {
        let a = p[3];
        if a != 0 && a != 255 {
            for c in &mut p[..3] {
                *c = ((u16::from(*c) * 255 + u16::from(a) / 2) / u16::from(a)) as u8;
            }
        }
    }
    RgbaImage::from_raw(w, h, pixels.take())
        .map(DynamicImage::ImageRgba8)
        .ok_or_else(|| "Ошибка SVG".into())
}

fn decode(data: &[u8], bounds: Option<(u32, u32)>) -> Result<DynamicImage, String> {
    let reader = ImageReader::new(Cursor::new(data))
        .with_guessed_format()
        .map_err(err)?;
    if reader.format().is_none() {
        let (w, h) = bounds.unwrap_or((3840, 3840));
        return svg(data, w, h);
    }
    let mut decoder = reader.into_decoder().map_err(err)?;
    let (w, h) = decoder.dimensions();
    if w == 0 || h == 0 || u64::from(w) * u64::from(h) > MAX_PIXELS {
        return Err("Максимум 40 Мп".into());
    }
    let orientation = decoder.orientation().map_err(err)?;
    let mut img = DynamicImage::from_decoder(decoder).map_err(err)?;
    img.apply_orientation(orientation);
    if let Some((width, height)) = bounds
        && (img.width() > width || img.height() > height)
    {
        return Ok(img.resize(width, height, FilterType::Triangle));
    }
    Ok(img)
}

pub fn preview(pic: &Picture, width: u32, height: u32) -> Result<RgbaImage, String> {
    let bounds = (width.clamp(1, 6144), height.clamp(1, 6144));
    let bytes = read(pic)?;
    let _guard = DECODER.lock().unwrap_or_else(|e| e.into_inner());
    Ok(decode(&bytes, Some(bounds))?.into_rgba8())
}

// Crop before reducing resolution. A portrait fitted into a landscape box
// would otherwise be enlarged again by the GPU and look soft on HiDPI.
pub fn thumbnail(pic: &Picture, width: u32, height: u32) -> Result<RgbaImage, String> {
    let bytes = read(pic)?;
    let _guard = DECODER.lock().unwrap_or_else(|e| e.into_inner());
    let img = if image::guess_format(&bytes).is_err() {
        let edge = width.max(height).saturating_mul(2).min(2048);
        svg(&bytes, edge, edge)?
    } else {
        decode(&bytes, None)?
    };
    let ratio = width as f64 / height as f64;
    let w = img
        .width()
        .min((img.height() as f64 * ratio).round().max(1.) as u32);
    let h = img
        .height()
        .min((img.width() as f64 / ratio).round().max(1.) as u32);
    let crop = img.crop_imm((img.width() - w) / 2, (img.height() - h) / 2, w, h);
    Ok(if w > width || h > height {
        crop.resize_exact(width, height, FilterType::Triangle)
    } else {
        crop
    }
    .into_rgba8())
}

fn picture(source: String) -> Result<Picture, String> {
    let name = if remote(&source) {
        let url = Url::parse(&source).map_err(err)?;
        let host = url.host_str().ok_or("Нужна прямая HTTP(S)-ссылка")?;
        url.path()
            .rsplit('/')
            .next()
            .filter(|s| !s.is_empty())
            .unwrap_or(host)
            .to_owned()
    } else {
        Path::new(&source)
            .file_name()
            .ok_or("Пустое имя файла")?
            .to_string_lossy()
            .into_owned()
    };
    let id = format!("{:x}", Sha256::digest(source.as_bytes()));
    Ok(Picture { id, name, source })
}

fn collect(path: &Path, sources: &mut Vec<String>) -> Result<(), String> {
    if path.is_dir() {
        let mut entries = fs::read_dir(path)
            .map_err(err)?
            .collect::<Result<Vec<_>, _>>()
            .map_err(err)?;
        entries.sort_by_key(|e| e.file_name());
        for entry in entries {
            if !entry.file_type().map_err(err)?.is_symlink() {
                collect(&entry.path(), sources)?;
            }
        }
    } else if path.is_file()
        && path
            .extension()
            .and_then(|s| s.to_str())
            .is_some_and(|ext| EXTENSIONS.iter().any(|e| e.eq_ignore_ascii_case(ext)))
    {
        sources.push(path.to_str().ok_or("Путь не в UTF-8")?.to_owned());
    }
    Ok(())
}

pub fn import(sources: Vec<String>) -> Result<Vec<Picture>, String> {
    let mut paths = Vec::new();
    let mut error = None;
    for source in sources {
        if remote(&source) {
            paths.push(source);
        } else if source.contains("://") {
            error = Some("Нужна прямая HTTP(S)-ссылка".to_owned());
        } else if let Err(e) = collect(&std::path::absolute(source).map_err(err)?, &mut paths) {
            error = Some(e);
        }
    }
    let mut seen = HashSet::new();
    let mut pictures = Vec::new();
    for path in paths {
        if !seen.insert(path.clone()) {
            continue;
        }
        match picture(path).and_then(|p| {
            let bytes = read(&p)?;
            let _guard = DECODER.lock().unwrap_or_else(|e| e.into_inner());
            // Validate the contents without spending time resizing raster files.
            let bounds = if image::guess_format(&bytes).is_err() {
                Some((256, 256))
            } else {
                None
            };
            decode(&bytes, bounds)?;
            Ok(p)
        }) {
            Ok(pic) => pictures.push(pic),
            Err(e) => error = Some(e),
        }
    }
    if pictures.is_empty() {
        return Err(error.unwrap_or_else(|| "Подходящих изображений не найдено".into()));
    }
    Ok(pictures)
}

fn cache() -> Result<PathBuf, String> {
    #[cfg(windows)]
    let base = env::var_os("LOCALAPPDATA").map(PathBuf::from);
    #[cfg(not(windows))]
    let base = env::var_os("XDG_CACHE_HOME")
        .map(PathBuf::from)
        .filter(|p| p.is_absolute())
        .or_else(|| env::var_os("HOME").map(|dir| PathBuf::from(dir).join(".cache")));
    Ok(base
        .ok_or("Не удалось определить каталог кэша")?
        .join("WallLive"))
}

pub fn install(pic: &Picture) -> Result<(), String> {
    install_at(pic, &cache()?, desktop::wallpaper)
}

fn install_at(
    pic: &Picture,
    dir: &Path,
    wallpaper: impl FnOnce(&Path) -> Result<(), String>,
) -> Result<(), String> {
    // Desktop APIs require a path. Pass through originals whenever supported.
    let (ext, format) = if cfg!(windows) {
        ("bmp", ImageFormat::Bmp)
    } else {
        ("png", ImageFormat::Png)
    };
    let a = dir.join(format!("current-a.{ext}"));
    let b = dir.join(format!("current-b.{ext}"));
    let source = Path::new(&pic.source);
    let direct = if cfg!(windows) {
        &["bmp"][..]
    } else {
        &["png", "jpeg", "jpg"][..]
    };
    if !remote(&pic.source)
        && source
            .extension()
            .and_then(|s| s.to_str())
            .is_some_and(|s| direct.iter().any(|e| s.eq_ignore_ascii_case(e)))
    {
        if !source.is_file() {
            return Err(format!("Файл не найден · {}", pic.name));
        }
        wallpaper(source)?;
        for path in [a, b] {
            if path != source {
                let _ = fs::remove_file(path);
            }
        }
        return Ok(());
    }

    // Alternate names to invalidate shell caches. Keep the previous wallpaper
    // usable until the desktop confirms a successful switch.
    let (target, old) = if a.exists() { (b, a) } else { (a, b) };
    let bytes = read(pic)?;
    fs::create_dir_all(dir).map_err(err)?;
    let mut file = tempfile::NamedTempFile::new_in(dir).map_err(err)?;
    {
        let _guard = DECODER.lock().unwrap_or_else(|e| e.into_inner());
        let img = decode(&bytes, None)?;
        let mut writer = BufWriter::new(file.as_file_mut());
        img.write_to(&mut writer, format).map_err(err)?;
        writer.flush().map_err(err)?;
    }
    drop(file.persist(&target).map_err(err)?);
    if let Err(e) = wallpaper(&target) {
        let _ = fs::remove_file(target);
        return Err(e);
    }
    let _ = fs::remove_file(old);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use image::Rgba;

    #[test]
    fn import_keeps_references_and_rereads_originals() {
        let dir = tempfile::tempdir().unwrap();
        let folder = dir.path().join("В отпуске");
        fs::create_dir(&folder).unwrap();
        let path = folder.join("Море.PNG");
        let save = |r| {
            RgbaImage::from_pixel(120, 80, Rgba([r, 0, 0, 255]))
                .save(&path)
                .unwrap()
        };
        save(255);
        fs::write(folder.join("broken.jpg"), b"bad").unwrap();
        let refs = import(vec![
            dir.path().to_str().unwrap().into(),
            path.to_str().unwrap().into(),
        ])
        .unwrap();
        assert_eq!(refs.len(), 1);
        let pic = &refs[0];
        assert_eq!(pic.source, path.to_str().unwrap());
        assert_eq!(pic.name, "Море.PNG");
        assert_eq!(
            pic.id,
            format!("{:x}", Sha256::digest(pic.source.as_bytes()))
        );
        assert_eq!(preview(pic, 100, 40).unwrap().dimensions(), (60, 40));
        assert_eq!(thumbnail(pic, 100, 40).unwrap().dimensions(), (100, 40));
        save(120);
        assert_eq!(preview(pic, 240, 160).unwrap().get_pixel(0, 0)[0], 120);
        assert_eq!(fs::read_dir(&folder).unwrap().count(), 2);
        fs::remove_file(path).unwrap();
        assert!(preview(pic, 10, 10).is_err());
    }

    #[test]
    fn only_the_current_converted_wallpaper_needs_a_working_file() {
        let temp = tempfile::tempdir().unwrap();
        let cache_dir = temp.path().join("cache");
        let direct = if cfg!(windows) { "a.bmp" } else { "a.png" };
        let original = temp.path().join(direct);
        let converted = temp.path().join("b.gif");
        let img = RgbaImage::from_pixel(100, 50, Rgba([130, 120, 110, 255]));
        img.save(&original).unwrap();
        img.save(&converted).unwrap();
        let a = picture(original.to_str().unwrap().into()).unwrap();
        let b = picture(converted.to_str().unwrap().into()).unwrap();
        install_at(&a, &cache_dir, |path| {
            assert_eq!(path, original);
            Ok(())
        })
        .unwrap();
        assert!(!cache_dir.exists());
        let mut previous = PathBuf::new();
        install_at(&b, &cache_dir, |path| {
            previous = path.to_owned();
            assert_eq!(image::image_dimensions(path).unwrap(), (100, 50));
            Ok(())
        })
        .unwrap();
        assert!(install_at(&b, &cache_dir, |_| Err("desktop failed".into())).is_err());
        assert!(previous.is_file());
        assert_eq!(fs::read_dir(&cache_dir).unwrap().count(), 1);
        install_at(&b, &cache_dir, |path| {
            assert_ne!(path, previous);
            Ok(())
        })
        .unwrap();
        assert!(!previous.exists());
        assert_eq!(fs::read_dir(&cache_dir).unwrap().count(), 1);
        install_at(&a, &cache_dir, |_| Ok(())).unwrap();
        assert_eq!(fs::read_dir(&cache_dir).unwrap().count(), 0);
        assert!(original.is_file() && converted.is_file());
    }

    #[test]
    fn svg_uses_physical_target_and_straight_alpha() {
        let input = br#"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 9"><rect width="16" height="9" fill="red" opacity=".5"/></svg>"#;
        for scale in [1, 2, 3] {
            let img = decode(input, Some((320 * scale, 320 * scale)))
                .unwrap()
                .into_rgba8();
            assert_eq!(img.dimensions(), (320 * scale, 180 * scale));
            let rgba = img.get_pixel(10, 10);
            assert_eq!(rgba[0], 255);
            assert!(matches!(rgba[3], 127 | 128));
        }
    }

    #[test]
    fn rejects_invalid_and_oversized_inputs() {
        assert!(import(vec!["file:///etc/hosts".into()]).is_err());
        assert!(decode(b"not an image", None).is_err());
        assert!(decode(&vec![b' '; MAX_SVG + 1], None).is_err());
        assert!(read_limited(std::io::repeat(0)).is_err());
        // A tiny GIF header that declares an oversized canvas.
        let mut gif = b"GIF89a".to_vec();
        gif.extend_from_slice(&[0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0x2c]);
        assert!(decode(&gif, None).is_err());
    }

    #[test]
    fn urls_keep_query_but_hide_it_in_the_label() {
        let link = "https://example.org/a/sky.webp?size=1920";
        let pic = picture(link.to_string()).unwrap();
        assert_eq!(pic.name, "sky.webp");
        assert_eq!(pic.source, link);
        assert!(remote(&pic.source));
        assert!(picture("https://".into()).is_err());
    }
}
