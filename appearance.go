package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"image/color"
)

type paperTheme struct{ fyne.Theme }

var ink = color.NRGBA{29, 54, 51, 255}
var pine = color.NRGBA{18, 105, 87, 255}

func (t paperTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch name {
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
func sheet(o fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(color.White)
	bg.CornerRadius = 18
	return container.NewStack(bg, inset(14, o))
}
func caption(s string) *canvas.Text {
	c := canvas.NewText(s, pine)
	c.TextSize = 12
	c.TextStyle.Bold = true
	return c
}

const landscape = `<svg xmlns="http://www.w3.org/2000/svg" width="1000" height="450" viewBox="0 0 1000 450">
<rect width="1000" height="450" fill="#f3dec2"/>
<circle cx="727" cy="147" r="79" fill="#eb9257"/>
<path d="M0 245 Q140 110 288 203 T565 172 Q680 105 788 217 T1000 158 V450 H0Z" fill="#a8bfac"/>
<path d="M0 167 Q195 197 370 318 T770 264 Q925 192 1000 212 V450H0Z" fill="#56887c"/>
<path d="M0 349 Q130 219 446 341 T1000 288 V450H0Z" fill="#28594f"/>
<path d="M0 392 Q215 285 519 410 T1000 316 V450H0Z" fill="#163f3c"/>
</svg>`
