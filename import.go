package main

import (
	"errors"
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"github.com/ncruces/zenity"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var extensions = []string{".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp", ".svg"}

func (p *panel) chooseLink() {
	entry := widget.NewEntry()
	entry.SetPlaceHolder("https://…")
	d := dialog.NewForm("Прямая ссылка на изображение", "Загрузить", "Отмена", []*widget.FormItem{widget.NewFormItem("URL", entry)}, func(ok bool) {
		if ok && strings.TrimSpace(entry.Text) != "" {
			p.load(nil, strings.TrimSpace(entry.Text))
		}
	}, p.win)
	d.Resize(fyne.NewSize(480, 180))
	d.Show()
}

// Uses IFileOpenDialog on Windows and the desktop dialog utility on Linux
// when the XDG portal is unavailable.
func fallbackPicker(folder bool) ([]string, error) {
	if folder {
		file, e := zenity.SelectFile(zenity.Title("Выберите папку с обоями"), zenity.Directory())
		if e != nil {
			return nil, e
		}
		return []string{file}, nil
	}
	patterns := make([]string, len(extensions))
	for i, ext := range extensions {
		patterns[i] = "*" + ext
	}
	return zenity.SelectFileMultiple(zenity.Title("Выберите обои"), zenity.FileFilter{Name: "Изображения", Patterns: patterns, CaseFold: true})
}

func (p *panel) pick(folder bool) {
	if p.picking || p.importing {
		return
	}
	p.picking = true
	go func() {
		files, e := systemFiles(folder)
		fyne.Do(func() {
			p.picking = false
			if errors.Is(e, zenity.ErrCanceled) {
				return
			}
			if e != nil {
				dialog.ShowError(e, p.win)
				return
			}
			if len(files) > 0 {
				p.load(files, "")
			}
		})
	}()
}

func (p *panel) progress(text string, value float64) {
	p.info.SetText(text)
	if value < 0 {
		p.bar.Hide()
		p.busy.Show()
	} else {
		p.busy.Hide()
		p.bar.SetValue(value)
		p.bar.Show()
	}
}

func (p *panel) load(files []string, link string) {
	if p.importing {
		return
	}
	p.importing = true
	albumName := p.view
	p.progress("Поиск изображений…", -1)
	p.indicator.Show()
	go func() {
		count, failed := 0, 0
		var first error
		record := func(e error) {
			if e != nil {
				failed++
				if first == nil {
					first = e
				}
			}
		}
		add := func(pic Picture, e error) {
			if e != nil {
				record(e)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			a := state.album(albumName)
			if a.index(pic.ID) < 0 {
				a.Pictures = append(a.Pictures, pic)
				state.put(albumName, a)
				if err := save(); err != nil {
					record(err)
				} else {
					count++
				}
			}
		}
		var last time.Time
		report := func(text string, value float64) {
			if time.Since(last) < 60*time.Millisecond {
				return
			}
			last = time.Now()
			fyne.Do(func() { p.progress(text, value) })
		}
		if link != "" {
			report("Подключение…", -1)
			last = time.Time{}
			add(readWithProgress(nil, "", link, func(done, total int64) {
				if done < 0 {
					fyne.Do(func() { p.progress("Обработка изображения…", -1) })
					return
				}
				ratio := -1.0
				if total > 0 {
					ratio = float64(done) / float64(total)
				}
				report(fmt.Sprintf("Загружено %.1f МиБ", float64(done)/(1<<20)), ratio)
			}))
		}
		var paths []string
		for _, root := range files {
			record(filepath.WalkDir(root, func(file string, d fs.DirEntry, e error) error {
				if e != nil {
					record(e)
					return nil
				}
				if d.Type().IsRegular() && slices.Contains(extensions, strings.ToLower(filepath.Ext(file))) {
					paths = append(paths, file)
				}
				return nil
			}))
		}
		for i, file := range paths {
			msg := fmt.Sprintf("%d из %d  ·  %s", i+1, len(paths), filepath.Base(file))
			if len(paths) == 1 {
				report(msg, -1)
			} else {
				report(msg, float64(i)/float64(len(paths)))
			}
			f, e := os.Open(file)
			if e != nil {
				record(e)
				continue
			}
			add(readPicture(f, file, ""))
			f.Close()
		}
		mu.Lock()
		state.Message = fmt.Sprintf("Добавлено изображений: %d · Ошибок: %d", count, failed)
		if link == "" && len(paths) == 0 && failed == 0 {
			state.Message = "Подходящих изображений не найдено"
		}
		p.publish(first)
		mu.Unlock()
		fyne.Do(func() {
			p.importing = false
			p.progress("Импорт завершён", 1)
			time.AfterFunc(400*time.Millisecond, func() {
				fyne.Do(func() {
					if !p.importing {
						p.indicator.Hide()
					}
				})
			})
		})
	}()
}
