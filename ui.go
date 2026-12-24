package main

import (
	"fmt"
	"fyne.io/fyne/v2/layout"
	"log"
	"maps"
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
	cells                  map[int]*tileImage
	stop                   chan struct{}
	card                   *canvas.Rectangle
	shown                  string
	tileSize               fyne.Size
	albums                 *widget.Select
	drafts                 map[string][]Slot
	view                   string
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
	picking                bool
	preview                *canvas.Image
	local                  *canvas.Text
	info                   *widget.Label
	indicator              *fyne.Container
	bar                    *widget.ProgressBar
	busy                   *widget.ProgressBarInfinite
}

func runDesktop(hidden bool) {
	a := app.NewWithID("io.walllive.desktop")
	a.Settings().SetTheme(paperTheme{theme.DefaultTheme(), state.Theme})
	a.SetIcon(fyne.NewStaticResource("walllive.svg", icon))
	w := a.NewWindow("WallLive")
	p := &panel{win: w, data: snapshot(), stop: make(chan struct{})}
	p.tray = p.menu(a)
	w.SetContent(p.content(a))
	w.Resize(fyne.NewSize(1080, 760))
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
	close(p.stop)
}

func snapshot() State {
	s := state
	s.ByMode = maps.Clone(state.ByMode)
	s.Others = maps.Clone(state.Others)
	for k, a := range s.Others {
		s.Others[k] = a.clone()
	}
	s.Pictures = slices.Clone(s.Pictures)
	s.Slots = slices.Clone(s.Slots)
	return s
}

func (p *panel) show() { p.win.Show(); p.win.RequestFocus() }

func (p *panel) watch() {
	timer := time.NewTicker(600 * time.Millisecond)
	defer timer.Stop()
	var next time.Time
	for {
		var now time.Time
		select {
		case <-p.stop:
			return
		case now = <-timer.C:
		}
		if os.Remove(path("show")) == nil {
			fyne.Do(p.show)
		}
		if now.Before(next) {
			continue
		}
		next = now.Add(5 * time.Second)
		fyne.Do(func() {
			p.local.Text = time.Now().Format("15:04") + "   ·   Местное время"
			p.refreshColors()
		})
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
	p.data.initAlbums()
	albums := p.albumControls()
	p.current = clipped("")
	p.count = heading("Коллекция")
	p.status = clipped("")
	p.prev = widget.NewButtonWithIcon("", theme.MediaSkipPreviousIcon(), p.quick("previous"))
	p.next = widget.NewButtonWithIcon("", theme.MediaSkipNextIcon(), p.quick("next"))
	p.pause = widget.NewButton("", p.quick("pause"))
	p.local = caption(time.Now().Format("15:04") + "   ·   Местное время")
	mark := canvas.NewImageFromResource(a.Icon())
	mark.SetMinSize(fyne.NewSize(34, 34))
	mark.FillMode = canvas.ImageFillContain
	toolbar := container.NewHBox(widget.NewButtonWithIcon("Файлы", theme.MediaPhotoIcon(), func() { p.pick(false) }), widget.NewButtonWithIcon("Папка", theme.FolderOpenIcon(), func() { p.pick(true) }), widget.NewButtonWithIcon("Ссылка", theme.DownloadIcon(), p.chooseLink))
	header := container.NewBorder(nil, nil, container.NewHBox(mark, heading("WallLive"), layout.NewSpacer()), container.NewHBox(p.local, p.themeChooser(a), layout.NewSpacer(), widget.NewButton("Скрыть", p.win.Hide), widget.NewButton("Выйти", a.Quit)))
	p.preview = canvas.NewImageFromResource(fyne.NewStaticResource("landscape.svg", []byte(landscape)))
	p.preview.FillMode = canvas.ImageFillCover
	p.preview.CornerRadius = 16
	p.preview.SetMinSize(fyne.NewSize(350, 165))
	controls := container.NewHBox(p.prev, p.pause, p.next)
	player := container.NewBorder(nil, container.NewBorder(nil, nil, nil, controls, p.current), nil, nil, p.preview)
	right := p.sheet(p.settings())
	feature := container.NewBorder(nil, nil, nil, right, player)
	p.empty = container.NewCenter(container.NewVBox(heading("Добавьте первые обои"), widget.NewLabel("Перетащите изображения или папку в окно")))
	p.cells = make(map[int]*tileImage)
	p.tileSize = newTile().MinSize()
	p.grid = widget.NewGridWrap(func() int { return len(p.gallery().Pictures) }, newTile, p.tile)
	p.bar = widget.NewProgressBar()
	p.busy = widget.NewProgressBarInfinite()
	p.info = clipped("")
	p.indicator = container.NewGridWithColumns(2, p.info, container.NewStack(p.bar, p.busy))
	p.indicator.Hide()
	p.busy.Hide()
	strip := container.NewVBox(container.NewBorder(nil, nil, container.NewHBox(p.count, albums), toolbar), p.indicator)
	gallery := container.NewBorder(strip, nil, nil, nil, container.NewStack(p.grid, p.empty))
	split := container.NewVSplit(feature, gallery)
	split.Offset = .57
	p.update(p.data)
	return inset(14, container.NewBorder(header, p.status, nil, nil, split))
}

func newTile() fyne.CanvasObject {
	img := newTileImage()
	return container.NewPadded(container.NewVBox(img, clipped(""), container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("", theme.DeleteIcon(), nil), widget.NewButton("Установить", nil))))
}
func (p *panel) tile(i int, obj fyne.CanvasObject) {
	v := obj.(*fyne.Container).Objects[0].(*fyne.Container).Objects
	pic := p.gallery().Pictures[i]
	v[0].(*tileImage).bind(p, i, pic)
	v[1].(*widget.Label).SetText(pic.Name)
	buttons := v[2].(*fyne.Container).Objects
	applyButton := buttons[0].(*widget.Button)
	applyButton.OnTapped = func() { p.editAlbum("apply", pic.ID, "") }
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
				p.editAlbum("remove", pic.ID, "")
			}
		}, p.win)
		d.SetConfirmText("Удалить")
		d.SetDismissText("Отмена")
		d.Show()
	}
}

