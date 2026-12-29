use crate::{
    core::{Command, Picture, Slot, State},
    desktop, media,
    textures::Textures,
};
use eframe::egui::*;
use std::{
    collections::HashMap,
    io::{self, BufRead, Write},
    sync::mpsc,
    thread,
    time::Duration,
};

pub fn run() -> Result<(), String> {
    // Wait for the first snapshot before creating a Wayland surface. Once
    // created, the window must keep dispatching events even if the parent stalls.
    let mut line = String::new();
    io::stdin()
        .read_line(&mut line)
        .map_err(|e| e.to_string())?;
    let (initial, _): (State, bool) = serde_json::from_str(&line).map_err(|e| e.to_string())?;
    let (commands, outgoing) = mpsc::channel();
    let writer = thread::spawn(move || write_commands(outgoing, io::stdout().lock()));
    let options = eframe::NativeOptions {
        viewport: ViewportBuilder::default()
            .with_inner_size([1160., 780.])
            .with_min_inner_size([420., 420.])
            .with_app_id("walllive")
            .with_icon(IconData {
                rgba: desktop::icon(128),
                width: 128,
                height: 128,
            }),
        ..Default::default()
    };
    let result = eframe::run_native(
        "WallLive",
        options,
        Box::new(move |cc| {
            let ctx = cc.egui_ctx.clone();
            let (tx, rx) = mpsc::channel();
            thread::spawn(move || {
                for line in io::stdin().lock().lines().map_while(Result::ok) {
                    if let Ok(data) = serde_json::from_str::<(State, bool)>(&line) {
                        if tx.send(data).is_err() {
                            return;
                        }
                        ctx.request_repaint();
                    }
                }
                ctx.send_viewport_cmd(ViewportCommand::Close);
            });
            style(&cc.egui_ctx);
            Ok(Box::new(App::new(initial, rx, commands)))
        }),
    )
    .map_err(|e| e.to_string());
    // Drain queued changes on hide, after the native event loop has exited.
    writer
        .join()
        .map_err(|_| "Ошибка отправки команд")?
        .map_err(|e| e.to_string())?;
    result
}

// The scheduler may still be applying a remote wallpaper. A large import can
// fill the pipe, so serialization and all writes (including quit) share one FIFO.
struct Commands(mpsc::Sender<Option<Command>>);
impl Commands {
    fn send(&self, command: Command) {
        let _ = self.0.send(Some(command));
    }
    fn quit(&self) {
        let _ = self.0.send(None);
    }
}
fn write_commands(input: mpsc::Receiver<Option<Command>>, mut out: impl Write) -> io::Result<()> {
    for command in input {
        match command {
            Some(cmd) => writeln!(out, "{}", serde_json::to_string(&cmd)?)?,
            None => writeln!(out, "quit")?,
        }
        out.flush()?;
    }
    Ok(())
}

