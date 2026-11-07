package ui

import (
	"image/color"
	"image/png"
	"math"
	"os"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
)

// Measure the rendered ink, rather than just widget rectangles: Chinese fallback
// fonts and Latin captions can have identical line boxes but different centres.
func TestCommandBarCaptionsShareVisualCentre(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	app.Settings().SetTheme(newAppTheme())
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()
	defer a.closeSession()
	a.quickCommands[len(a.quickCommands)-1].Name = "清除"
	a.refreshQuickCommands()
	panel := a.terminalCard.Content.(*fyne.Container)
	bar := panel.Layout.(*terminalPanelLayout).bottom
	w.SetContent(bar)
	var controls []fyne.Widget
	var collect func(fyne.CanvasObject)
	collect = func(object fyne.CanvasObject) {
		switch object := object.(type) {
		case *quickCommandButton:
			if _, ok := commandTextInkCentre(object.Text, 14, object.Theme().Font(fyne.TextStyle{Bold: true})); ok {
				controls = append(controls, object)
			}
		case *commandBarButton:
			if _, ok := commandTextInkCentre(object.Text, 14, object.Theme().Font(fyne.TextStyle{Bold: true})); ok {
				controls = append(controls, object)
			}
		case *commandBarLabel:
			if _, ok := commandTextInkCentre(object.Text, 14, object.Theme().Font(fyne.TextStyle{Bold: true})); ok {
				controls = append(controls, object)
			}
		case *fyne.Container:
			for _, child := range object.Objects {
				collect(child)
			}
		case *container.Scroll:
			collect(object.Content)
		}
	}
	collect(bar)
	if len(controls) < 4 {
		t.Fatal("missing command controls")
	}
	for _, height := range []float32{60, 80, 60} {
		w.Resize(fyne.NewSize(1100, height))
		bar.Refresh()
		img := w.Canvas().Capture()
		for _, control := range controls {
			p := app.Driver().AbsolutePositionForObject(control)
			low, high := img.Bounds().Max.Y, -1
			for x := int(p.X); x < int(p.X+control.Size().Width); x++ {
				for y := int(p.Y); y < int(p.Y+control.Size().Height); y++ {
					c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
					if c.R < 160 && c.G < 160 && c.B < 160 {
						low = min(low, y)
						high = max(high, y)
					}
				}
			}
			if high < low {
				t.Fatalf("%T has no visible caption", control)
			}
			got := float32(low+high) / 2
			want := p.Y + control.Size().Height/2
			if math.Abs(float64(got-want)) > 1.25 {
				t.Fatalf("%T ink centre=%v, bar centre=%v", control, got, want)
			}
		}
	}
	if path := os.Getenv("MSHELL_COMMAND_BAR_PREVIEW"); path != "" {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, w.Canvas().Capture()); err != nil {
			t.Fatal(err)
		}
	}
}
