//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAutostart(t *testing.T) {
	old := dir
	defer func() { dir = old }()
	root := t.TempDir()
	dir = filepath.Join(root, "WallLive")
	file := filepath.Join(root, "autostart", "walllive.desktop")
	if e := autostart(true); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(file)
	if e != nil || !strings.Contains(string(b), " --background") {
		t.Fatal(e)
	}
	if e = autostart(false); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(file); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}

func TestReapplySchedule(t *testing.T) {
	old, prev, oldRetry := dir, state, retry
	defer func() { dir, state, retry = old, prev, oldRetry }()
	dir = t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CURRENT_DESKTOP", "GNOME")
	t.Setenv("CALLS", path("calls"))
	if e := os.WriteFile(path("gsettings"), []byte("#!/bin/sh\nif [ \"$1\" = set ]; then echo \"$4\" >> \"$CALLS\"; fi\n"), 0700); e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.Local)
	state = State{Settings: Settings{Mode: "clock", Minutes: 30, Slots: []Slot{{"12:00", "day"}, {"17:00", "evening"}}}, Pictures: []Picture{{ID: "day"}, {ID: "evening"}}, Last: "2026-12-24 12:00", Current: "evening"}
	syncSchedule(now)
	if state.Current != "day" {
		t.Fatal("startup did not restore active picture", state.Message)
	}
	tick(now)
	b, e := os.ReadFile(path("calls"))
	if e != nil || strings.Count(string(b), "day.png") != 1 {
		t.Fatal("repeated tick", e, string(b))
	}
	syncSchedule(now.Add(-time.Hour))
	if state.Current != "evening" {
		t.Fatal("previous day")
	}
	state.Slots = []Slot{{"00:00", "day"}}
	state.Last = time.Now().Format("2006-01-02") + " 00:00"
	if err := action("settings", "", state.Settings); err != nil || state.Current != "day" {
		t.Fatal("identical settings", err)
	}
	state.Paused = true
	state.Current = "evening"
	syncSchedule(now)
	if state.Current != "evening" {
		t.Fatal("pause ignored")
	}
}