fn style(ctx: &Context) {
    for theme in [Theme::Light, Theme::Dark] {
        let dark = theme == Theme::Dark;
        let mut s = Style::default();
        for t in [TextStyle::Button, TextStyle::Body] {
            s.text_styles.insert(t, FontId::proportional(15.));
        }
        s.spacing.item_spacing = vec2(8., 9.);
        s.spacing.button_padding = vec2(12., 7.);
        s.spacing.interact_size = vec2(36., 36.);
        s.spacing.icon_width = 18.;
        s.visuals = if dark {
            Visuals::dark()
        } else {
            Visuals::light()
        };
        let v = &mut s.visuals;
        v.panel_fill = if dark {
            Color32::from_rgb(16, 23, 30)
        } else {
            Color32::from_rgb(241, 245, 248)
        };
        v.window_fill = if dark {
            Color32::from_rgb(27, 37, 47)
        } else {
            Color32::WHITE
        };
        v.extreme_bg_color = if dark {
            Color32::from_rgb(12, 18, 24)
        } else {
            Color32::from_rgb(229, 236, 241)
        };
        v.widgets.inactive.weak_bg_fill = if dark {
            Color32::from_rgb(42, 56, 69)
        } else {
            Color32::from_rgb(226, 235, 241)
        };
        v.widgets.hovered.weak_bg_fill = if dark {
            Color32::from_rgb(55, 78, 87)
        } else {
            Color32::from_rgb(205, 228, 228)
        };
        v.widgets.inactive.fg_stroke.color = if dark {
            Color32::from_rgb(228, 237, 243)
        } else {
            Color32::from_rgb(30, 49, 61)
        };
        v.widgets.noninteractive.fg_stroke.color = v.widgets.inactive.fg_stroke.color;
        for w in [
            &mut v.widgets.inactive,
            &mut v.widgets.hovered,
            &mut v.widgets.active,
        ] {
            w.corner_radius = 8.into();
        }
        v.widgets.inactive.bg_stroke =
            Stroke::new(1_f32, Color32::from_rgba_unmultiplied(107, 136, 148, 105));
        v.selection.bg_fill = Color32::from_rgb(27, 117, 102);
        v.selection.stroke = Stroke::new(1_f32, Color32::WHITE);
        ctx.set_style_of(theme, s);
    }
}
fn accent(ui: &Ui) -> Color32 {
    if ui.visuals().dark_mode {
        Color32::from_rgb(111, 225, 192)
    } else {
        Color32::from_rgb(13, 114, 97)
    }
}
fn primary(ui: &mut Ui, label: &str, width: f32) -> Response {
    let ink = if ui.visuals().dark_mode {
        Color32::from_rgb(8, 45, 43)
    } else {
        Color32::WHITE
    };
    ui.add_sized(
        [width, 40.],
        Button::new(RichText::new(label).strong().color(ink)).fill(accent(ui)),
    )
}
fn card(ui: &Ui) -> Frame {
    Frame::new()
        .fill(ui.visuals().window_fill)
        .inner_margin(16)
        .corner_radius(16)
}
fn short(s: &str, n: usize) -> String {
    if s.chars().count() > n {
        format!("{}…", s.chars().take(n - 1).collect::<String>())
    } else {
        s.into()
    }
}
fn heading(ui: &mut Ui, text: &str) {
    ui.label(RichText::new(text).size(20.).strong());
}

enum Dialog {
    Link,
    Create,
    Delete,
}
type Import = mpsc::Receiver<Result<Vec<Picture>, String>>;
struct App {
    commands: Commands,
    state: State,
    rx: mpsc::Receiver<(State, bool)>,
    textures: Textures,
    view: String,
    mode: String,
    minutes: i32,
    auto: bool,
    drafts: HashMap<String, Vec<Slot>>,
    preview: String,
    dialog: Option<Dialog>,
    entry: String,
    duplicate: bool,
    created: Option<String>,
    importing: Option<(String, Import)>,
    logo: Option<TextureHandle>,
}

impl App {
    fn new(
        state: State,
        rx: mpsc::Receiver<(State, bool)>,
        commands: mpsc::Sender<Option<Command>>,
    ) -> Self {
        Self {
            commands: Commands(commands),
            view: state.collection.clone(),
            mode: state.mode.clone(),
            minutes: state.minutes,
            auto: state.auto,
            preview: state.current.clone(),
            state,
            rx,
            textures: Textures::default(),
            drafts: HashMap::new(),
            dialog: None,
            entry: String::new(),
            duplicate: false,
            created: None,
            importing: None,
            logo: None,
        }
    }
    fn receive(&mut self, ctx: &Context) {
        self.textures.poll(ctx);
        while let Ok((state, focus)) = self.rx.try_recv() {
            if focus {
                ctx.send_viewport_cmd(ViewportCommand::Minimized(false));
                ctx.send_viewport_cmd(ViewportCommand::Focus);
            }
            if self.state.current != state.current {
                self.preview = state.current.clone();
            }
            if let Some(name) = self.created.take()
                && state.others.contains_key(&name)
            {
                self.view = name;
            }
            if self.view != state.collection && !state.others.contains_key(&self.view) {
                self.drafts.remove(&self.view);
                self.view = state.collection.clone();
            }
            self.state = state;
        }
        self.poll_import();
        let files = ctx.input(|i| {
            i.raw
                .dropped_files
                .iter()
                .filter_map(|f| f.path.as_ref().map(|p| p.to_string_lossy().into_owned()))
                .collect::<Vec<_>>()
        });
        if !files.is_empty() {
            self.import(ctx, Some(files), false);
        }
    }
    fn poll_import(&mut self) {
        let Some((collection, rx)) = &self.importing else {
            return;
        };
        match rx.try_recv() {
            Err(mpsc::TryRecvError::Empty) => return,
            Err(mpsc::TryRecvError::Disconnected) => {
                self.state.message = "Импорт прерван. Попробуйте ещё раз".into();
            }
            Ok(Err(error)) => self.state.message = error,
            Ok(Ok(pictures)) if !pictures.is_empty() => {
                if self.state.collection == *collection
                    || self.state.others.contains_key(collection)
                {
                    if self.view == *collection {
                        self.textures = Textures::default();
                    }
                    self.commands.send(Command::Import {
                        collection: collection.clone(),
                        pictures,
                    });
                } else {
                    self.state.message = "Коллекция для импорта больше не существует".into();
                }
            }
            Ok(Ok(_)) => {} // Native picker cancelled.
        }
        self.importing = None;
    }

