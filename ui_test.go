package main

import (
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"testing"
)

func TestTrayReflectsSavedPause(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("WallLive")
	p := &panel{win: w, data: State{Settings: Settings{Mode: "timer", Minutes: 15}, Paused: true}}
	p.tray = p.menu(a)
	w.SetContent(p.content(a))
	items := p.tray.Items
	if !items[2].Disabled || !items[3].Disabled || items[4].Label != "Возобновить смену" {
		t.Fatal("incorrect initial menu")
	}
	p.update(State{Settings: Settings{Mode: "off", Minutes: 15}})
	if !items[4].Disabled || !p.pause.Disabled() {
		t.Fatal("manual mode must disable pause")
	}
}

func TestClockTyping(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	entry := maskedClock()
	for _, r := range "2a4359" {
		entry.TypedRune(r)
	}
	if entry.Text != "23:59" {
		t.Fatalf("typed %q", entry.Text)
	}
	entry.SetText("")
	for _, r := range "0905" {
		entry.TypedRune(r)
	}
	if entry.Text != "09:05" {
		t.Fatalf("typed %q", entry.Text)
	}
	entry.SetText("24:15")
	if entry.Text != "09:05" {
		t.Fatal("invalid paste")
	}
	entry.SetText("0830")
	if entry.Text != "08:30" {
		t.Fatal("valid paste")
	}
}

func TestThemeVariants(t *testing.T) {
	bg := theme.ColorNameBackground
	base := theme.DefaultTheme()
	light, dark, system := paperTheme{base, "light"}, paperTheme{base, "dark"}, paperTheme{base, "system"}
	if light.Color(bg, theme.VariantDark) == dark.Color(bg, theme.VariantLight) {
		t.Fatal("themes identical")
	}
	if system.Color(bg, theme.VariantLight) != light.Color(bg, theme.VariantDark) || system.Color(bg, theme.VariantDark) != dark.Color(bg, theme.VariantLight) {
		t.Fatal("wrong variant")
	}
}

func TestModeSelectsAlbum(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("WallLive")
	s := State{Settings: Settings{Mode: "timer", Minutes: 15, Collection: "Work"}, Others: map[string]Album{"Evening": {Slots: []Slot{{"19:00", "x"}}}}, ByMode: map[string]string{"clock": "Evening"}}
	p := &panel{win: w, data: s}
	w.SetContent(p.content(a))
	p.mode.SetSelectedIndex(2)
	if p.view != "Evening" || len(p.slots) != 1 || p.slots[0].Time != "19:00" {
		t.Fatal(p.view, p.slots)
	}
	p.mode.SetSelectedIndex(1)
	if p.view != "Work" || len(p.slots) != 0 {
		t.Fatal(p.view, p.slots)
	}
}
