package main

import (
	"fyne.io/fyne/v2/widget"
	"strings"
)

// Accept partial 24-hour times while editing. Only complete times can be saved.
func maskClock(text, previous string) (string, bool) {
	if strings.HasSuffix(previous, ":") && text == strings.TrimSuffix(previous, ":") {
		return text, true
	}
	digits := strings.ReplaceAll(text, ":", "")
	if len(digits) > 4 || strings.Count(text, ":") > 1 {
		return previous, false
	}
	if i := strings.IndexByte(text, ':'); i >= 0 && i != 2 && len(text) >= len(previous) {
		return previous, false
	}
	for i, c := range digits {
		if c < '0' || c > '9' || i == 0 && c > '2' || i == 1 && digits[0] == '2' && c > '3' || i == 2 && c > '5' {
			return previous, false
		}
	}
	if len(digits) >= 2 {
		return digits[:2] + ":" + digits[2:], true
	}
	return digits, true
}
func maskedClock() *widget.Entry {
	e := widget.NewEntry()
	e.SetPlaceHolder("ЧЧ:ММ")
	last := ""
	updating := false
	e.OnChanged = func(text string) {
		if updating {
			return
		}
		result, ok := maskClock(text, last)
		pos := e.CursorColumn
		if !ok {
			pos = max(0, pos-(len(text)-len(last)))
		} else if len(result) > len(text) && pos >= 2 {
			pos++
		}
		last = result
		if text == result {
			return
		}
		updating = true
		e.SetText(result)
		e.CursorColumn = min(pos, len(result))
		e.Refresh()
		updating = false
	}
	return e
}