    fn import(&mut self, ctx: &Context, files: Option<Vec<String>>, folder: bool) {
        if self.importing.is_some() || self.dialog.is_some() {
            return;
        }
        let (tx, rx) = mpsc::channel();
        self.importing = Some((self.view.clone(), rx));
        let ctx = ctx.clone();
        if let Err(error) = thread::Builder::new()
            .name("walllive-import".into())
            .spawn(move || {
                let paths = files.unwrap_or_else(|| {
                    let picker = rfd::FileDialog::new();
                    let paths = if folder {
                        picker.pick_folder().map(|p| vec![p])
                    } else {
                        picker
                            .add_filter(
                                "Изображения",
                                &["jpg", "jpeg", "png", "bmp", "webp", "gif", "svg"],
                            )
                            .pick_files()
                    };
                    paths
                        .unwrap_or_default()
                        .into_iter()
                        .map(|p| p.to_string_lossy().into_owned())
                        .collect()
                });
                let result = if paths.is_empty() {
                    Ok(vec![])
                } else {
                    media::import(paths)
                };
                let _ = tx.send(result);
                ctx.request_repaint();
            })
        {
            self.importing = None;
            self.state.message = error.to_string();
        }
    }
    fn header(&mut self, ui: &mut Ui) {
        ui.horizontal_wrapped(|ui| {
            let logo = self.logo.get_or_insert_with(|| {
                ui.ctx().load_texture(
                    "logo",
                    ColorImage::from_rgba_unmultiplied([128, 128], &desktop::icon(128)),
                    TextureOptions::LINEAR,
                )
            });
            ui.image((logo.id(), vec2(38., 38.)));
            if ui.available_size_before_wrap().x > 420. {
                ui.label(RichText::new("WallLive").size(23.).strong());
            }
            if ui.available_size_before_wrap().x > 560. {
                ui.add_space(12.);
                ui.label(
                    RichText::new(chrono::Local::now().format("%H:%M").to_string())
                        .color(accent(ui))
                        .strong(),
                );
                ui.weak("Местное время");
            }
            if ui.available_size_before_wrap().x > 320. {
                ui.add_space(ui.available_size_before_wrap().x - 315.);
            }
            let mut theme = self.state.theme.clone();
            let themes = [
                ("system", "Системная"),
                ("light", "Светлая"),
                ("dark", "Тёмная"),
            ];
            ComboBox::from_id_salt("theme")
                .width(122.)
                .selected_text(themes.iter().find(|t| t.0 == theme).unwrap_or(&themes[0]).1)
                .show_ui(ui, |ui| {
                    for (id, label) in themes {
                        ui.selectable_value(&mut theme, id.into(), label);
                    }
                });
            if theme != self.state.theme {
                self.commands.send(Command::Theme(theme));
            }
            if ui.button("Скрыть").clicked() {
                ui.ctx().send_viewport_cmd(ViewportCommand::Close)
            }
            if ui.button("Выйти").clicked() {
                self.commands.quit();
            }
        });
    }
    fn settings(&mut self, ui: &mut Ui) {
        card(ui).show(ui, |ui| {
            ui.set_width(ui.available_width());
            heading(ui, "Смена обоев");
            ui.add_space(2.);
            ui.weak("Режим");
            let modes = [
                ("off", "Вручную"),
                ("timer", "По таймеру"),
                ("clock", "По расписанию"),
            ];
            let before = self.mode.clone();
            ComboBox::from_id_salt("mode")
                .width(ui.available_width())
                .selected_text(
                    modes
                        .iter()
                        .find(|t| t.0 == self.mode)
                        .unwrap_or(&modes[0])
                        .1,
                )
                .show_ui(ui, |ui| {
                    for (id, label) in modes {
                        ui.selectable_value(&mut self.mode, id.into(), label);
                    }
                });
            if self.mode != before
                && let Some(view) = self.state.by_mode.get(&self.mode)
            {
                self.view = view.clone();
            }
            ui.weak("Коллекция");
            ui.horizontal(|ui| {
                ComboBox::from_id_salt("album")
                    .width(ui.available_width() - 88.)
                    .truncate()
                    .selected_text(&self.view)
                    .show_ui(ui, |ui| {
                        for name in self.state.names() {
                            ui.selectable_value(&mut self.view, name.clone(), name);
                        }
                    });
                if ui.button("+").on_hover_text("Новая коллекция").clicked() {
                    self.entry.clear();
                    self.duplicate = false;
                    self.dialog = Some(Dialog::Create);
                }
                if ui
                    .add_enabled(
                        self.view != self.state.collection && self.importing.is_none(),
                        Button::new("×"),
                    )
                    .on_hover_text("Удалить коллекцию")
                    .clicked()
                {
                    self.dialog = Some(Dialog::Delete);
                }
            });
            let slots = self
                .drafts
                .entry(self.view.clone())
                .or_insert_with(|| self.state.slots(&self.view).to_vec());
            let pics = self.state.pictures(&self.view);
            match self.mode.as_str() {
                "timer" => {
                    ui.horizontal(|ui| {
                        ui.label("Каждые");
                        ui.add(
                            DragValue::new(&mut self.minutes)
                                .range(1..=10080)
                                .suffix(" мин"),
                        );
                    });
                }
                "clock" => {
                    ui.horizontal(|ui| {
                        ui.weak(format!("Ежедневно  ·  {} / 10", slots.len()));
                        if ui
                            .add_enabled(
                                slots.len() < 10 && !pics.is_empty(),
                                Button::new("+ Время"),
                            )
                            .clicked()
                        {
                            let time = (0..24)
                                .map(|h| format!("{h:02}:00"))
                                .find(|t| !slots.iter().any(|s| &s.time == t))
                                .unwrap();
                            slots.push(Slot {
                                time,
                                id: pics[0].id.clone(),
                            });
                        }
                    });
                    let mut remove = None;
                    for (i, s) in slots.iter_mut().enumerate() {
                        ui.push_id(i, |ui| {
                            ui.horizontal(|ui| {
                                let input = ui.add_sized(
                                    [64., 36.],
                                    TextEdit::singleline(&mut s.time)
                                        .char_limit(5)
                                        .vertical_align(Align::Center),
                                );
                                if input.changed()
                                    && s.time.len() == 4
                                    && s.time.bytes().all(|b| b.is_ascii_digit())
                                {
                                    s.time.insert(2, ':');
                                }
                                let label = pics
                                    .iter()
                                    .find(|p| p.id == s.id)
                                    .map_or("Выбрать", |p| &p.name);
                                ComboBox::from_id_salt("slot")
                                    .width(ui.available_width() - 44.)
                                    .truncate()
                                    .selected_text(label)
                                    .show_ui(ui, |ui| {
                                        for p in pics {
                                            ui.selectable_value(
                                                &mut s.id,
                                                p.id.clone(),
                                                short(&p.name, 20),
                                            )
                                            .on_hover_text(&p.name);
                                        }
                                    });
                                if ui.button("×").on_hover_text("Убрать время").clicked()
                                {
                                    remove = Some(i);
                                }
                            })
                        });
                    }
                    if let Some(i) = remove {
                        slots.remove(i);
                    }
                }
                _ => {
                    ui.weak("Выберите изображение в галерее и нажмите «Установить».");
                }
            }
            ui.add_space(6.);
            ui.separator();
            ui.checkbox(&mut self.auto, "Запускать при входе в систему");
            if primary(ui, "Сохранить настройки", ui.available_width()).clicked()
            {
                self.commands.send(Command::Settings {
                    collection: self.view.clone(),
                    mode: self.mode.clone(),
                    minutes: self.minutes,
                    slots: slots.clone(),
                    auto: self.auto,
                });
            }
        });
    }
    fn preview(&mut self, ui: &mut Ui, height: f32) {
        let pics = self.state.pictures(&self.view);
        let selected = pics
            .iter()
            .find(|p| p.id == self.preview)
            .or_else(|| pics.first());
        let (rect, _) = ui.allocate_exact_size(vec2(ui.available_width(), height), Sense::hover());
        if let Some(pic) = selected {
            self.textures.paint(ui, pic, rect, false);
            let compact = ui.available_width() < 458.;
            if compact {
                ui.add(Label::new(RichText::new(&pic.name).strong()).truncate())
                    .on_hover_text(&pic.source);
            }
            ui.horizontal_wrapped(|ui| {
                if !compact {
                    ui.add_sized(
                        [(ui.available_width() - 350.).max(95.), 38.],
                        Label::new(RichText::new(&pic.name).strong()).truncate(),
                    )
                    .on_hover_text(&pic.source);
                }
                if pic.id == self.state.current {
                    ui.colored_label(accent(ui), "Установлено");
                } else if primary(ui, "Установить", 112.).clicked() {
                    self.commands.send(Command::Apply {
                        collection: self.view.clone(),
                        id: pic.id.clone(),
                    });
                }
                if arrow(ui, -1.).on_hover_text("Предыдущие обои").clicked() {
                    self.commands.send(Command::Previous)
                }
                if ui
                    .add_enabled(
                        self.state.mode != "off",
                        Button::new(if self.state.paused {
                            "Продолжить"
                        } else {
                            "Пауза"
                        }),
                    )
                    .clicked()
                {
                    self.commands.send(Command::Pause)
                }
                if arrow(ui, 1.).on_hover_text("Следующие обои").clicked() {
                    self.commands.send(Command::Next)
                }
            });
        } else {
            landscape(ui, rect);
            ui.horizontal_wrapped(|ui| {
                ui.strong("Добавьте первые обои");
                ui.weak("Перетащите фото или папку в окно");
            });
        }
    }
    fn gallery(&mut self, ui: &mut Ui) {
        ui.horizontal_wrapped(|ui| {
            heading(ui, "Галерея");
            ui.weak(self.state.pictures(&self.view).len().to_string());
            if ui.available_size_before_wrap().x > 286. {
                ui.add_space(ui.available_size_before_wrap().x - 278.);
            }
            ui.add_enabled_ui(self.importing.is_none(), |ui| {
                ui.horizontal_wrapped(|ui| {
                    if ui.button("+ Файлы").clicked() {
                        self.import(ui.ctx(), None, false)
                    }
                    if ui.button("Папка").clicked() {
                        self.import(ui.ctx(), None, true)
                    }
                    if ui.button("Ссылка").clicked() {
                        self.entry.clear();
                        self.dialog = Some(Dialog::Link);
                    }
                })
            });
        });
        let pics = self.state.pictures(&self.view);
        let active_preview = pics
            .iter()
            .find(|pic| pic.id == self.preview)
            .or_else(|| pics.first());
        let cols = ((ui.available_width() + 8.) / 168.).floor().max(1.) as usize;
        let w = (ui.available_width() + 8.) / cols as f32 - 8.;
        let h = w * 0.56;
        ScrollArea::vertical()
            .id_salt(("photos", &self.view))
            .max_height((ui.ctx().content_rect().height() * 0.43).max(h + 54.))
            .auto_shrink([false, true])
            .show_rows(ui, h + 45., pics.len().div_ceil(cols), |ui, range| {
                for row in pics.chunks(cols).skip(range.start).take(range.len()) {
                    ui.horizontal_top(|ui| {
                        for p in row {
                            ui.push_id(&p.id, |ui| {
                                ui.allocate_ui_with_layout(
                                    vec2(w, h + 45.),
                                    Layout::top_down(Align::Min),
                                    |ui| {
                                        let (r, response) = ui.allocate_exact_size(
                                            vec2(w, h),
                                            Sense::click_and_drag(),
                                        );
                                        self.textures.paint(ui, p, r, true);
                                        if response.clicked() {
                                            self.preview = p.id.clone();
                                        }
                                        if response.double_clicked() {
                                            self.commands.send(Command::Apply {
                                                collection: self.view.clone(),
                                                id: p.id.clone(),
                                            });
                                        }
                                        response.dnd_set_drag_payload(p.id.clone());
                                        if response.dnd_hover_payload::<String>().is_some()
                                            || Some(p) == active_preview
                                        {
                                            ui.painter().rect_stroke(
                                                r.expand(1.),
                                                11,
                                                Stroke::new(2_f32, accent(ui)),
                                                StrokeKind::Outside,
                                            );
                                        }
                                        if let Some(id) = response.dnd_release_payload::<String>()
                                            && *id != p.id
                                        {
                                            self.commands.send(Command::Move {
                                                collection: self.view.clone(),
                                                id: (*id).clone(),
                                                target: p.id.clone(),
                                            });
                                        }
                                        response
                                            .on_hover_cursor(CursorIcon::Grab)
                                            .on_hover_text(&p.source);
                                        ui.horizontal(|ui| {
                                            ui.add_sized(
                                                [w - 44., 36.],
                                                Label::new(&p.name).truncate(),
                                            )
                                            .on_hover_text(&p.name);
                                            if ui
                                                .button("×")
                                                .on_hover_text("Убрать из коллекции")
                                                .clicked()
                                            {
                                                self.commands.send(Command::Remove {
                                                    collection: self.view.clone(),
                                                    id: p.id.clone(),
                                                });
                                            }
                                        });
                                    },
                                )
                            });
                        }
                    });
                }
            });
    }
    fn dialog(&mut self, ctx: &Context) {
        let Some(kind) = self.dialog.take() else {
            return;
        };
        let modal = Modal::new(Id::new("dialog")).show(ctx, |ui| {
            ui.set_width((ctx.content_rect().width() - 70.).min(390.));
            match kind {
                Dialog::Link => {
                    heading(ui, "Ссылка на изображение");
                    ui.add(
                        TextEdit::singleline(&mut self.entry)
                            .hint_text("https://…")
                            .desired_width(f32::INFINITY),
                    );
                }
                Dialog::Create => {
                    heading(ui, "Новая коллекция");
                    ui.add(
                        TextEdit::singleline(&mut self.entry)
                            .hint_text("Название")
                            .char_limit(24)
                            .desired_width(f32::INFINITY),
                    );
                    ui.checkbox(&mut self.duplicate, "Добавить обои из текущей коллекции");
                }
                Dialog::Delete => {
                    heading(ui, "Удалить коллекцию?");
                    ui.label(format!(
                        "«{}» исчезнет из списка. Оригиналы останутся на месте.",
                        self.view
                    ));
                }
            }
            ui.horizontal(|ui| {
                if ui.button("Отмена").clicked() {
                    return true;
                }
                let label = match kind {
                    Dialog::Create => "Создать",
                    Dialog::Link => "Добавить",
                    Dialog::Delete => "Удалить",
                };
                if primary(ui, label, 110.).clicked() {
                    let name = self.entry.trim().to_owned();
                    match kind {
                        Dialog::Delete => self.commands.send(Command::Delete(self.view.clone())),
                        Dialog::Create => {
                            if name.is_empty() || self.state.names().contains(&name) {
                                self.state.message = "Введите новое название коллекции".into();
                            } else {
                                self.created = Some(name.clone());
                                self.commands.send(Command::Create {
                                    name,
                                    copy_from: self.duplicate.then(|| self.view.clone()),
                                });
                            }
                        }
                        Dialog::Link => {
                            if name.starts_with("https://") || name.starts_with("http://") {
                                self.import(ctx, Some(vec![name]), false)
                            } else {
                                self.state.message = "Нужна прямая ссылка HTTP или HTTPS".into();
                            }
                        }
                    }
                    return true;
                }
                false
            })
            .inner
        });
        if !modal.inner && !modal.should_close() {
            self.dialog = Some(kind)
        }
    }
    fn draw(&mut self, ctx: &Context) {
        self.receive(ctx);
        ctx.set_theme(match self.state.theme.as_str() {
            "light" => ThemePreference::Light,
            "dark" => ThemePreference::Dark,
            _ => ThemePreference::System,
        });
        ctx.request_repaint_after(Duration::from_secs(10));
        TopBottomPanel::top("top")
            .frame(
                Frame::new()
                    .inner_margin(Margin::symmetric(20, 12))
                    .fill(ctx.style().visuals.panel_fill),
            )
            .show(ctx, |ui| self.header(ui));
        TopBottomPanel::bottom("status")
            .frame(
                Frame::new()
                    .inner_margin(Margin::symmetric(20, 9))
                    .fill(ctx.style().visuals.panel_fill),
            )
            .show(ctx, |ui| {
                if self.importing.is_some() {
                    ui.horizontal(|ui| {
                        ui.spinner();
                        ui.label("Проверка изображений…");
                    });
                } else {
                    let msg = if self.state.message.is_empty() {
                        "Файлы остаются в исходных папках"
                    } else {
                        &self.state.message
                    };
                    ui.add(Label::new(RichText::new(msg).weak()).truncate())
                        .on_hover_text(msg);
                }
            });
        CentralPanel::default()
            .frame(
                Frame::new()
                    .inner_margin(Margin::symmetric(18, 4))
                    .fill(ctx.style().visuals.panel_fill),
            )
            .show(ctx, |ui| {
                let size = ui.available_size();
                if size.x >= 860. {
                    ui.horizontal_top(|ui| {
                        ui.allocate_ui_with_layout(
                            vec2(size.x - 352., size.y),
                            Layout::top_down(Align::Min),
                            |ui| {
                                ScrollArea::vertical()
                                    .id_salt("left")
                                    .auto_shrink([false, false])
                                    .show(ui, |ui| {
                                        self.preview(ui, (size.y * 0.53).max(200.));
                                        ui.add_space(5.);
                                        card(ui).show(ui, |ui| {
                                            ui.set_width(ui.available_width());
                                            self.gallery(ui);
                                        });
                                    });
                            },
                        );
                        ui.add_space(6.);
                        ScrollArea::vertical()
                            .id_salt("right")
                            .auto_shrink([false, false])
                            .show(ui, |ui| ui.vertical(|ui| self.settings(ui)));
                    });
                } else {
                    ScrollArea::vertical()
                        .auto_shrink([false, false])
                        .show(ui, |ui| {
                            self.preview(ui, (size.x * 0.5).min(350.));
                            self.gallery(ui);
                            self.settings(ui);
                        });
                }
            });
        self.dialog(ctx);
    }
}
impl eframe::App for App {
    fn update(&mut self, ctx: &Context, _: &mut eframe::Frame) {
        self.draw(ctx)
    }
}

