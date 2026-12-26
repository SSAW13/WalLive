use chrono::{DateTime, Local, NaiveTime};
use serde::{Deserialize, Deserializer, Serialize};
use std::collections::{BTreeMap, HashSet};
use std::fs;
use std::io::{self, Write};
use std::path::Path;

// Go encoded nil slices and maps as null, including in otherwise populated albums.
fn null_default<'de, T: Deserialize<'de> + Default, D: Deserializer<'de>>(
    d: D,
) -> Result<T, D::Error> {
    Ok(Option::<T>::deserialize(d)?.unwrap_or_default())
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "PascalCase")]
pub struct Picture {
    #[serde(rename = "ID")]
    pub id: String,
    pub name: String,
    #[serde(default)]
    pub source: String,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "PascalCase")]
pub struct Slot {
    pub time: String,
    #[serde(rename = "ID")]
    pub id: String,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub struct Album {
    #[serde(deserialize_with = "null_default")]
    pub pictures: Vec<Picture>,
    #[serde(deserialize_with = "null_default")]
    pub slots: Vec<Slot>,
}

// Keep active pictures and slots at the top level for existing state.json files.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub struct State {
    #[serde(deserialize_with = "null_default")]
    pub others: BTreeMap<String, Album>,
    #[serde(deserialize_with = "null_default")]
    pub by_mode: BTreeMap<String, String>,
    pub theme: String,
    pub collection: String,
    pub mode: String,
    pub minutes: i32,
    #[serde(deserialize_with = "null_default")]
    pub slots: Vec<Slot>,
    pub auto: bool,
    #[serde(deserialize_with = "null_default")]
    pub pictures: Vec<Picture>,
    pub current: String,
    pub last: String,
    pub message: String,
    pub next: i64,
    pub paused: bool,
    #[serde(skip)]
    pub retry: i64,
}

impl Default for State {
    fn default() -> Self {
        Self {
            others: BTreeMap::new(),
            by_mode: BTreeMap::new(),
            theme: "system".into(),
            collection: "Основная".into(),
            mode: "off".into(),
            minutes: 30,
            slots: vec![],
            auto: false,
            pictures: vec![],
            current: String::new(),
            last: String::new(),
            message: String::new(),
            next: 0,
            paused: false,
            retry: 0,
        }
    }
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub enum Command {
    Settings {
        collection: String,
        mode: String,
        minutes: i32,
        slots: Vec<Slot>,
        auto: bool,
    },
    Apply {
        collection: String,
        id: String,
    },
    Next,
    Previous,
    Pause,
    Theme(String),
    Create {
        name: String,
        copy_from: Option<String>,
    },
    Delete(String),
    Import {
        collection: String,
        pictures: Vec<Picture>,
    },
    Move {
        collection: String,
        id: String,
        target: String,
    },
    Remove {
        collection: String,
        id: String,
    },
}

fn valid_time(value: &str) -> bool {
    value.len() == 5
        && value.as_bytes()[2] == b':'
        && value
            .bytes()
            .enumerate()
            .all(|(i, b)| i == 2 || b.is_ascii_digit())
        && NaiveTime::parse_from_str(value, "%H:%M").is_ok()
}

pub fn validate_clock(value: &str, slots: &[Slot], except: usize) -> Result<(), String> {
    if !valid_time(value) {
        return Err("Введите ЧЧ:ММ от 00:00 до 23:59".into());
    }
    if slots
        .iter()
        .enumerate()
        .any(|(i, s)| i != except && s.time == value)
    {
        return Err("Это время уже занято".into());
    }
    Ok(())
}

fn validate(pictures: &[Picture], mode: &str, minutes: i32, slots: &[Slot]) -> Result<(), String> {
    if !matches!(mode, "off" | "timer" | "clock")
        || !(1..=10080).contains(&minutes)
        || slots.len() > 10
    {
        return Err("Проверьте режим, интервал и число смен".into());
    }
    for (i, slot) in slots.iter().enumerate() {
        validate_clock(&slot.time, slots, i)?;
        if !pictures.iter().any(|p| p.id == slot.id) {
            return Err("Выберите обои для каждой смены".into());
        }
    }
    if (mode != "off" && pictures.is_empty()) || (mode == "clock" && slots.is_empty()) {
        return Err("Добавьте обои и настройте выбранный режим".into());
    }
    Ok(())
}

fn position(pictures: &[Picture], id: &str) -> Result<usize, String> {
    pictures
        .iter()
        .position(|p| p.id == id)
        .ok_or_else(|| "Обои не найдены".into())
}

impl State {
    pub fn load(dir: &Path) -> Result<Self, String> {
        let mut state: Self = match fs::read(dir.join("state.json")) {
            Ok(data) => serde_json::from_slice(&data).map_err(|e| format!("state.json: {e}"))?,
            Err(e) if e.kind() == io::ErrorKind::NotFound => Self::default(),
            Err(e) => return Err(e.to_string()),
        };
        if state.collection.is_empty() {
            state.collection = "Основная".into();
        }
        if state.theme.is_empty() {
            state.theme = "system".into();
        }
        state
            .by_mode
            .insert(state.mode.clone(), state.collection.clone());
        // Very old profiles omitted Source. Reference their existing PNG in place.
        for pic in state
            .pictures
            .iter_mut()
            .chain(state.others.values_mut().flat_map(|a| &mut a.pictures))
        {
            if pic.source.is_empty()
                && !pic.id.is_empty()
                && pic.id.bytes().all(|b| b.is_ascii_hexdigit())
            {
                pic.source = dir
                    .join(format!("{}.png", pic.id))
                    .to_string_lossy()
                    .into_owned();
            }
        }
        Ok(state)
    }