func (p *panel) update(s State) {
	p.data = s
	if p.albums != nil {
		names := s.names()
		if !slices.Equal(names, p.albums.Options) {
			p.albums.SetOptions(names)
		}
		if !slices.Contains(names, p.view) && s.Collection != "" {
			delete(p.drafts, p.view)
			p.view = ""
			p.albums.SetSelected(s.Collection)
			return
		}
	}
	n := len(s.Pictures)
	for index, cell := range p.cells {
		if index >= len(p.gallery().Pictures) {
			cell.release()
			delete(p.cells, index)
		}
	}
	p.count.SetText(fmt.Sprintf("Обои · %d", len(p.gallery().Pictures)))
	if len(p.gallery().Pictures) == 0 {
		p.empty.Show()
		p.grid.Hide()
	} else {
		p.empty.Hide()
		p.grid.Show()
	}
	if n == 0 {
		p.prev.Disable()
		p.next.Disable()
	} else {
		p.prev.Enable()
		p.next.Enable()
	}
	p.grid.Refresh()
	current := "Выберите обои из коллекции"
	var active Picture
	for _, name := range s.names() {
		a := s.album(name)
		if i := a.index(s.Current); i >= 0 {
			active = a.Pictures[i]
			current = active.Name
			break
		}
	}
	p.showCurrent(active)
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
	manual := widget.NewLabel("Выберите обои в коллекции или переключайте их из системного трея.")
	manual.Wrapping = fyne.TextWrapWord
	p.mode = widget.NewSelect([]string{"Вручную", "По таймеру", "По расписанию"}, func(s string) {
		if name := p.data.ByMode[modes[p.mode.SelectedIndex()]]; name != "" && name != p.view {
			p.albums.SetSelected(name)
		}
		interval.Hide()
		manual.Hide()
		p.rows.Hide()
		switch s {
		case "Вручную":
			manual.Show()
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
		p.command("settings", "", Settings{Collection: p.view, Mode: modes[p.mode.SelectedIndex()], Minutes: minutes, Auto: p.auto.Checked, Slots: slices.Clone(p.slots)})
	})
	save.Importance = widget.HighImportance
	scroll := container.NewVScroll(container.NewVBox(manual, interval, p.rows))
	scroll.SetMinSize(fyne.NewSize(350, 96))
	return container.NewBorder(container.NewVBox(heading("Режим смены"), p.mode), container.NewVBox(widget.NewSeparator(), p.auto, save), nil, nil, scroll)
}

func (p *panel) drawSlots() {
	p.rows.RemoveAll()
	add := widget.NewButtonWithIcon("Время", theme.ContentAddIcon(), func() { p.editSlot(len(p.slots)) })
	if len(p.slots) >= 10 || len(p.gallery().Pictures) == 0 {
		add.Disable()
	}
	p.rows.Add(container.NewBorder(nil, nil, nil, add, widget.NewLabel(fmt.Sprintf("Ежедневно · %d из 10", len(p.slots)))))
	for i, v := range p.slots {
		name := "Выберите обои"
		if j := p.gallery().index(v.ID); j >= 0 {
			name = p.gallery().Pictures[j].Name
		}
		edit := widget.NewButton(v.Time, func() { p.editSlot(i) })
		del := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() { p.slots = slices.Delete(p.slots, i, i+1); p.drawSlots() })
		p.rows.Add(container.NewBorder(nil, nil, edit, del, clipped(name)))
	}
}
func (p *panel) editSlot(i int) {
	pics := p.gallery().Pictures
	clock := maskedClock()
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
		choice.SetSelectedIndex(p.gallery().index(p.slots[i].ID))
	}
	clock.Validator = func(value string) error { return validateClock(value, p.slots, i) }
	clock.Validate()
	d := dialog.NewForm("Ежедневная смена", "Готово", "Отмена", []*widget.FormItem{widget.NewFormItem("Время", clock), widget.NewFormItem("Обои", choice)}, func(ok bool) {
		if !ok || clock.Validate() != nil || choice.SelectedIndex() < 0 {
			return
		}
		v := Slot{clock.Text, pics[choice.SelectedIndex()].ID}
		if i < len(p.slots) {
			p.slots[i] = v
		} else {
			p.slots = append(p.slots, v)
		}
		slices.SortFunc(p.slots, func(a, b Slot) int { return strings.Compare(a.Time, b.Time) })
		p.drawSlots()
	}, p.win)
	d.Resize(fyne.NewSize(465, 230))
	d.Show()
}
