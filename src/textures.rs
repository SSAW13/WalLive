use crate::{core::Picture, media};
use eframe::egui::*;
use std::{collections::VecDeque, sync::mpsc, thread};

#[derive(PartialEq)]
struct Key(String, u32, u32, bool);
type Loaded = (Key, Result<image::RgbaImage, String>);
#[derive(Default)]
pub struct Textures {
    // One decode at a time. Reconsider visible items after each result so
    // scrolling through a large album never queues the whole library.
    pending: Option<mpsc::Receiver<Loaded>>,
    cache: VecDeque<(Key, Result<TextureHandle, String>)>,
}
fn pixels(size: Vec2, scale: f32) -> (u32, u32) {
    let axis = |v: f32| {
        ((v * scale).ceil() as u32)
            .next_multiple_of(32)
            .clamp(32, 4096)
    };
    (axis(size.x), axis(size.y))
}
impl Textures {
    pub fn poll(&mut self, ctx: &Context) {
        let Some(rx) = &self.pending else { return };
        let result = rx.try_recv();
        if matches!(result, Err(mpsc::TryRecvError::Empty)) {
            return;
        }
        self.pending = None;
        if let Ok((key, data)) = result {
            let texture = data.map(|img| {
                ctx.load_texture(
                    "photo",
                    ColorImage::from_rgba_unmultiplied(
                        [img.width() as usize, img.height() as usize],
                        img.as_raw(),
                    ),
                    TextureOptions::LINEAR,
                )
            });
            if !key.3 {
                self.cache.retain(|(k, _)| k.3);
            }
            self.cache.push_front((key, texture));
            self.cache.truncate(80);
        }
    }

    pub fn paint(&mut self, ui: &Ui, pic: &Picture, rect: Rect, thumb: bool) {
        if !ui.is_rect_visible(rect) {
            return;
        }
        let (w, h) = pixels(rect.size(), ui.ctx().pixels_per_point());
        let key = Key(pic.id.clone(), w, h, thumb);
        let painter = ui.painter();
        painter.rect_filled(rect, 10, ui.visuals().extreme_bg_color);
        if let Some(i) = self.cache.iter().position(|(k, _)| k == &key) {
            let item = self.cache.remove(i).unwrap();
            match &item.1 {
                Ok(tex) => {
                    let size = tex.size_vec2();
                    let ratios = rect.size() / size;
                    let fit = if thumb {
                        ratios.max_elem()
                    } else {
                        ratios.min_elem()
                    };
                    let target = Rect::from_center_size(rect.center(), size * fit);
                    let uv = Rect::from_center_size(pos2(0.5, 0.5), rect.size() / target.size());
                    if thumb {
                        Image::new(tex).uv(uv).corner_radius(10).paint_at(ui, rect);
                    } else {
                        Image::new(tex).corner_radius(10).paint_at(ui, target);
                    }
                }
                Err(error) => {
                    painter.text(
                        rect.center(),
                        Align2::CENTER_CENTER,
                        if thumb {
                            "Недоступно"
                        } else {
                            "Не удалось открыть изображение"
                        },
                        FontId::proportional(14.),
                        ui.visuals().error_fg_color,
                    );
                    ui.interact(
                        rect,
                        ui.id().with(("error", pic.id.as_str())),
                        Sense::hover(),
                    )
                    .on_hover_text(error);
                }
            }
            self.cache.push_front(item);
        } else if self.pending.is_none() {
            let (tx, rx) = mpsc::channel();
            self.pending = Some(rx);
            let pic = pic.clone();
            let ctx = ui.ctx().clone();
            thread::spawn(move || {
                let result = if thumb {
                    media::thumbnail(&pic, w, h)
                } else {
                    media::preview(&pic, w, h)
                };
                let _ = tx.send((key, result));
                ctx.request_repaint();
            });
        }
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn previews_cover_physical_pixels() {
        for scale in [1., 1.25, 1.5, 1.75, 2.] {
            let (w, h) = pixels(vec2(831., 451.), scale);
            assert!(w as f32 >= 831. * scale && h as f32 >= 451. * scale);
        }
    }
}
