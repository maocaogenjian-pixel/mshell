package ui

import (
	"bytes"
	"io"
	"log"
	"math"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/language"
)

// Command bar captions share an optical centre. Font line boxes include
// different amounts of whitespace above Chinese and Latin glyphs, so centring
// those boxes alone leaves the visible captions at different heights.
type commandBarButton struct{ widget.Button }

func newCommandBarButton(text string, icon fyne.Resource, tapped func()) *commandBarButton {
	b := &commandBarButton{}
	b.Text, b.Icon, b.OnTapped = text, icon, tapped
	b.ExtendBaseWidget(b)
	return b
}

func (b *commandBarButton) CreateRenderer() fyne.WidgetRenderer {
	return &commandBarRenderer{WidgetRenderer: b.Button.CreateRenderer(), owner: b}
}

type commandBarLabel struct{ widget.Label }

func newCommandBarLabel(text string) *commandBarLabel {
	l := &commandBarLabel{}
	l.Text, l.TextStyle = text, fyne.TextStyle{Bold: true}
	l.ExtendBaseWidget(l)
	return l
}

func (l *commandBarLabel) CreateRenderer() fyne.WidgetRenderer {
	return &commandBarRenderer{WidgetRenderer: l.Label.CreateRenderer(), owner: l}
}

type commandBarRenderer struct {
	fyne.WidgetRenderer
	owner fyne.Widget
}

func (r *commandBarRenderer) Layout(size fyne.Size) {
	r.WidgetRenderer.Layout(size)
	r.alignText(size)
}

func (r *commandBarRenderer) Refresh() {
	r.WidgetRenderer.Refresh()
	r.Layout(r.owner.Size())
}

func (r *commandBarRenderer) alignText(size fyne.Size) {
	for _, object := range r.Objects() {
		text, ok := object.(*widget.RichText)
		if !ok || len(text.Segments) != 1 {
			continue
		}
		segment, ok := text.Segments[0].(*widget.TextSegment)
		if !ok {
			continue
		}
		th := text.Theme()
		name := segment.Style.SizeName
		if name == "" {
			name = theme.SizeNameText
		}
		textSize := th.Size(name)
		inkCentre, ok := commandTextInkCentre(segment.Text, textSize, th.Font(segment.Style.TextStyle))
		if !ok {
			continue
		}
		line := fyne.MeasureText(segment.Text, textSize, segment.Style.TextStyle)
		inset := (text.MinSize().Height - line.Height) / 2
		text.Move(fyne.NewPos(text.Position().X, size.Height/2-inset-inkCentre))
	}
}

var commandFonts = struct {
	sync.Mutex
	faces  map[fyne.Resource]*font.Face
	system *fontscan.FontMap
	loaded bool
}{faces: make(map[fyne.Resource]*font.Face)}

func commandTextInkCentre(text string, size float32, source fyne.Resource) (float32, bool) {
	commandFonts.Lock()
	defer commandFonts.Unlock()
	face := commandFonts.faces[source]
	if face == nil {
		if source == nil {
			return 0, false
		}
		var err error
		face, err = font.ParseTTF(bytes.NewReader(source.Content()))
		if err != nil {
			return 0, false
		}
		commandFonts.faces[source] = face
	}
	ascent, top, bottom := float32(0), float32(math.Inf(-1)), float32(math.Inf(1))
	for _, character := range text {
		glyphFace := face
		glyph, found := glyphFace.NominalGlyph(character)
		if !found {
			if !commandFonts.loaded {
				commandFonts.loaded = true
				commandFonts.system = fontscan.NewFontMap(log.New(io.Discard, "", 0))
				if err := commandFonts.system.UseSystemFonts(""); err != nil {
					commandFonts.system = nil
				}
			}
			if commandFonts.system == nil {
				return 0, false
			}
			// Fyne resolves missing glyphs with the default font aspect, even
			// when the primary Latin face is bold.
			commandFonts.system.SetQuery(fontscan.Query{Families: []string{fontscan.SansSerif}})
			commandFonts.system.SetScript(language.LookupScript(character))
			glyphFace = commandFonts.system.ResolveFace(character)
			if glyphFace == nil {
				return 0, false
			}
			glyph, found = glyphFace.NominalGlyph(character)
			if !found {
				return 0, false
			}
		}
		scale := size / float32(glyphFace.Upem())
		if extents, ok := glyphFace.FontHExtents(); ok {
			ascent = max(ascent, extents.Ascender*scale)
		}
		if extents, ok := glyphFace.GlyphExtents(glyph); ok && extents.Height != 0 {
			top = max(top, extents.YBearing*scale)
			bottom = min(bottom, (extents.YBearing+extents.Height)*scale)
		}
	}
	if math.IsInf(float64(top), 0) {
		return 0, false
	}
	return ascent - (top+bottom)/2, true
}