// Paint the empty state at the current display resolution.
fn landscape(ui: &Ui, r: Rect) {
    let p = ui.painter();
    p.rect_filled(r, 14, Color32::from_rgb(241, 210, 177));
    let point = |x: f32, y: f32| r.min + vec2(x * r.width(), y * r.height());
    p.circle_filled(
        point(0.71, 0.31),
        r.height() * 0.16,
        Color32::from_rgb(241, 135, 86),
    );
    for (layer, rgb) in [[149, 177, 167], [83, 138, 130], [42, 94, 91], [23, 62, 65]]
        .into_iter()
        .enumerate()
    {
        let mut mesh = Mesh::default();
        for i in 0..=120 {
            let x = i as f32 / 120.;
            let l = layer as f32;
            let y =
                0.42 + l * 0.14 + 0.086 * (x * 6.2 + l * 2.7).sin() + 0.039 * (x * 15. + l).cos();
            let c = Color32::from_rgb(rgb[0], rgb[1], rgb[2]);
            mesh.colored_vertex(point(x, y), c);
            mesh.colored_vertex(point(x, 1.), c);
            if i > 0 {
                let a = i * 2;
                mesh.add_triangle(a - 2, a - 1, a);
                mesh.add_triangle(a - 1, a + 1, a);
            }
        }
        p.add(mesh);
    }
}

