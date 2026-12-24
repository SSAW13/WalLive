package main

import (
	"fmt"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type panel struct {
	win                    fyne.Window
	data                   State
	grid                   *widget.GridWrap
	empty                  fyne.CanvasObject
	current, status, count *widget.Label
	pause, prev, next      *widget.Button
	tray                   *fyne.Menu
	mode                   *widget.Select
	minutes                *widget.Entry
	auto                   *widget.Check
	rows                   *fyne.Container
	slots                  []Slot
	importing              bool
}

func runDesktop(hidden bool) {
	a := app.NewWithID("io.walllive.desktop")
	a.SetIcon(fyne.NewStaticResource("walllive.svg", icon))
	w := a.NewWindow("WallLive")
	p := &panel{win: w, data: snapshot()}
	p.tray = p.menu(a)
	w.SetContent(p.content(a))
	w.Resize(fyne.NewSize(1040, 680))
	w.CenterOnScreen()
	if d, ok := a.(desktop.App); ok {
		d.SetSystemTrayMenu(p.tray)
		d.SetSystemTrayIcon(a.Icon())
		d.SetSystemTrayWindow(w)
	}
	w.SetCloseIntercept(w.Hide)
	w.SetOnDropped(func(_ fyne.Position, items []fyne.URI) {
		var files []string
		for _, u := range items {
			if u.Scheme() == "file" {
				files = append(files, u.Path())
			}
		}
		if len(files) > 0 {
			p.load(files, "")
		}
	})
	if !hidden {
		w.Show()
	}
	go p.watch()
	a.Run()
}

func snapshot() State {
	s := state
	s.Pictures = slices.Clone(s.Pictures)
	s.Slots = slices.Clone(s.Slots)
	return s
}

func (p *panel) show() { p.win.Show(); p.win.RequestFocus() }

func (p *panel) watch() {
	timer := time.NewTicker(600 * time.Millisecond)
	defer timer.Stop()
	var next time.Time
	for now := time.Now(); ; now = <-timer.C {
		if os.Remove(path("show")) == nil {
			fyne.Do(p.show)
		}
		if now.Before(next) {
			continue
		}
		next = now.Add(5 * time.Second)
		mu.Lock()
		last, cur, deadline := state.Message, state.Current, state.Next
		tick(now)
		if last != state.Message || cur != state.Current || deadline != state.Next {
			p.publish(nil)
		}
		mu.Unlock()
	}
}

// Call with mu held. Queue snapshots in the same order as changes on disk.
func (p *panel) publish(err error) {
	s := snapshot()
	fyne.Do(func() {
		p.update(s)
		if err != nil {
			log.Print(err)
			p.show()
			dialog.ShowError(err, p.win)
		}
	})
}

func (p *panel) command(cmd, id string, c Settings) {
	go func() {
		mu.Lock()
		defer mu.Unlock()
		p.publish(action(cmd, id, c))
	}()
}
func (p *panel) quick(cmd string) func() { return func() { p.command(cmd, "", Settings{}) } }

func (p *panel) menu(a fyne.App) *fyne.Menu {
	quit := fyne.NewMenuItem("Выйти из WallLive", a.Quit)
	quit.IsQuit = true
	return fyne.NewMenu("WallLive",
		fyne.NewMenuItem("Открыть WallLive", p.show),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Предыдущие обои", p.quick("previous")),
		fyne.NewMenuItem("Следующие обои", p.quick("next")),
		fyne.NewMenuItem("Приостановить смену", p.quick("pause")),
		fyne.NewMenuItemSeparator(), quit)
}

func clipped(s string) *widget.Label {
	l := widget.NewLabel(s)
	l.Truncation = fyne.TextTruncateEllipsis
	return l
}
func heading(s string) *widget.Label {
	l := widget.NewLabel(s)
	l.TextStyle = fyne.TextStyle{Bold: true}
	l.SizeName = theme.SizeNameHeadingText
	return l
}
func (p *panel) content(a fyne.App) fyne.CanvasObject {
	p.current = clipped("")
	p.count = heading("Коллекция")
	p.status = clipped("")
	p.prev = widget.NewButtonWithIcon("", theme.MediaSkipPreviousIcon(), p.quick("previous"))
	p.next = widget.NewButtonWithIcon("", theme.MediaSkipNextIcon(), p.quick("next"))
	p.pause = widget.NewButton("", p.quick("pause"))
	toolbar := container.NewHBox(widget.NewButtonWithIcon("Файл", theme.MediaPhotoIcon(), p.chooseFile), widget.NewButtonWithIcon("Папка", theme.FolderOpenIcon(), p.chooseFolder), widget.NewButtonWithIcon("Ссылка", theme.DownloadIcon(), p.chooseLink))
	top := container.NewVBox(container.NewBorder(nil, nil, p.count, toolbar), widget.NewSeparator())
	logo := canvas.NewImageFromResource(a.Icon())
	logo.FillMode = canvas.ImageFillContain
	logo.SetMinSize(fyne.NewSize(98, 98))
	p.empty = container.NewCenter(container.NewVBox(logo, heading("Добавьте первые обои"), widget.NewLabel("Перетащите файлы или папку в окно")))
	p.grid = widget.NewGridWrap(func() int { return len(p.data.Pictures) }, newTile, p.tile)
	gallery := container.NewBorder(top, nil, nil, nil, container.NewStack(p.grid, p.empty))
	controls := container.NewHBox(p.prev, p.pause, p.next)
	header := container.NewBorder(nil, nil, heading("WallLive"), controls, p.current)
	footer := container.NewBorder(nil, nil, nil, container.NewHBox(widget.NewButton("Скрыть", p.win.Hide), widget.NewButton("Выйти", a.Quit)), p.status)
	right := p.settings()
	p.update(p.data)
	return container.NewPadded(container.NewBorder(container.NewVBox(header, widget.NewSeparator()), container.NewVBox(widget.NewSeparator(), footer), nil, container.NewHBox(widget.NewSeparator(), container.NewPadded(right)), container.NewPadded(gallery)))
}

func newTile() fyne.CanvasObject {
	img := canvas.NewImageFromImage(nil)
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSize(194, 118))
	return container.NewPadded(container.NewVBox(img, clipped(""), container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("", theme.DeleteIcon(), nil), widget.NewButton("Установить", nil))))
}
func (p *panel) tile(i int, obj fyne.CanvasObject) {
	v := obj.(*fyne.Container).Objects[0].(*fyne.Container).Objects
	pic := p.data.Pictures[i]
	img := v[0].(*canvas.Image)
	file := path(pic.ID + ".png")
	if img.File != file {
		img.File = file
		img.Image = nil
		img.Refresh()
	}
	v[1].(*widget.Label).SetText(pic.Name)
	buttons := v[2].(*fyne.Container).Objects
	applyButton := buttons[0].(*widget.Button)
	applyButton.OnTapped = func() { p.command("apply", pic.ID, Settings{}) }
	if p.data.Current == pic.ID {
		applyButton.Importance = widget.HighImportance
		applyButton.SetText("Установлено")
	} else {
		applyButton.Importance = widget.MediumImportance
		applyButton.SetText("Установить")
	}
	buttons[1].(*widget.Button).OnTapped = func() {
		d := dialog.NewConfirm("Удалить из коллекции?", pic.Name, func(ok bool) {
			if ok {
				p.command("remove", pic.ID, Settings{})
			}
		}, p.win)
		d.SetConfirmText("Удалить")
		d.SetDismissText("Отмена")
		d.Show()
	}
}

