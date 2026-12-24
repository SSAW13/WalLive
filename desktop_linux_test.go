//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
