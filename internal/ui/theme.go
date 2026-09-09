package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

var (
	statusIdleColor         = color.NRGBA{R: 100, G: 116, B: 139, A: 255}
	statusConnectedColor    = color.NRGBA{R: 34, G: 197, B: 94, A: 255}
	statusConnectingColor   = color.NRGBA{R: 245, G: 158, B: 11, A: 255}
	statusErrorColor        = color.NRGBA{R: 239, G: 68, B: 68, A: 255}
	terminalBackgroundColor = color.NRGBA{R: 43, G: 47, B: 54, A: 255}
	terminalForegroundColor = color.NRGBA{R: 226, G: 232, B: 240, A: 255}
)

type appTheme struct {
	fyne.Theme
}

func newAppTheme() fyne.Theme {
	return &appTheme{Theme: theme.LightTheme()}
}

func (t *appTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return color.NRGBA{R: 37, G: 99, B: 235, A: 255}
	case theme.ColorNameBackground:
		return color.NRGBA{R: 248, G: 250, B: 252, A: 255}
	case theme.ColorNameInputBackground:
		return color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	case theme.ColorNameInputBorder:
		return color.NRGBA{R: 203, G: 213, B: 225, A: 255}
	}
	return t.Theme.Color(name, theme.VariantLight)
}