    pub fn save(&self, dir: &Path) -> Result<(), String> {
        let mut file = tempfile::NamedTempFile::new_in(dir).map_err(|e| e.to_string())?;
        {
            let mut writer = io::BufWriter::new(&mut file);
            serde_json::to_writer_pretty(&mut writer, self).map_err(|e| e.to_string())?;
            writer.flush().map_err(|e| e.to_string())?;
        }
        file.as_file().sync_all().map_err(|e| e.to_string())?;
        file.persist(dir.join("state.json"))
            .map_err(|e| e.to_string())?;
        Ok(())
    }

    pub fn names(&self) -> Vec<String> {
        let mut names: Vec<_> = self.others.keys().cloned().collect();
        names.push(self.collection.clone());
        names.sort();
        names
    }

    fn check_collection(&self, name: &str) -> Result<(), String> {
        if name == self.collection || self.others.contains_key(name) {
            Ok(())
        } else {
            Err("Коллекция не найдена".into())
        }
    }

    pub fn slots(&self, name: &str) -> &[Slot] {
        if name == self.collection {
            &self.slots
        } else {
            self.others.get(name).map_or(&[], |a| &a.slots)
        }
    }

    pub fn pictures(&self, name: &str) -> &[Picture] {
        if name == self.collection {
            &self.pictures
        } else {
            self.others.get(name).map_or(&[], |a| &a.pictures)
        }
    }

    fn edit(&mut self, name: &str) -> Result<(&mut Vec<Picture>, &[Slot]), String> {
        if name == self.collection {
            Ok((&mut self.pictures, &self.slots))
        } else {
            let album = self.others.get_mut(name).ok_or("Коллекция не найдена")?;
            Ok((&mut album.pictures, &album.slots))
        }
    }

    fn activate(&mut self, name: &str) {
        if let Some(album) = self.others.remove(name) {
            let old = Album {
                pictures: std::mem::replace(&mut self.pictures, album.pictures),
                slots: std::mem::replace(&mut self.slots, album.slots),
            };
            self.others.insert(
                std::mem::replace(&mut self.collection, name.to_owned()),
                old,
            );
        }
    }

    fn adjacent(&self, back: bool) -> Option<&Picture> {
        let n = self.pictures.len();
        if n == 0 {
            return None;
        }
        let current = position(&self.pictures, &self.current).ok();
        let index = if back {
            (current.unwrap_or(0) + n - 1) % n
        } else {
            current.map_or(0, |i| (i + 1) % n)
        };
        self.pictures.get(index)
    }

