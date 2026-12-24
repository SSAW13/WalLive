package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"sync"
	"time"
)

//go:embed packaging/walllive.svg
var icon []byte

type Picture struct {
	ID, Name string
	Source   string `json:",omitempty"`
}
type Slot struct{ Time, ID string }
type Settings struct {
	Collection string
	Mode       string
	Minutes    int
	Slots      []Slot
	Auto       bool
}
type State struct {
	Others map[string]Album
	ByMode map[string]string
	Theme  string
	Settings
	Pictures               []Picture
	Current, Last, Message string
	Next                   int64
	Paused                 bool
}

var state = State{Settings: Settings{Mode: "off", Minutes: 30}}
var dir string
var mu sync.Mutex

func path(name string) string { return filepath.Join(dir, name) }

func save() error {
	b, e := json.MarshalIndent(state, "", "  ")
	if e != nil {
		return e
	}
	if e = os.WriteFile(path("state.tmp"), b, 0600); e != nil {
		return e
	}
	return os.Rename(path("state.tmp"), path("state.json"))
}

func (s State) index(id string) int {
	return slices.IndexFunc(s.Pictures, func(p Picture) bool { return p.ID == id })
}

var clockPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func validateClock(value string, slots []Slot, except int) error {
	if !clockPattern.MatchString(value) {
		return errors.New("Введите ЧЧ:ММ от 00:00 до 23:59")
	}
	for i, v := range slots {
		if i != except && v.Time == value {
			return errors.New("Это время уже занято")
		}
	}
	return nil
}

func (s State) validate(c Settings) error {
	if !slices.Contains([]string{"off", "timer", "clock"}, c.Mode) || c.Minutes < 1 || c.Minutes > 10080 || len(c.Slots) > 10 {
		return errors.New("Проверьте интервал и число смен")
	}
	for i, v := range c.Slots {
		if err := validateClock(v.Time, c.Slots, i); err != nil {
			return err
		}
		if s.index(v.ID) < 0 {
			return errors.New("Выберите обои для каждой смены")
		}
	}
	if c.Mode != "off" && len(s.Pictures) == 0 || c.Mode == "clock" && len(c.Slots) == 0 {
		return errors.New("Добавьте обои и настройте выбранный режим")
	}
	return nil
}

func (s State) due(now time.Time) (string, string) {
	if s.Paused || len(s.Pictures) == 0 {
		return "", ""
	}
	if s.Mode == "timer" && now.Unix() >= s.Next {
		return s.Pictures[(s.index(s.Current)+1)%len(s.Pictures)].ID, ""
	}
	if s.Mode != "clock" {
		return "", ""
	}
	best, id := "", ""
	for _, v := range s.Slots {
		if !clockPattern.MatchString(v.Time) || s.index(v.ID) < 0 {
			continue
		}
		day := now
		if v.Time > now.Format("15:04") {
			day = day.AddDate(0, 0, -1)
		}
		key := day.Format("2006-01-02") + " " + v.Time
		if key > best {
			best, id = key, v.ID
		}
	}
	if best == s.Last {
		return "", ""
	}
	return id, best
}

func apply(id string, now time.Time) error {
	i := state.index(id)
	if i < 0 {
		return errors.New("Обои не найдены")
	}
	return applyPicture(state.Pictures[i], now)
}
func applyPicture(pic Picture, now time.Time) error {
	if e := installPicture(pic); e != nil {
		return e
	}
	state.Current = pic.ID
	state.Message = "Установлено • " + pic.Name
	if state.Mode == "timer" {
		state.Next = now.Unix() + int64(state.Minutes)*60
	}
	return nil
}

var retry time.Time

func tick(now time.Time) {
	id, key := state.due(now)
	if id == "" || now.Before(retry) {
		return
	}
	if e := apply(id, now); e != nil {
		state.Message = e.Error()
		retry = now.Add(time.Minute)
		return
	}
	state.Last = key
	if e := save(); e != nil {
		state.Message = e.Error()
	}
}

// Reapply the active slot even if an earlier session already recorded it.
func syncSchedule(now time.Time) {
	if state.Mode == "clock" {
		state.Last = ""
		retry = time.Time{}
	}
	tick(now)
}

func action(command, id string, c Settings) error {
	switch command {
	case "settings":
		state.initAlbums()
		if c.Collection == "" {
			c.Collection = state.Collection
		}
		if !slices.Contains(state.names(), c.Collection) {
			return errors.New("Выберите коллекцию")
		}
		selected := state
		selected.Pictures = state.album(c.Collection).Pictures
		if e := selected.validate(c); e != nil {
			return e
		}
		if c.Auto != state.Auto {
			if e := autostart(c.Auto); e != nil {
				return e
			}
		}
		if c.Collection != state.Collection || c.Mode != state.Mode || c.Minutes != state.Minutes || !slices.Equal(c.Slots, state.Slots) {
			state.Next = 0
			state.Last = ""
			retry = time.Time{}
		}
		if c.Mode != state.Mode {
			state.Paused = false
		}
		state.activate(c.Collection)
		state.ByMode[c.Mode] = c.Collection
		state.Settings = c
		state.Message = "Настройки сохранены"
		syncSchedule(time.Now())
	case "apply":
		if e := apply(id, time.Now()); e != nil {
			return e
		}
	case "next", "previous":
		target := state.adjacent(command == "previous")
		if err := apply(target, time.Now()); err != nil {
			return err
		}
	case "pause":
		if state.Mode == "off" {
			return errors.New("Сначала включите таймер или расписание")
		}
		state.Paused = !state.Paused
		state.Message = "Смена приостановлена"
		if !state.Paused {
			state.Message = "Смена возобновлена"
			retry = time.Time{}
			syncSchedule(time.Now())
		}
	default:
		return errors.New("Неизвестная команда")
	}
	return save()
}

func (s State) adjacent(back bool) string {
	n := len(s.Pictures)
	if n == 0 {
		return ""
	}
	i := s.index(s.Current)
	if back {
		return s.Pictures[(max(0, i)+n-1)%n].ID
	}
	return s.Pictures[(i+1)%n].ID
}

func addPicture(p Picture) error {
	if state.index(p.ID) >= 0 {
		return nil
	}
	state.Pictures = append(state.Pictures, p)
	return save()
}

func main() {
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(144 << 20)
	}
	root, e := os.UserConfigDir()
	if e != nil {
		log.Fatal(e)
	}
	dir = filepath.Join(root, "WallLive")
	if e = os.MkdirAll(dir, 0700); e != nil {
		log.Fatal(e)
	}
	if f, err := os.OpenFile(path("walllive.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
		log.SetOutput(f)
	}
	hidden := slices.Contains(os.Args, "--background")
	lock, e := os.OpenFile(path("instance.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		log.Fatal(e)
	}
	defer lock.Close()
	if e = lockInstance(lock); e != nil {
		if !hidden {
			if err := os.WriteFile(path("show"), nil, 0600); err != nil {
				log.Print(err)
			}
		}
		log.Print(e)
		return
	}
	if b, err := os.ReadFile(path("state.json")); err == nil {
		if err = json.Unmarshal(b, &state); err != nil {
			log.Fatal(err)
		}
	} else if !os.IsNotExist(err) {
		log.Fatal(err)
	}
	state.initAlbums()
	syncSchedule(time.Now())
	runDesktop(hidden)
}
