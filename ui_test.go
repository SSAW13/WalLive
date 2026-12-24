package main

import (
	"fyne.io/fyne/v2/test"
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
