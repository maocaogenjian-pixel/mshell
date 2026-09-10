package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
)

func TestInteractiveTerminalSendsKeys(t *testing.T) {
	var received []byte
	terminal := &interactiveTerminal{onInput: func(data []byte) {
		received = append(received, data...)
	}}
	terminal.TypedRune('你')
	terminal.TypedKey(&fyne.KeyEvent{Name: fyne.KeyLeft})
	terminal.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	terminal.TypedKey(&fyne.KeyEvent{Name: fyne.KeyBackspace})
	terminal.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyC, Modifier: fyne.KeyModifierControl})

	want := "你\x1b[D\r\x7f\x03"
	if string(received) != want {
		t.Fatalf("input sequence = %q, want %q", string(received), want)
	}
}

func TestInteractiveTerminalEscapeCanBeConsumedByFullscreen(t *testing.T) {
	var received []byte
	exited := false
	terminal := &interactiveTerminal{
		onInput: func(data []byte) { received = append(received, data...) },
		onEscape: func() bool {
			exited = true
			return true
		},
	}
	terminal.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if !exited {
		t.Fatal("escape did not trigger fullscreen exit")
	}
	if len(received) != 0 {
		t.Fatalf("consumed escape was sent to terminal: %q", received)
	}
}

func TestModifiedKeySequences(t *testing.T) {
	tests := []struct {
		name string
		key  fyne.KeyName
		mod  fyne.KeyModifier
		want string
	}{
		{"ctrl-c", fyne.KeyC, fyne.KeyModifierControl, "\x03"},
		{"ctrl-left", fyne.KeyLeft, fyne.KeyModifierControl, "\x1b[1;5D"},
		{"alt-right", fyne.KeyRight, fyne.KeyModifierAlt, "\x1b[1;3C"},
		{"shift-tab", fyne.KeyTab, fyne.KeyModifierShift, "\x1b[Z"},
		{"top-sort-cpu", fyne.KeyP, fyne.KeyModifierShift, "P"},
		{"top-sort-memory", fyne.KeyM, fyne.KeyModifierShift, "M"},
		{"alt-x", fyne.KeyX, fyne.KeyModifierAlt, "\x1bx"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := modifiedKeySequence(test.key, test.mod); got != test.want {
				t.Fatalf("sequence = %q, want %q", got, test.want)
			}
		})
	}
}