fn arrow(ui: &mut Ui, direction: f32) -> Response {
    let response = ui.add_sized([36., 36.], Button::new(""));
    let center = response.rect.center();
    let v = vec2(4. * direction, 0.);
    ui.painter().line(
        vec![
            center - v - vec2(0., 7.),
            center + v,
            center - v + vec2(0., 7.),
        ],
        Stroke::new(2_f32, ui.visuals().text_color()),
    );
    response
}

#[cfg(test)]
mod tests {
    use super::*;

    fn app() -> (App, mpsc::Receiver<Option<Command>>) {
        let (tx, rx) = mpsc::channel();
        (App::new(State::default(), mpsc::channel().1, tx), rx)
    }

    fn pending(app: &mut App) -> mpsc::Sender<Result<Vec<Picture>, String>> {
        let (tx, rx) = mpsc::channel();
        app.importing = Some((app.view.clone(), rx));
        tx
    }

    #[test]
    fn cancelled_failed_and_disconnected_imports_allow_retry() {
        let (mut app, commands) = app();
        let ctx = Context::default();
        let tx = pending(&mut app);
        // Repeated clicks or drops must not replace the first receiver.
        app.import(&ctx, Some(vec![]), false);
        app.poll_import();
        assert!(app.importing.is_some());
        tx.send(Ok(vec![])).unwrap();
        app.poll_import();
        assert!(app.importing.is_none());
        assert!(app.state.message.is_empty());

        pending(&mut app).send(Err("Недоступно".into())).unwrap();
        app.poll_import();
        assert_eq!(app.state.message, "Недоступно");
        assert!(app.importing.is_none());
        drop(pending(&mut app));
        app.poll_import();
        assert!(app.importing.is_none());
        assert!(app.state.message.contains("прерван"));
        assert!(commands.try_recv().is_err());

        app.import(&ctx, Some(vec![]), true);
        assert!(app.importing.is_some());
        let deadline = std::time::Instant::now() + Duration::from_secs(3);
        while app.importing.is_some() {
            app.poll_import();
            assert!(std::time::Instant::now() < deadline);
            thread::yield_now();
        }
        assert!(commands.try_recv().is_err());
    }

