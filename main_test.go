package main

import (
	"bytes"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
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
	if _, e := os.Stat(path(state.Pictures[0].ID + ".png")); e != nil {
		t.Fatal(e)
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
