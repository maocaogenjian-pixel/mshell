package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
)

var (
	statusIdleColor         = color.NRGBA{R: 100, G: 116, B: 139, A: 255}
	statusConnectedColor    = color.NRGBA{R: 34, G: 197, B: 94, A: 255}
	statusConnectingColor   = color.NRGBA{R: 245, G: 158, B: 11, A: 255}
	statusErrorColor        = color.NRGBA{R: 239, G: 68, B: 68, A: 255}
	terminalBackgroundColor = color.NRGBA{R: 43, G: 47, B: 54, A: 255}
	terminalForegroundColor = color.NRGBA{R: 226, G: 232, B: 240, A: 255}
	terminalDirectoryColor  = color.NRGBA{R: 53, G: 187, B: 199, A: 255}
	terminalCursorColor     = color.NRGBA{R: 96, G: 165, B: 250, A: 255}
	terminalCursorHidden    = color.NRGBA{R: 96, G: 165, B: 250, A: 0}
	terminalANSIColors      = [...]color.Color{
		terminalForegroundColor,
		color.NRGBA{R: 31, G: 41, B: 55, A: 255},
		color.NRGBA{R: 248, G: 113, B: 113, A: 255},
		color.NRGBA{R: 74, G: 222, B: 128, A: 255},
		color.NRGBA{R: 250, G: 204, B: 21, A: 255},
		color.NRGBA{R: 96, G: 165, B: 250, A: 255},
		color.NRGBA{R: 216, G: 180, B: 254, A: 255},
		color.NRGBA{R: 34, G: 211, B: 238, A: 255},
		color.NRGBA{R: 229, G: 231, B: 235, A: 255},
		color.NRGBA{R: 107, G: 114, B: 128, A: 255},
		color.NRGBA{R: 252, G: 165, B: 165, A: 255},
		color.NRGBA{R: 134, G: 239, B: 172, A: 255},
		color.NRGBA{R: 253, G: 224, B: 71, A: 255},
		color.NRGBA{R: 147, G: 197, B: 253, A: 255},
		color.NRGBA{R: 233, G: 213, B: 255, A: 255},
		color.NRGBA{R: 103, G: 232, B: 249, A: 255},
		color.NRGBA{R: 255, G: 255, B: 255, A: 255},
	}
)

func terminalANSIColor(index uint16) color.Color {
	if int(index) < len(terminalANSIColors) {
		return terminalANSIColors[index]
	}
	if index > 256 {
		return terminalForegroundColor
	}
	value := int(index) - 1
	if value >= 232 {
		shade := uint8(8 + (value-232)*10)
		return color.NRGBA{R: shade, G: shade, B: shade, A: 255}
	}
	cube := value - 16
	levels := [...]uint8{0, 95, 135, 175, 215, 255}
	return color.NRGBA{R: levels[cube/36], G: levels[cube/6%6], B: levels[cube%6], A: 255}
}

func terminalRGBColor(value uint32) color.Color {
	return color.NRGBA{R: uint8(value >> 16), G: uint8(value >> 8), B: uint8(value), A: 255}
}

// Fyne's Select uses an input background but does not draw the input-border
// theme color. Overlaying a non-interactive stroke keeps it visually aligned
// with Entry and PasswordEntry fields.
func borderedInput(input fyne.CanvasObject) fyne.CanvasObject {
	border := canvas.NewRectangle(color.Transparent)
	border.StrokeColor = color.NRGBA{R: 148, G: 163, B: 184, A: 255}
	border.StrokeWidth = 1
	border.CornerRadius = 5
	return container.NewStack(input, border)
}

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