    fn due(&self, now: DateTime<Local>) -> Option<(&Picture, String)> {
        if self.paused || self.pictures.is_empty() {
            return None;
        }
        if self.mode == "timer" && now.timestamp() >= self.next {
            return Some((self.adjacent(false)?, String::new()));
        }
        if self.mode != "clock" {
            return None;
        }
        let today = now.date_naive();
        let clock = now.format("%H:%M").to_string();
        let (pic, key) = self
            .slots
            .iter()
            .filter_map(|slot| {
                if !valid_time(&slot.time) {
                    return None;
                }
                let pic = self.pictures.iter().find(|p| p.id == slot.id)?;
                let date = if slot.time > clock {
                    today.pred_opt()?
                } else {
                    today
                };
                Some((pic, format!("{date} {}", slot.time)))
            })
            .max_by(|a, b| a.1.cmp(&b.1))?;
        (key != self.last).then_some((pic, key))
    }

    fn apply(&mut self, picture: Picture) -> Result<(), String> {
        crate::media::install(&picture)?;
        self.current = picture.id;
        self.message = format!("Установлено • {}", picture.name);
        self.retry = 0;
        if self.mode == "timer" {
            self.next = Local::now().timestamp() + i64::from(self.minutes) * 60;
        }
        Ok(())
    }

    pub fn tick(&mut self, startup: bool) -> bool {
        if startup && self.mode == "clock" && !self.paused {
            self.last.clear();
            self.retry = 0;
        }
        let now = Local::now();
        if now.timestamp() < self.retry {
            return false;
        }
        let Some((picture, key)) = self.due(now) else {
            return false;
        };
        match self.apply(picture.clone()) {
            Ok(()) => self.last = key,
            Err(error) => {
                self.message = error;
                self.retry = Local::now().timestamp() + 60;
            }
        }
        true
    }

