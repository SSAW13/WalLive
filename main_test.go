package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDaily(t *testing.T) {
	s := State{Settings: Settings{Mode: "clock", Slots: []Slot{{"17:00", "b"}, {"05:00", "a"}}}, Pictures: []Picture{{ID: "a"}, {ID: "b"}}}
	for _, v := range []struct {
		hour      int
		want, key string
	}{{0, "b", "2026-12-23 17:00"}, {5, "a", "2026-12-24 05:00"}, {16, "a", "2026-12-24 05:00"}, {17, "b", "2026-12-24 17:00"}} {
		now := time.Date(2026, 12, 24, v.hour, 0, 0, 0, time.Local)
		id, key := s.due(now)
		if id != v.want || key != v.key {
			t.Fatal(id, key)
		}
		s.Last = key
		if id, _ = s.due(now); id != "" {
			t.Fatal("repeated")
		}
		s.Last = ""
	}
}

func TestTimer(t *testing.T) {
	s := State{Settings: Settings{Mode: "timer"}, Current: "b", Next: 60, Pictures: []Picture{{ID: "a"}, {ID: "b"}}}
	if id, _ := s.due(time.Unix(59, 0)); id != "" {
		t.Fatal(id)
	}
	if id, _ := s.due(time.Unix(60, 0)); id != "a" {
		t.Fatal(id)
	}
}

func TestLimits(t *testing.T) {
	s := State{Pictures: []Picture{{ID: "a"}}}
	c := Settings{Mode: "clock", Minutes: 1}
	for i := 0; i <= 10; i++ {
		c.Slots = append(c.Slots, Slot{fmt.Sprintf("%02d:00", i), "a"})
		if (s.validate(c) == nil) != (i < 10) {
			t.Fatal(i)
		}
	}
	c.Slots = []Slot{{"00:00", "a"}, {"00:00", "a"}}
	if s.validate(c) == nil {
		t.Fatal("duplicate")
	}
}

