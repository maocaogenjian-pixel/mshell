package ui

import (
	"strings"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// interactiveTerminal adds keyboard focus and terminal key translation to
// TextGrid while retaining its scrolling and rendering behaviour.
type interactiveTerminal struct {
	widget.TextGrid
	onInput  func([]byte)
	onResize func(fyne.Size)
	onEscape func() bool
}

func newInteractiveTerminal(onInput func([]byte)) *interactiveTerminal {
	terminal := &interactiveTerminal{onInput: onInput}
	terminal.Scroll = fyne.ScrollBoth
	terminal.ExtendBaseWidget(terminal)
	terminal.SetText("")
	return terminal
}

func (t *interactiveTerminal) AcceptsTab() bool { return true }

func (t *interactiveTerminal) FocusGained() {}

func (t *interactiveTerminal) FocusLost() {}

func (t *interactiveTerminal) Resize(size fyne.Size) {
	t.TextGrid.Resize(size)
	if t.onResize != nil {
		t.onResize(size)
	}
}

func (t *interactiveTerminal) Tapped(_ *fyne.PointEvent) {
	if canvas := fyne.CurrentApp().Driver().CanvasForObject(t); canvas != nil {
		canvas.Focus(t)
	}
}

func (t *interactiveTerminal) TypedRune(value rune) {
	buffer := make([]byte, utf8.RuneLen(value))
	utf8.EncodeRune(buffer, value)
	t.send(buffer)
}

func (t *interactiveTerminal) TypedKey(event *fyne.KeyEvent) {
	if event.Name == fyne.KeyEscape && t.onEscape != nil && t.onEscape() {
		return
	}
	sequences := map[fyne.KeyName]string{
		fyne.KeyReturn:    "\r",
		fyne.KeyEnter:     "\r",
		fyne.KeyBackspace: "\x7f",
		fyne.KeyTab:       "\t",
		fyne.KeyEscape:    "\x1b",
		fyne.KeyUp:        "\x1b[A",
		fyne.KeyDown:      "\x1b[B",
		fyne.KeyRight:     "\x1b[C",
		fyne.KeyLeft:      "\x1b[D",
		fyne.KeyHome:      "\x1b[H",
		fyne.KeyEnd:       "\x1b[F",
		fyne.KeyDelete:    "\x1b[3~",
		fyne.KeyInsert:    "\x1b[2~",
		fyne.KeyPageUp:    "\x1b[5~",
		fyne.KeyPageDown:  "\x1b[6~",
		fyne.KeyF1:        "\x1bOP",
		fyne.KeyF2:        "\x1bOQ",
		fyne.KeyF3:        "\x1bOR",
		fyne.KeyF4:        "\x1bOS",
		fyne.KeyF5:        "\x1b[15~",
		fyne.KeyF6:        "\x1b[17~",
		fyne.KeyF7:        "\x1b[18~",
		fyne.KeyF8:        "\x1b[19~",
		fyne.KeyF9:        "\x1b[20~",
		fyne.KeyF10:       "\x1b[21~",
		fyne.KeyF11:       "\x1b[23~",
		fyne.KeyF12:       "\x1b[24~",
	}
	if sequence, ok := sequences[event.Name]; ok {
		t.send([]byte(sequence))
	}
}

func (t *interactiveTerminal) TypedShortcut(shortcut fyne.Shortcut) {
	if paste, ok := shortcut.(*fyne.ShortcutPaste); ok {
		t.send([]byte(paste.Clipboard.Content()))
		return
	}
	keyboard, ok := shortcut.(fyne.KeyboardShortcut)
	if !ok {
		return
	}
	if sequence := modifiedKeySequence(keyboard.Key(), keyboard.Mod()); sequence != "" {
		t.send([]byte(sequence))
	}
}

func modifiedKeySequence(key fyne.KeyName, modifiers fyne.KeyModifier) string {
	if key == fyne.KeyTab && modifiers&fyne.KeyModifierShift != 0 {
		return "\x1b[Z"
	}
	// Some desktop drivers deliver Shift+letter as a shortcut instead of a
	// TypedRune event. Linux top expects uppercase P/M for CPU/memory sorting.
	if modifiers == fyne.KeyModifierShift {
		switch key {
		case fyne.KeyP:
			return "P"
		case fyne.KeyM:
			return "M"
		}
	}
	modifierCode := 1
	if modifiers&fyne.KeyModifierShift != 0 {
		modifierCode++
	}
	if modifiers&fyne.KeyModifierAlt != 0 {
		modifierCode += 2
	}
	if modifiers&fyne.KeyModifierControl != 0 {
		modifierCode += 4
	}
	if modifierCode > 1 {
		finals := map[fyne.KeyName]string{
			fyne.KeyUp: "A", fyne.KeyDown: "B", fyne.KeyRight: "C", fyne.KeyLeft: "D",
			fyne.KeyHome: "H", fyne.KeyEnd: "F",
		}
		if final, ok := finals[key]; ok {
			return "\x1b[1;" + string(rune('0'+modifierCode)) + final
		}
	}
	name := string(key)
	if modifiers&fyne.KeyModifierControl != 0 {
		if len(name) == 1 && name[0] >= 'A' && name[0] <= 'Z' {
			return string([]byte{name[0] - 'A' + 1})
		}
		switch key {
		case fyne.KeySpace:
			return "\x00"
		case fyne.KeyLeftBracket:
			return "\x1b"
		case fyne.KeyBackslash:
			return "\x1c"
		case fyne.KeyRightBracket:
			return "\x1d"
		}
	}
	if modifiers&fyne.KeyModifierAlt != 0 && len(name) == 1 {
		if modifiers&fyne.KeyModifierShift == 0 {
			name = strings.ToLower(name)
		}
		return "\x1b" + name
	}
	return ""
}

func (t *interactiveTerminal) send(data []byte) {
	if t.onInput != nil && len(data) > 0 {
		t.onInput(data)
	}
}
