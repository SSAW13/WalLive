package main

import (
	"fmt"
	"github.com/rymdport/portal/filechooser"
	"strings"
)

func systemFiles(folder bool) ([]string, error) {
	opts := &filechooser.OpenFileOptions{Directory: folder, Multiple: !folder, AcceptLabel: "Добавить"}
	title := "Выберите папку с обоями"
	if !folder {
		title = "Выберите обои"
		filter := &filechooser.Filter{Name: "Изображения"}
		for _, ext := range extensions {
			pattern := "*."
			for _, letter := range ext[1:] {
				pattern += "[" + string(letter) + strings.ToUpper(string(letter)) + "]"
			}
			filter.Rules = append(filter.Rules, filechooser.Rule{Type: filechooser.GlobPattern, Pattern: pattern})
		}
		opts.Filters = []*filechooser.Filter{filter}
	}
	uris, err := filechooser.OpenFile("", title, opts)
	if err != nil {
		return fallbackPicker(folder)
	}
	// The portal library already unescapes the URI, including spaces and '#'.
	for i, u := range uris {
		if !strings.HasPrefix(u, "file:///") {
			return nil, fmt.Errorf("Выберите локальный файл или папку")
		}
		uris[i] = strings.TrimPrefix(u, "file://")
	}
	return uris, nil
}
