package main

import (
	"errors"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"slices"
	"strings"
	"time"
)

const initialAlbum = "Основная"

type Album struct {
	Pictures []Picture
	Slots    []Slot
}

func (a Album) clone() Album { return Album{slices.Clone(a.Pictures), slices.Clone(a.Slots)} }
func (a Album) index(id string) int {
	return slices.IndexFunc(a.Pictures, func(pic Picture) bool { return pic.ID == id })
}
func (s *State) initAlbums() {
	if s.Collection == "" {
		s.Collection = initialAlbum
	}
	if s.Others == nil {
		s.Others = map[string]Album{}
	}
	if s.ByMode == nil {
		s.ByMode = map[string]string{}
	}
	s.ByMode[s.Mode] = s.Collection
}
func (s State) album(name string) Album {
	if name == s.Collection {
		return Album{s.Pictures, s.Slots}
	}
	return s.Others[name]
}
func (s *State) put(name string, a Album) {
	if name == s.Collection {
		s.Pictures, s.Slots = a.Pictures, a.Slots
	} else {
		s.Others[name] = a
	}
}
func (s State) names() []string {
	names := []string{s.Collection}
	for key := range s.Others {
		names = append(names, key)
	}
	slices.Sort(names)
	return names
}

// Keep the active album in the original Pictures/Slots fields for old profiles.
func (s *State) activate(name string) {
	if name == s.Collection {
		return
	}
	next := s.Others[name]
	s.Others[s.Collection] = Album{s.Pictures, s.Slots}
	delete(s.Others, name)
	s.Collection = name
	s.Pictures = next.Pictures
	s.Slots = next.Slots
	s.Next = 0
	s.Last = ""
}
func (a Album) move(id, target string) error {
	i, j := a.index(id), a.index(target)
	if i < 0 || j < 0 {
		return errors.New("Обои больше не в коллекции")
	}
	pic := a.Pictures[i]
	if i < j {
		copy(a.Pictures[i:j], a.Pictures[i+1:j+1])
	} else {
		copy(a.Pictures[j+1:i+1], a.Pictures[j:i])
	}
	a.Pictures[j] = pic
	return nil
}
func (p *panel) gallery() Album { return p.data.album(p.view) }
func (p *panel) selectAlbum(name string) {
	if name == "" {
		return
	}
	if p.view != "" {
		p.drafts[p.view] = slices.Clone(p.slots)
	}
	p.view = name
	p.slots = slices.Clone(p.gallery().Slots)
	if draft, ok := p.drafts[name]; ok {
		p.slots = draft
	}
	if p.grid != nil {
		p.grid.ScrollToTop()
		p.update(p.data)
	}
}
func (p *panel) albumControls() fyne.CanvasObject {
	p.drafts = map[string][]Slot{}
	p.view = p.data.Collection
	p.albums = widget.NewSelect(p.data.names(), p.selectAlbum)
	p.albums.SetSelected(p.view)
	add := widget.NewButtonWithIcon("", theme.ContentAddIcon(), func() {
		name := widget.NewEntry()
		name.SetPlaceHolder("Например, «Утро»")
		name.Validator = func(s string) error {
			s = strings.TrimSpace(s)
			if len([]rune(s)) > 24 || s == "" {
				return errors.New("Введите от 1 до 24 символов")
			}
			if slices.Contains(p.data.names(), s) {
				return errors.New("Название уже занято")
			}
			return nil
		}
		duplicate := widget.NewCheck("Добавить обои из текущей коллекции", nil)
		d := dialog.NewForm("Новая коллекция", "Создать", "Отмена", []*widget.FormItem{widget.NewFormItem("Название", name), widget.NewFormItem("", duplicate)}, func(ok bool) {
			if !ok || name.Validate() != nil {
				return
			}
			key, from, copyPics := strings.TrimSpace(name.Text), p.view, duplicate.Checked
			go func() {
				mu.Lock()
				defer mu.Unlock()
				if slices.Contains(state.names(), key) {
					return
				}
				a := Album{}
				if copyPics {
					a.Pictures = slices.Clone(state.album(from).Pictures)
				}
				state.put(key, a)
				state.Message = "Выберите режим и сохраните настройки для этой коллекции"
				p.publish(save())
				fyne.Do(func() { p.albums.SetSelected(key) })
			}()
		}, p.win)
		d.Resize(fyne.NewSize(480, 220))
		d.Show()
	})
	del := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
		key := p.view
		if key == p.data.Collection || p.importing {
			dialog.ShowInformation("Коллекция используется", "Сначала сохраните другую коллекцию для текущего режима и дождитесь завершения импорта.", p.win)
			return
		}
		dialog.ShowConfirm("Удалить коллекцию?", key+" · Оригиналы останутся на месте.", func(ok bool) {
			if !ok {
				return
			}
			go func() {
				mu.Lock()
				defer mu.Unlock()
				if state.Collection == key {
					return
				}
				delete(state.Others, key)
				for mode, name := range state.ByMode {
					if name == key {
						delete(state.ByMode, mode)
					}
				}
				p.publish(save())
			}()
		}, p.win)
	})
	return container.NewHBox(p.albums, add, del)
}

func (p *panel) editAlbum(command, id, target string) {
	key := p.view
	go func() {
		mu.Lock()
		defer mu.Unlock()
		if !slices.Contains(state.names(), key) {
			return
		}
		a := state.album(key)
		switch command {
		case "move":
			if err := a.move(id, target); err != nil {
				p.publish(err)
				return
			}
			state.Message = "Порядок сохранён"
		case "remove":
			i := a.index(id)
			if i < 0 {
				return
			}
			for _, slot := range a.Slots {
				if slot.ID == id {
					p.publish(errors.New("Сначала уберите обои из расписания и сохраните настройки"))
					return
				}
			}
			a.Pictures = slices.Delete(a.Pictures, i, i+1)
			if key == state.Collection && len(a.Pictures) == 0 {
				state.Mode = "off"
				state.Paused = false
				state.ByMode["off"] = key
			}
			state.Message = "Удалено из коллекции"
		case "apply":
			i := a.index(id)
			if i < 0 {
				return
			}
			if e := applyPicture(a.Pictures[i], time.Now()); e != nil {
				p.publish(e)
				return
			}
		}
		state.put(key, a)
		p.publish(save())
	}()
}