func TestFormats(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var b bytes.Buffer
	for _, encode := range []func() error{func() error { return png.Encode(&b, img) }, func() error { return jpeg.Encode(&b, img, nil) }, func() error { return gif.Encode(&b, img, nil) }} {
		b.Reset()
		if e := encode(); e != nil {
			t.Fatal(e)
		}
		if _, e := decode(b.Bytes()); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := decode([]byte("bad")); e == nil {
		t.Fatal("invalid")
	}
}

func TestImport(t *testing.T) {
	old, prev := dir, state
	defer func() { dir, state = old, prev }()
	dir = t.TempDir()
	for range 2 {
		p, e := readPicture(strings.NewReader(`<svg viewBox="0 0 16 9"><rect width="16" height="9" fill="red"/></svg>`), "sun.svg", "")
		if e != nil {
			t.Fatal(e)
		}
		if e = addPicture(p); e != nil {
			t.Fatal(e)
		}
	}
	if len(state.Pictures) != 1 {
		t.Fatal(state)
	}
	if _, e := os.Stat(path(state.Pictures[0].ID + ".png")); !os.IsNotExist(e) {
		t.Fatal("unexpected local copy")
	}
}

func TestTrayNavigation(t *testing.T) {
	s := State{Pictures: []Picture{{ID: "a"}, {ID: "b"}, {ID: "c"}}}
	if s.adjacent(true) != "c" || s.adjacent(false) != "a" {
		t.Fatal("no current picture")
	}
	s.Current = "a"
	if s.adjacent(true) != "c" || s.adjacent(false) != "b" {
		t.Fatal("wrap")
	}
	s.Current = "c"
	if s.adjacent(false) != "a" {
		t.Fatal("end")
	}
}

func TestPause(t *testing.T) {
	old, prev := dir, state
	defer func() { dir, state = old, prev }()
	dir = t.TempDir()
	state = State{Settings: Settings{Mode: "timer", Minutes: 15}, Pictures: []Picture{{ID: "a"}}, Next: time.Now().Add(time.Hour).Unix()}
	if e := action("pause", "", Settings{}); e != nil {
		t.Fatal(e)
	}
	if id, _ := state.due(time.Now().Add(2 * time.Hour)); id != "" || !state.Paused {
		t.Fatal("paused timer fired")
	}
	if e := action("pause", "", Settings{}); e != nil || state.Paused {
		t.Fatal("resume", e)
	}
}

func TestClockValidation(t *testing.T) {
	for _, s := range []string{"00:00", "05:09", "12:30", "23:59"} {
		if err := validateClock(s, nil, -1); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"", "0:00", "9:41", "24:00", "23:60", "12:3", "12:00:00", "1a:00", " 02:10", "09:00\n", "１２:００", "-1:10", "00.30"} {
		if validateClock(s, nil, -1) == nil {
			t.Errorf("accepted %q", s)
		}
	}
	slots := []Slot{{"12:00", "a"}}
	if validateClock("12:00", slots, 1) == nil || validateClock("12:00", slots, 0) != nil {
		t.Fatal("duplicate check")
	}
}

func TestDownloadProgress(t *testing.T) {
	for _, size := range []int64{6, -1} {
		var got int64
		r := &downloadReader{Reader: strings.NewReader("abcdef"), total: size, report: func(done, total int64) {
			if done < got || done > 6 || total != size {
				t.Fatal(done, total)
			}
			got = done
		}}
		if _, err := io.ReadAll(r); err != nil || got != 6 {
			t.Fatal(err, got)
		}
	}
}

func TestAlbumOrderAndModes(t *testing.T) {
	old, prev := dir, state
	defer func() { dir, state = old, prev }()
	dir = t.TempDir()
	state = State{Settings: Settings{Mode: "timer", Minutes: 5, Collection: "Work"}, Pictures: []Picture{{ID: "a"}, {ID: "b"}, {ID: "c"}}, Paused: true}
	state.initAlbums()
	state.put("Evening", Album{Pictures: []Picture{{ID: "z"}}})
	if e := state.album("Work").move("a", "c"); e != nil || state.Pictures[2].ID != "a" {
		t.Fatal(e)
	}
	if e := state.album("Work").move("c", "b"); e != nil || state.Pictures[0].ID != "c" {
		t.Fatal(e)
	}
	state.Current = "c"
	if state.adjacent(false) != "b" {
		t.Fatal("timer order")
	}
	// Exercise persisted choices without touching the actual desktop.
	state.activate("Evening")
	state.Mode = "clock"
	state.Slots = []Slot{{"10:00", "z"}}
	state.ByMode["clock"] = "Evening"
	state.activate("Work")
	state.Mode = "timer"
	if e := save(); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(path("state.json"))
	if e != nil {
		t.Fatal(e)
	}
	var restored State
	if e = json.Unmarshal(b, &restored); e != nil {
		t.Fatal(e)
	}
	if restored.ByMode["timer"] != "Work" || restored.ByMode["clock"] != "Evening" || restored.Pictures[0].ID != "c" {
		t.Fatal(restored)
	}
	restored.activate("Evening")
	if restored.Slots[0].ID != "z" || restored.Pictures[0].ID != "z" {
		t.Fatal(restored)
	}
}

func TestBoundedThumbnails(t *testing.T) {
	cache := thumbnailCache{items: map[string]image.Image{}}
	frame := image.NewRGBA(image.Rect(0, 0, 3840, 2160))
	thumb := reduced(frame, thumbEdge)
	if thumb.Bounds().Dx() != 320 || thumb.Bounds().Dy() != 180 {
		t.Fatal(thumb.Bounds())
	}
	for i := range 200 {
		cache.put(fmt.Sprint(i), thumb)
	}
	if len(cache.items) != 48 || cache.get("0") != nil || cache.get("199") == nil {
		t.Fatal("unbounded cache")
	}
}

func TestReferenceOnly(t *testing.T) {
	old := dir
	dir = t.TempDir()
	defer func() { dir = old }()
	src := filepath.Join(t.TempDir(), "photo.png")
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 500, 250))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	pic, err := readPicture(f, src, "")
	f.Close()
	if err != nil || pic.Source != src {
		t.Fatal(pic, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	if err = os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if _, err = pic.load(nil, 0, nil); err == nil {
		t.Fatal("missing original was silently replaced")
	}
}

type imageTransport func(*http.Request) (*http.Response, error)

func (f imageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRemoteReference(t *testing.T) {
	old, transport := dir, http.DefaultTransport
	dir = t.TempDir()
	defer func() { dir = old; http.DefaultTransport = transport }()
	const link = "https://example.test/background.jpg?size=large"
	calls := 0
	http.DefaultTransport = imageTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != link {
			t.Fatal(r.URL)
		}
		var b bytes.Buffer
		if e := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 500, 250)), nil); e != nil {
			t.Fatal(e)
		}
		return &http.Response{StatusCode: 200, ContentLength: int64(b.Len()), Body: io.NopCloser(&b)}, nil
	})
	pic, e := readPicture(nil, "", link)
	if e != nil || pic.Source != link || !pic.remote() {
		t.Fatal(pic, e)
	}
	img, e := pic.load(nil, 0, nil)
	if e != nil || img.Bounds().Dx() != 500 || calls != 2 {
		t.Fatal(calls, e)
	}
	if entries, e := os.ReadDir(dir); e != nil || len(entries) != 0 {
		t.Fatal(entries, e)
	}
}