func (p *panel) update(s State) {
	p.data = s
	n := len(s.Pictures)
	p.count.SetText(fmt.Sprintf("Коллекция · %d", n))
	if n == 0 {
		p.empty.Show()
		p.grid.Hide()
		p.prev.Disable()
		p.next.Disable()
	} else {
		p.empty.Hide()
		p.grid.Show()
		p.prev.Enable()
		p.next.Enable()
	}
	p.grid.Refresh()
	current := "Обои не выбраны"
	if i := s.index(s.Current); i >= 0 {
		current = s.Pictures[i].Name
	}
	if s.Paused {
		current += "   ·   Пауза"
	} else if s.Mode == "timer" && s.Next > 0 {
		current += "   ·   Смена " + time.Unix(s.Next, 0).Format("02.01 в 15:04")
	} else if s.Mode == "clock" {
		current += "   ·   По расписанию"
	}
	p.current.SetText(current)
	p.status.SetText(s.Message)
	label := "Приостановить смену"
	if s.Paused {
		label = "Возобновить смену"
		p.pause.SetText("Продолжить")
		p.pause.SetIcon(theme.MediaPlayIcon())
	} else {
		p.pause.SetText("Пауза")
		p.pause.SetIcon(theme.MediaPauseIcon())
	}
	if s.Mode == "off" {
		p.pause.Disable()
	} else {
		p.pause.Enable()
	}
	if p.tray != nil {
		items := p.tray.Items
		changed := items[2].Disabled != (n == 0) || items[4].Disabled != (s.Mode == "off") || items[4].Label != label
		items[2].Disabled = n == 0
		items[3].Disabled = n == 0
		items[4].Disabled = s.Mode == "off"
		items[4].Label = label
		if changed {
			p.tray.Refresh()
		}
	}
	p.drawSlots()
}

