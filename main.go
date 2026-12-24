package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed index.html
var page []byte

type Picture struct{ ID, Name string }
type Slot struct{ Time, ID string }
type Settings struct {
	Mode    string
	Minutes int
	Slots   []Slot
	Auto    bool
}
type State struct {
	Settings
	Pictures               []Picture
	Current, Last, Message string
	Next                   int64
}

var state = State{Settings: Settings{Mode: "off", Minutes: 30}}
var dir string
var mu sync.Mutex
var quit = make(chan struct{}, 1)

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

func (s State) validate(c Settings) error {
	if !slices.Contains([]string{"off", "timer", "clock"}, c.Mode) || c.Minutes < 1 || c.Minutes > 10080 || len(c.Slots) > 10 {
		return errors.New("Проверьте интервал и число смен")
	}
	seen := map[string]bool{}
	for _, v := range c.Slots {
		t, e := time.Parse("15:04", v.Time)
		if e != nil || t.Format("15:04") != v.Time || seen[v.Time] || s.index(v.ID) < 0 {
			return errors.New("Выберите обои и укажите уникальное время для каждой смены")
		}
		seen[v.Time] = true
	}
	if c.Mode != "off" && len(s.Pictures) == 0 || c.Mode == "clock" && len(c.Slots) == 0 {
		return errors.New("Добавьте обои и настройте выбранный режим")
	}
	return nil
}

func (s State) due(now time.Time) (string, string) {
	if len(s.Pictures) == 0 {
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
	if e := wallpaper(path(id + ".png")); e != nil {
		return e
	}
	state.Current = id
	state.Message = "Установлено • " + state.Pictures[i].Name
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

func action(r *http.Request) error {
	id := r.URL.Query().Get("id")
	switch r.URL.Path {
	case "settings":
		var c Settings
		if e := json.NewDecoder(r.Body).Decode(&c); e != nil {
			return e
		}
		if e := state.validate(c); e != nil {
			return e
		}
		if c.Auto != state.Auto {
			if e := autostart(c.Auto); e != nil {
				return e
			}
		}
		if c.Mode != state.Mode || c.Minutes != state.Minutes || !slices.Equal(c.Slots, state.Slots) {
			state.Next = 0
			state.Last = ""
			retry = time.Time{}
		}
		state.Settings = c
		state.Message = "Настройки сохранены"
		tick(time.Now())
	case "apply":
		if e := apply(id, time.Now()); e != nil {
			return e
		}
	case "remove":
		i := state.index(id)
		if i < 0 {
			return errors.New("Обои не найдены")
		}
		for _, v := range state.Slots {
			if v.ID == id {
				return errors.New("Сначала уберите обои из расписания и сохраните настройки")
			}
		}
		state.Pictures = slices.Delete(state.Pictures, i, i+1)
		if state.Current == id {
			state.Current = ""
		}
		if len(state.Pictures) == 0 {
			state.Mode = "off"
		}
		state.Message = "Удалено из коллекции"
		if e := save(); e != nil {
			return e
		}
		return os.Remove(path(id + ".png"))
	case "quit":
		select {
		case quit <- struct{}{}:
		default:
		}
		return nil
	default:
		return errors.New("Неизвестная команда")
	}
	return save()
}

var imports = make(chan struct{}, 1)

func api(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
		return
	}
	if r.Method == "GET" && r.URL.Path == "image" {
		id := r.URL.Query().Get("id")
		mu.Lock()
		ok := state.index(id) >= 0
		mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, path(id+".png"))
		return
	}
	if r.Method != "POST" || r.Header.Get("X-WallLive") != "1" {
		http.Error(w, "Forbidden", 403)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	if r.URL.Path == "import" {
		select {
		case imports <- struct{}{}:
			defer func() { <-imports }()
		default:
			http.Error(w, "Импорт уже идёт", 409)
			return
		}
		p, e := readPicture(r)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if state.index(p.ID) < 0 {
			state.Pictures = append(state.Pictures, p)
			if e = save(); e != nil {
				http.Error(w, e.Error(), 500)
			}
		}
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if r.URL.Path != "state" {
		if e := action(r); e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
	}
	json.NewEncoder(w).Encode(state)
}

func main() {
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
	const addr = "127.0.0.1:39147"
	listener, e := net.Listen("tcp4", addr)
	if e != nil {
		b, err := os.ReadFile(path("session"))
		if err == nil && !hidden && strings.HasPrefix(string(b), "http://"+addr+"/") {
			openURL(string(b))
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
	prefix := "/" + rand.Text() + "/"
	url := "http://" + addr + prefix
	if e = os.WriteFile(path("session"), []byte(url), 0600); e != nil {
		log.Fatal(e)
	}
	defer os.Remove(path("session"))
	mux := http.NewServeMux()
	mux.Handle(prefix, http.StripPrefix(prefix, http.HandlerFunc(api)))
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr {
			http.Error(w, "Forbidden", 403)
			return
		}
		mux.ServeHTTP(w, r)
	}), ReadTimeout: time.Minute, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	if !hidden {
		fmt.Println(url)
		openURL(url)
	}
	timer := time.NewTicker(5 * time.Second)
	for {
		mu.Lock()
		tick(time.Now())
		mu.Unlock()
		select {
		case <-timer.C:
		case <-quit:
			server.Shutdown(context.Background())
			return
		}
	}
}
