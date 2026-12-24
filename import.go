package main

import (
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var extensions = []string{".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp", ".svg"}

func (p *panel) chooseFile() {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, e error) {
		if e != nil {
			dialog.ShowError(e, p.win)
			return
		}
		if r != nil {
			defer r.Close()
			p.load([]string{r.URI().Path()}, "")
		}
	}, p.win)
	d.SetFilter(storage.NewExtensionFileFilter(extensions))
	d.SetConfirmText("Добавить")
	d.SetDismissText("Отмена")
	d.Show()
}
func (p *panel) chooseFolder() {
	d := dialog.NewFolderOpen(func(u fyne.ListableURI, e error) {
		if e != nil {
			dialog.ShowError(e, p.win)
			return
		}
		if u != nil {
			p.load([]string{u.Path()}, "")
		}
	}, p.win)
	d.SetConfirmText("Добавить папку")
	d.SetDismissText("Отмена")
	d.Show()
}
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

func (p *panel) load(files []string, link string) {
	if p.importing {
		return
	}
	p.importing = true
	p.status.SetText("Импорт изображений…")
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
			if state.index(pic.ID) < 0 {
				record(addPicture(pic))
				count++
			}
		}
		if link != "" {
			add(readPicture(nil, "", link))
		}
		for _, root := range files {
			record(filepath.WalkDir(root, func(file string, d fs.DirEntry, e error) error {
				if e != nil {
					record(e)
					return nil
				}
				if !d.Type().IsRegular() || !slices.Contains(extensions, strings.ToLower(filepath.Ext(file))) {
					return nil
				}
				f, e := os.Open(file)
				if e != nil {
					record(e)
					return nil
				}
				defer f.Close()
				add(readPicture(f, file, ""))
				return nil
			}))
		}
		mu.Lock()
		state.Message = fmt.Sprintf("Добавлено изображений: %d · Ошибок: %d", count, failed)
		p.publish(first)
		mu.Unlock()
		fyne.Do(func() { p.importing = false })
	}()
}