var modes = []string{"off", "timer", "clock"}

func (p *panel) settings() fyne.CanvasObject {
	p.slots = slices.Clone(p.data.Slots)
	p.minutes = widget.NewEntry()
	p.minutes.SetText(strconv.Itoa(p.data.Minutes))
	interval := container.NewVBox(widget.NewLabel("Интервал в минутах · 1–10 080"), p.minutes)
	p.rows = container.NewVBox()
	p.auto = widget.NewCheck("Запускать при входе в систему", nil)
	p.auto.SetChecked(p.data.Auto)
	p.mode = widget.NewSelect([]string{"Вручную", "По таймеру", "По расписанию"}, func(s string) {
		interval.Hide()
		p.rows.Hide()
		switch s {
		case "По таймеру":
			interval.Show()
		case "По расписанию":
			p.rows.Show()
		}
	})
	p.mode.SetSelectedIndex(max(0, slices.Index(modes, p.data.Mode)))
	save := widget.NewButtonWithIcon("Сохранить настройки", theme.ConfirmIcon(), func() {
		minutes, _ := strconv.Atoi(strings.TrimSpace(p.minutes.Text))
		if p.mode.SelectedIndex() != 1 {
			minutes = p.data.Minutes
		}
		p.command("settings", "", Settings{Mode: modes[p.mode.SelectedIndex()], Minutes: minutes, Auto: p.auto.Checked, Slots: slices.Clone(p.slots)})
	})
	save.Importance = widget.HighImportance
	scroll := container.NewVScroll(container.NewVBox(interval, p.rows))
	scroll.SetMinSize(fyne.NewSize(318, 140))
	return container.NewBorder(container.NewVBox(heading("Смена обоев"), p.mode), container.NewVBox(widget.NewSeparator(), p.auto, save), nil, nil, scroll)
}

func (p *panel) drawSlots() {
	p.rows.RemoveAll()
	p.rows.Add(widget.NewLabel(fmt.Sprintf("Ежедневно · %d из 10", len(p.slots))))
	for i, v := range p.slots {
		name := "Выберите обои"
		if j := p.data.index(v.ID); j >= 0 {
			name = p.data.Pictures[j].Name
		}
		edit := widget.NewButton(v.Time, func() { p.editSlot(i) })
		del := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() { p.slots = slices.Delete(p.slots, i, i+1); p.drawSlots() })
		p.rows.Add(container.NewBorder(nil, nil, edit, del, clipped(name)))
	}
	add := widget.NewButtonWithIcon("Добавить время", theme.ContentAddIcon(), func() { p.editSlot(len(p.slots)) })
	if len(p.slots) >= 10 || len(p.data.Pictures) == 0 {
		add.Disable()
	}
	p.rows.Add(add)
}
func (p *panel) editSlot(i int) {
	pics := p.data.Pictures
	clock := widget.NewEntry()
	clock.SetPlaceHolder("ЧЧ:ММ")
	names := make([]string, len(pics))
	for j, pic := range pics {
		name := []rune(pic.Name)
		if len(name) > 32 {
			name = append(name[:31], '…')
		}
		names[j] = fmt.Sprintf("%d. %s", j+1, string(name))
	}
	choice := widget.NewSelect(names, nil)
	choice.SetSelectedIndex(0)
	if i < len(p.slots) {
		clock.SetText(p.slots[i].Time)
		choice.SetSelectedIndex(p.data.index(p.slots[i].ID))
	} else if i < 4 {
		clock.SetText([]string{"05:00", "12:00", "17:00", "00:00"}[i])
	}
	clock.Validator = func(s string) error {
		t, e := time.Parse("15:04", s)
		if e != nil || t.Format("15:04") != s {
			return fmt.Errorf("Введите время в формате ЧЧ:ММ")
		}
		for j, v := range p.slots {
			if j != i && v.Time == s {
				return fmt.Errorf("Это время уже занято")
			}
		}
		return nil
	}
	d := dialog.NewForm("Ежедневная смена", "Готово", "Отмена", []*widget.FormItem{widget.NewFormItem("Время", clock), widget.NewFormItem("Обои", choice)}, func(ok bool) {
		if !ok || choice.SelectedIndex() < 0 {
			return
		}
		v := Slot{clock.Text, pics[choice.SelectedIndex()].ID}
		if i < len(p.slots) {
			p.slots[i] = v
		} else {
			p.slots = append(p.slots, v)
		}
		p.drawSlots()
	}, p.win)
	d.Resize(fyne.NewSize(465, 230))
	d.Show()
}