    #[test]
    fn import_keeps_original_destination_and_discards_stale_results() {
        let (mut app, commands) = app();
        let original = app.view.clone();
        app.state.others.insert("Другие".into(), Default::default());
        let tx = pending(&mut app);
        app.view = "Другие".into();
        let pic = Picture {
            id: "p".into(),
            name: "a.png".into(),
            source: "/tmp/a.png".into(),
        };
        tx.send(Ok(vec![pic.clone(), pic.clone()])).unwrap();
        app.poll_import();
        app.poll_import();
        app.state
            .execute(commands.try_recv().unwrap().unwrap())
            .unwrap();
        assert_eq!(app.state.pictures(&original), std::slice::from_ref(&pic));
        assert!(app.state.pictures(&app.view).is_empty());
        let tx = pending(&mut app);
        app.state.others.clear();
        tx.send(Ok(vec![pic])).unwrap();
        app.poll_import();
        assert!(app.importing.is_none());
        assert!(commands.try_recv().is_err());
    }

    #[test]
    fn commands_stay_ordered_while_scheduler_is_busy() {
        let (tx, rx) = mpsc::channel();
        let commands = Commands(tx);
        let (start, wait) = mpsc::sync_channel(0);
        let worker = thread::spawn(move || {
            wait.recv().unwrap();
            let mut out = Vec::new();
            write_commands(rx, &mut out).unwrap();
            String::from_utf8(out).unwrap()
        });
        commands.send(Command::Import {
            collection: "QA".into(),
            pictures: vec![Picture {
                source: "a".repeat(256 * 1024),
                ..Default::default()
            }],
        });
        commands.send(Command::Next);
        commands.quit();
        drop(commands);
        start.send(()).unwrap();
        let output = worker.join().unwrap();
        let mut lines = output.lines();
        assert!(matches!(
            serde_json::from_str::<Command>(lines.next().unwrap()),
            Ok(Command::Import { .. })
        ));
        assert_eq!(lines.next(), Some("\"Next\""));
        assert_eq!(lines.next(), Some("quit"));
        assert!(lines.next().is_none());
    }
}