    pub fn execute(&mut self, command: Command) -> Result<(), String> {
        match command {
            Command::Settings {
                collection,
                mode,
                minutes,
                slots,
                auto,
            } => {
                self.check_collection(&collection)?;
                validate(self.pictures(&collection), &mode, minutes, &slots)?;
                if auto != self.auto {
                    crate::desktop::autostart(auto)?;
                }
                if collection != self.collection
                    || mode != self.mode
                    || minutes != self.minutes
                    || slots != self.slots
                {
                    self.last.clear();
                    self.next = 0;
                    self.retry = 0;
                }
                if mode != self.mode {
                    self.paused = false;
                }
                self.activate(&collection);
                self.by_mode.insert(mode.clone(), collection);
                self.mode = mode;
                self.minutes = minutes;
                self.slots = slots;
                self.auto = auto;
                self.message = "Настройки сохранены".into();
                self.tick(true);
            }
            Command::Apply { collection, id } => {
                let pictures = self.pictures(&collection);
                self.apply(pictures[position(pictures, &id)?].clone())?;
            }
            Command::Next | Command::Previous => {
                let picture = self
                    .adjacent(matches!(command, Command::Previous))
                    .ok_or("Добавьте обои")?;
                self.apply(picture.clone())?;
            }
            Command::Pause => {
                if self.mode == "off" {
                    return Err("Сначала включите таймер или расписание".into());
                }
                self.paused = !self.paused;
                if self.paused {
                    self.message = "Смена приостановлена".into();
                } else {
                    self.message = "Смена возобновлена".into();
                    self.retry = 0;
                    self.tick(true);
                }
            }
            Command::Theme(theme) => {
                if !matches!(theme.as_str(), "system" | "light" | "dark") {
                    return Err("Неизвестная тема".into());
                }
                self.theme = theme;
            }
            Command::Create { name, copy_from } => {
                let name = name.trim();
                if !(1..=24).contains(&name.chars().count()) {
                    return Err("Введите от 1 до 24 символов".into());
                }
                if self.check_collection(name).is_ok() {
                    return Err("Название уже занято".into());
                }
                let pictures = if let Some(from) = copy_from {
                    self.check_collection(&from)?;
                    self.pictures(&from).to_vec()
                } else {
                    vec![]
                };
                self.others.insert(
                    name.into(),
                    Album {
                        pictures,
                        slots: vec![],
                    },
                );
                self.message = "Выберите режим и сохраните настройки для этой коллекции".into();
            }
            Command::Delete(name) => {
                if self.collection == name {
                    return Err("Сначала сохраните другую коллекцию".into());
                }
                self.others.remove(&name).ok_or("Коллекция не найдена")?;
                self.by_mode.retain(|_, value| *value != name);
                self.message = "Коллекция удалена".into();
            }
            Command::Import {
                collection,
                pictures,
            } => {
                let (album, _) = self.edit(&collection)?;
                let mut ids: HashSet<_> = album.iter().map(|p| p.id.clone()).collect();
                let mut sources: HashSet<_> = album.iter().map(|p| p.source.clone()).collect();
                let before = album.len();
                album.extend(pictures.into_iter().filter(|p| {
                    !p.id.is_empty()
                        && !p.source.is_empty()
                        && ids.insert(p.id.clone())
                        && sources.insert(p.source.clone())
                }));
                self.message = format!("Добавлено изображений: {}", album.len() - before);
            }
            Command::Move {
                collection,
                id,
                target,
            } => {
                let (pictures, _) = self.edit(&collection)?;
                let i = position(pictures, &id)?;
                let j = position(pictures, &target)?;
                let pic = pictures.remove(i);
                pictures.insert(j, pic);
                self.message = "Порядок сохранён".into();
            }
            Command::Remove { collection, id } => {
                let (pictures, slots) = self.edit(&collection)?;
                if slots.iter().any(|s| s.id == id) {
                    return Err("Сначала уберите обои из расписания и сохраните настройки".into());
                }
                pictures.remove(position(pictures, &id)?);
                if pictures.is_empty() && collection == self.collection {
                    self.mode = "off".into();
                    self.paused = false;
                    self.by_mode.insert(self.mode.clone(), collection);
                }
                self.message = "Удалено из коллекции".into();
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use chrono::TimeZone;

    fn picture(id: &str) -> Picture {
        Picture {
            id: id.into(),
            name: format!("{id}.jpg"),
            source: format!("/photos/{id}.jpg"),
        }
    }

    fn slot(time: &str, id: &str) -> Slot {
        Slot {
            time: time.into(),
            id: id.into(),
        }
    }

    fn sample() -> State {
        State {
            pictures: vec![picture("a"), picture("b"), picture("c")],
            ..State::default()
        }
    }

    #[test]
    fn overnight_schedule_runs_once_per_slot() {
        let mut state = State {
            mode: "clock".into(),
            slots: vec![slot("17:00", "b"), slot("05:00", "a")],
            ..sample()
        };
        for (h, id, key) in [
            (0, "b", "2026-12-23 17:00"),
            (5, "a", "2026-12-24 05:00"),
            (16, "a", "2026-12-24 05:00"),
            (17, "b", "2026-12-24 17:00"),
        ] {
            let now = Local.with_ymd_and_hms(2026, 12, 24, h, 0, 0).unwrap();
            assert_eq!(state.due(now), Some((&picture(id), key.into())));
            state.last = key.into();
            assert_eq!(state.due(now), None);
            state.last.clear();
        }
    }

    #[test]
    fn timer_wraps_and_respects_pause() {
        let mut state = State {
            mode: "timer".into(),
            next: 60,
            ..sample()
        };
        assert_eq!(state.adjacent(true), Some(&picture("c")));
        assert_eq!(state.adjacent(false), Some(&picture("a")));
        state.current = "a".into();
        assert_eq!(state.adjacent(true), Some(&picture("c")));
        state.current = "c".into();
        assert_eq!(state.due(Local.timestamp_opt(59, 0).unwrap()), None);
        assert_eq!(
            state.due(Local.timestamp_opt(60, 0).unwrap()),
            Some((&picture("a"), String::new()))
        );
        state.execute(Command::Pause).unwrap();
        assert_eq!(state.due(Local::now()), None);
        state.next = Local::now().timestamp() + 3600;
        state.execute(Command::Pause).unwrap();
        assert!(!state.paused);
        assert!(State::default().execute(Command::Pause).is_err());
    }

    #[test]
    fn validates_times_and_limits_before_changing_settings() {
        for value in ["00:00", "05:09", "12:30", "23:59"] {
            assert!(valid_time(value));
        }
        for value in [
            "",
            "0:00",
            "9:41",
            "24:00",
            "23:60",
            "12:3",
            "12:00:00",
            "1a:00",
            " 02:10",
            "09:00\n",
            "１２:００",
            "-1:10",
            "00.30",
        ] {
            assert!(!valid_time(value), "{value}");
        }
        let mut state = sample();
        let mut slots = Vec::new();
        for hour in 0..=10 {
            slots.push(slot(&format!("{hour:02}:00"), "a"));
            assert_eq!(
                validate(&state.pictures, "clock", 1, &slots).is_ok(),
                hour < 10
            );
        }
        for minutes in [0, 10081] {
            assert!(validate(&state.pictures, "timer", minutes, &[]).is_err());
        }
        for slots in [
            vec![],
            vec![slot("00:00", "a"), slot("00:00", "b")],
            vec![slot("12:30", "missing")],
        ] {
            let old = state.clone();
            assert!(
                state
                    .execute(Command::Settings {
                        collection: state.collection.clone(),
                        mode: "clock".into(),
                        minutes: 1,
                        slots,
                        auto: true
                    })
                    .is_err()
            );
            assert_eq!(state, old);
        }
    }

    #[test]
    fn old_profile_round_trip_stores_only_references() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("state.json");
        fs::write(&path, r#"{
            "Collection":"Work","Mode":"timer","Minutes":5,"Paused":true,"Theme":"",
            "Pictures":[{"ID":"a","Name":"local","Source":"/photos/утро.jpg"},
                        {"ID":"b","Name":"web","Source":"https://example.test/x?a=b"}],
            "Slots":null,"ByMode":null,"Others":{"Night":{"Pictures":[{"ID":"ab12","Name":"old"}],"Slots":null}}
        }"#).unwrap();
        let state = State::load(dir.path()).unwrap();
        assert_eq!(state.pictures[0].source, "/photos/утро.jpg");
        assert_eq!(state.pictures[1].source, "https://example.test/x?a=b");
        assert_eq!(
            Path::new(&state.pictures("Night")[0].source),
            dir.path().join("ab12.png")
        );
        assert!(state.paused);
        assert_eq!(state.by_mode["timer"], "Work");
        state.save(dir.path()).unwrap();
        assert_eq!(State::load(dir.path()).unwrap(), state);
        assert_eq!(fs::read_dir(dir.path()).unwrap().count(), 1);
        let json: serde_json::Value = serde_json::from_slice(&fs::read(path).unwrap()).unwrap();
        assert_eq!(json["Pictures"][0]["ID"], "a");
        assert_eq!(json["Pictures"][0].as_object().unwrap().len(), 3);
    }

    #[test]
    fn preserves_album_order_schedules_and_mode_choices() {
        let mut state = State {
            collection: "Work".into(),
            mode: "timer".into(),
            paused: true,
            ..sample()
        };
        state.by_mode.insert("timer".into(), "Work".into());
        state
            .execute(Command::Create {
                name: "Evening".into(),
                copy_from: Some("Work".into()),
            })
            .unwrap();
        for (id, target) in [("a", "c"), ("c", "b")] {
            state
                .execute(Command::Move {
                    collection: "Work".into(),
                    id: id.into(),
                    target: target.into(),
                })
                .unwrap();
        }
        assert_eq!(state.pictures, [picture("c"), picture("b"), picture("a")]);
        assert_eq!(state.pictures("Evening")[0].id, "a");
        state
            .others
            .get_mut("Evening")
            .unwrap()
            .slots
            .push(slot("10:00", "a"));
        assert!(
            state
                .execute(Command::Remove {
                    collection: "Evening".into(),
                    id: "a".into()
                })
                .is_err()
        );
        assert!(state.execute(Command::Delete("Work".into())).is_err());
        state.activate("Evening");
        assert_eq!(state.slots, [slot("10:00", "a")]);
        state.by_mode.insert("clock".into(), "Evening".into());
        state.activate("Work");
        let dir = tempfile::tempdir().unwrap();
        state.save(dir.path()).unwrap();
        let mut restored = State::load(dir.path()).unwrap();
        assert_eq!(restored, state);
        restored.execute(Command::Delete("Evening".into())).unwrap();
        assert!(!restored.by_mode.contains_key("clock"));
    }

    #[test]
    fn duplicate_import_and_last_removal() {
        let mut state = State {
            mode: "timer".into(),
            paused: true,
            ..State::default()
        };
        let collection = state.collection.clone();
        state
            .execute(Command::Import {
                collection: collection.clone(),
                pictures: vec![picture("a"), picture("a")],
            })
            .unwrap();
        assert_eq!(state.pictures.len(), 1);
        state
            .execute(Command::Remove {
                collection,
                id: "a".into(),
            })
            .unwrap();
        assert!(state.pictures.is_empty());
        assert_eq!(state.mode, "off");
        assert!(!state.paused);
    }
}
