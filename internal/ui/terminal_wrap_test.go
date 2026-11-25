package ui

import (
	"reflect"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"mshell/internal/sshclient"
)

func TestTerminalWrapPreservesWideCharactersAndStyles(t *testing.T) {
	chars := []rune("abc中文def\n12345\n")
	styles := make([]sshclient.TerminalStyle, len(chars))
	styles[4] = sshclient.TerminalStyle{Foreground: 2, Bold: true}
	wrapped, wrappedStyles, starts := wrapTerminalOutput(chars, styles, 5)
	if got := string(wrapped); got != "abc中\n文def\n12345\n" {
		t.Fatalf("wrapped output = %q", got)
	}
	if wrappedStyles[5] != styles[4] || len(wrappedStyles) != len(wrapped) {
		t.Fatal("styles were not kept aligned with wrapped characters")
	}
	wantStarts := []terminalPoint{{0, 0}, {0, 5}, {1, 0}, {2, 0}}
	if !reflect.DeepEqual(starts, wantStarts) {
		t.Fatalf("row starts = %v, want %v", starts, wantStarts)
	}
	if string(chars) != "abc中文def\n12345\n" {
		t.Fatal("wrapping changed logical output")
	}
}

func TestTerminalWrapReflowsOnResizeAndCopiesLogicalLines(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	cell := terminalCellSize()
	terminal.Resize(fyne.NewSize(cell.Width*5, cell.Height*4))
	updateTerminalGrid(terminal, []rune("abcdefghijX\nnext"), nil, false)
	if got := terminal.Text(); got != "abcde\nfghij\nX\nnext" {
		t.Fatalf("narrow output = %q", got)
	}
	if row, col := terminal.displayCursor(0, 11); row != 2 || col != 1 {
		t.Fatalf("wrapped cursor = (%d, %d), want (2, 1)", row, col)
	}
	if row, col := terminal.displayCursor(1, 4); row != 3 || col != 4 {
		t.Fatalf("next line cursor = (%d, %d), want (3, 4)", row, col)
	}
	terminal.selectionAnchor = terminalPoint{0, 0}
	terminal.selectionEnd = terminalPoint{3, 4}
	if got := terminal.selectedText(); got != "abcdefghijX\nnext" {
		t.Fatalf("copied text contains soft breaks: %q", got)
	}
	terminal.clearSelection()
	terminal.Resize(fyne.NewSize(cell.Width*20, cell.Height*4))
	if got := terminal.Text(); got != "abcdefghijX\nnext" {
		t.Fatalf("wide output = %q", got)
	}
	terminal.SetText("")
	terminal.Resize(fyne.NewSize(cell.Width*5, cell.Height*4))
	if got := terminal.Text(); got != "" {
		t.Fatalf("resize restored cleared output: %q", got)
	}
}

func TestTerminalWrapLeavesAlternateScreenCoordinatesIntact(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	cell := terminalCellSize()
	terminal.Resize(fyne.NewSize(cell.Width*5, cell.Height*4))
	updateTerminalGrid(terminal, []rune("abcdefghij"), nil, true)
	if got := terminal.Text(); got != "abcdefghij" {
		t.Fatalf("alternate screen output = %q", got)
	}
	if row, col := terminal.displayCursor(0, 8); row != 0 || col != 8 {
		t.Fatalf("alternate screen cursor = (%d, %d)", row, col)
	}
}

func TestTerminalReflowDoesNotRetainPreviousColorsOrRows(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	cell := terminalCellSize()
	terminal.Resize(fyne.NewSize(cell.Width*4, cell.Height*6))
	var buffer sshclient.TerminalBuffer
	buffer.Process([]byte("\x1b[31m中文abcdef\x1b[0m"))
	updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), false)
	if got := terminal.Text(); got != "中文\nabcd\nef" {
		t.Fatalf("colored wrapped output = %q", got)
	}
	terminal.Resize(fyne.NewSize(cell.Width*12, cell.Height*6))
	if terminal.Rows[0].Cells[4].Style == nil {
		t.Fatal("resize lost the output color")
	}
	// Switch through an unwrapped full screen and then reuse the old workspace
	// for short plain output. Neither old styles nor row mappings may leak.
	updateTerminalGrid(terminal, []rune("full screen"), nil, true)
	updateTerminalGrid(terminal, []rune("ok"), nil, false)
	if got := terminal.Text(); got != "ok" || len(terminal.Rows) != 1 {
		t.Fatalf("plain output = %q, rows = %d", got, len(terminal.Rows))
	}
	for _, cell := range terminal.Rows[0].Cells {
		if cell.Style != nil {
			t.Fatal("plain output retained a previous color")
		}
	}
	if row, col := terminal.displayCursor(0, 2); row != 0 || col != 2 {
		t.Fatalf("plain output cursor = (%d, %d)", row, col)
	}
}
