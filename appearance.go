package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"image/color"
	"slices"
)

type paperTheme struct {
	fyne.Theme
	mode string
}

var ink = color.NRGBA{29, 54, 51, 255}
var pine = color.NRGBA{18, 105, 87, 255}

func (t paperTheme) Color(name fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	if t.mode == "dark" || t.mode != "light" && v == theme.VariantDark {
		switch name {
		case theme.ColorNameBackground:
			return color.NRGBA{19, 27, 29, 255}
		case theme.ColorNameForeground:
			return color.NRGBA{229, 239, 235, 255}
		case theme.ColorNamePrimary:
			return color.NRGBA{114, 221, 186, 255}
		case theme.ColorNameForegroundOnPrimary:
			return ink
		case theme.ColorNameButton:
			return color.NRGBA{43, 62, 61, 255}
		case theme.ColorNameInputBackground:
			return color.NRGBA{23, 34, 35, 255}
		case theme.ColorNameInputBorder:
			return color.NRGBA{69, 91, 88, 255}
		case theme.ColorNameFocus, theme.ColorNameSelection:
			return color.NRGBA{127, 234, 201, 60}
		case theme.ColorNameHeaderBackground:
			return color.NRGBA{30, 43, 44, 255}
		}
		return t.Theme.Color(name, theme.VariantDark)
	}
	switch name {
	case theme.ColorNameHeaderBackground:
		return color.White
	case theme.ColorNameBackground:
		return color.NRGBA{244, 245, 239, 255}
	case theme.ColorNameForeground:
		return ink
	case theme.ColorNameButton:
		return color.NRGBA{225, 235, 227, 255}
	case theme.ColorNamePrimary:
		return pine
	case theme.ColorNameForegroundOnPrimary:
		return color.White
	case theme.ColorNameInputBackground:
		return color.NRGBA{248, 250, 247, 255}
	case theme.ColorNameInputBorder:
		return color.NRGBA{211, 222, 215, 255}
	case theme.ColorNameFocus, theme.ColorNameSelection:
		return color.NRGBA{18, 105, 87, 54}
	}
	return t.Theme.Color(name, theme.VariantLight)
}
func (t paperTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameHeadingText:
		return 20
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 10
	case theme.SizeNamePadding:
		return 6
	}
	return t.Theme.Size(n)
}

func inset(n float32, o fyne.CanvasObject) fyne.CanvasObject {
	return container.New(layout.NewCustomPaddedLayout(n, n, n, n), o)
}

const landscape = `<svg xmlns="http://www.w3.org/2000/svg" width="1000" height="450" viewBox="0 0 1000 450">
<rect width="1000" height="450" fill="#f3dec2"/>
<circle cx="727" cy="147" r="79" fill="#eb9257"/>
<path d="M0 245 Q140 110 288 203 T565 172 Q680 105 788 217 T1000 158 V450 H0Z" fill="#a8bfac"/>
<path d="M0 167 Q195 197 370 318 T770 264 Q925 192 1000 212 V450H0Z" fill="#56887c"/>
<path d="M0 349 Q130 219 446 341 T1000 288 V450H0Z" fill="#28594f"/>
<path d="M0 392 Q215 285 519 410 T1000 316 V450H0Z" fill="#163f3c"/>
</svg>`

func (p *panel) themeChooser(a fyne.App) fyne.CanvasObject {
	keys := []string{"system", "light", "dark"}
	selectTheme := widget.NewSelect([]string{"Системная", "Светлая", "Тёмная"}, nil)
	selectTheme.SetSelectedIndex(max(0, slices.Index(keys, p.data.Theme)))
	selectTheme.OnChanged = func(string) {
		mode := keys[selectTheme.SelectedIndex()]
		a.Settings().SetTheme(paperTheme{theme.DefaultTheme(), mode})
		p.refreshColors()
		go func() {
			mu.Lock()
			defer mu.Unlock()
			state.Theme = mode
			if err := save(); err != nil {
				p.publish(err)
			}
		}()
	}
	return container.NewHBox(widget.NewLabel("Тема"), selectTheme)
}
func (p *panel) sheet(o fyne.CanvasObject) fyne.CanvasObject {
	p.card = canvas.NewRectangle(color.White)
	p.card.CornerRadius = 18
	p.refreshColors()
	return container.NewStack(p.card, inset(14, o))
}
func (p *panel) refreshColors() {
	settings := fyne.CurrentApp().Settings()
	t, v := settings.Theme(), settings.ThemeVariant()
	p.card.FillColor = t.Color(theme.ColorNameHeaderBackground, v)
	p.card.Refresh()
	p.local.Color = t.Color(theme.ColorNamePrimary, v)
	p.local.Refresh()
}
func caption(s string) *canvas.Text {
	c := canvas.NewText(s, pine)
	c.TextSize = 12
	c.TextStyle.Bold = true
	return c
}
