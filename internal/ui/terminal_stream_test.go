package ui

import (
	"fmt"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"mshell/internal/sshclient"
)

func TestStreamingOutputKeepsVisibleRows(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(600, 150))
	buffer := sshclient.TerminalBuffer{MaxCharacters: maxTerminalCharacters}
	for i := 0; i < 1200; i++ {
		buffer.Process([]byte(fmt.Sprintf("log %04d: processing request\r\n", i)))
		row, col := buffer.CursorPosition()
		chars, styles, _, _ := terminalRenderWindow(buffer.CharactersSlice(), buffer.StylesSlice(), row, col, false)
		updateTerminalGrid(terminal, chars, styles, false)
		scroll := terminal.scrollViewport
		if !terminal.followingOutput() {
			t.Fatalf("batch %d stopped following output", i)
		}
		cellHeight := terminalCellSize().Height
		renderer := test.WidgetRenderer(terminal.gridContent.(fyne.Widget))
		rows := terminal.rowTexts()
		visible := 0
		for _, object := range renderer.Objects() {
			y := object.Position().Y
			if y < scroll.Offset.Y || y+cellHeight > scroll.Offset.Y+scroll.Size().Height {
				continue
			}
			index := int(y / cellHeight)
			if index >= len(terminal.Rows) || len(terminal.Rows[index].Cells) == 0 {
				continue
			}
			var text strings.Builder
			for _, cell := range test.WidgetRenderer(object.(fyne.Widget)).Objects() {
				if glyph, ok := cell.(*canvas.Text); ok {
					text.WriteString(glyph.Text)
				}
			}
			want := rows[index]
			if got := strings.TrimRight(text.String(), " "); got != want {
				t.Fatalf("batch %d visible row %d = %q, want %q", i, index, got, want)
			}
			visible++
		}
		if i > 10 && visible < 3 {
			t.Fatalf("batch %d has only %d visible log rows", i, visible)
		}
	}
}

func TestLongLogLineDoesNotClearRenderWindow(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(600, 150))
	var buffer sshclient.TerminalBuffer
	buffer.Process([]byte("$ go run main.go\r\nstarting\r\n"))
	updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), false)
	// A large JSON log record can exceed the render budget in a single batch.
	buffer.Process([]byte(strings.Repeat("x", maxRenderedCharacters+100) + "\r\n"))
	row, column := buffer.CursorPosition()
	chars, styles, row, column := terminalRenderWindow(buffer.CharactersSlice(), buffer.StylesSlice(), row, column, false)
	updateTerminalGrid(terminal, chars, styles, false)
	if strings.TrimSpace(terminal.Text()) == "" {
		t.Fatal("a long completed log record cleared the entire display")
	}
	if row != 1 || column != 0 {
		t.Fatalf("cursor = (%d, %d), want (1, 0)", row, column)
	}
	if !terminal.followingOutput() {
		t.Fatal("long log record stopped following output")
	}
}
