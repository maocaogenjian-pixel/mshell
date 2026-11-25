package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"mshell/internal/sshclient"
)

func TestTerminalOutputFrameDelay(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name string
		last time.Time
		want time.Duration
	}{
		{"first output", time.Time{}, 0},
		{"idle keystroke", now.Add(-time.Second), 0},
		{"same frame", now, terminalOutputFlushDelay},
		{"partway through frame", now.Add(-5 * time.Millisecond), terminalOutputFlushDelay - 5*time.Millisecond},
		{"slow render", now.Add(-2 * terminalOutputFlushDelay), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := terminalOutputDelay(tt.last, now); got != tt.want {
				t.Fatalf("delay = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestIdleTerminalOutputFlushesWithoutTimer(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	a := &application{}
	tab := &terminalTab{terminal: newInteractiveTerminal(nil)}
	// The test driver executes fyne.Do synchronously, so a timer-free flush
	// must have parsed the output before queueTabOutput returns.
	for _, text := range []string{"first", " echo"} {
		tab.outputLastFlush = time.Now().Add(-time.Second)
		a.queueTabOutput(tab, []byte(text))
		if tab.outputFlushScheduled || len(tab.outputQueue) != 0 {
			t.Fatal("idle output is still waiting for a timer")
		}
	}
	if got := tab.output.Text(); got != "first echo" {
		t.Fatalf("output = %q", got)
	}
}

func TestLongRecordFollowedByShortLogKeepsScrollableHistory(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(1000, 800))
	tab := &terminalTab{id: "logs", terminal: terminal}
	tab.output.MaxCharacters = maxTerminalCharacters
	a := &application{tabs: []*terminalTab{tab}, activeTabID: tab.id}
	a.appendTabOutput(tab, "previous record: "+strings.Repeat("x", 13_000)+"\r\n")
	a.appendTabOutput(tab, "GET /adminApi/station/list 200\r\n")
	if !strings.Contains(string(terminal.renderCharacters), "previous record:") {
		t.Fatal("a short log hid the previous long record from scrollback")
	}
	scroll := terminal.scrollViewport
	if scroll.Offset.Y <= 0 || !terminal.followingOutput() {
		t.Fatal("latest log jumped to the top instead of following the existing output")
	}
	before := scroll.Offset.Y
	test.Scroll(window.Canvas(), fyne.NewPos(200, 200), 0, 200)
	if scroll.Offset.Y >= before || terminal.followingOutput() {
		t.Fatal("cannot scroll back through the previous record")
	}
	before = scroll.Offset.Y
	a.appendTabOutput(tab, "another request 200\r\n")
	if scroll.Offset.Y != before {
		t.Fatal("new output moved the viewport while reading history")
	}
	test.Scroll(window.Canvas(), fyne.NewPos(200, 200), 0, -200)
	if scroll.Offset.Y <= before {
		t.Fatal("cannot scroll forward through output")
	}
}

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
		updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), false)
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
	// A large JSON log record must preserve the earlier output as well as its tail.
	buffer.Process([]byte(strings.Repeat("x", 12_100) + "\r\n"))
	row, column := buffer.CursorPosition()
	updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), false)
	if strings.TrimSpace(terminal.Text()) == "" {
		t.Fatal("a long completed log record cleared the entire display")
	}
	if row != 3 || column != 0 {
		t.Fatalf("cursor = (%d, %d), want (3, 0)", row, column)
	}
	if !terminal.followingOutput() {
		t.Fatal("long log record stopped following output")
	}
}

func BenchmarkStreamingTerminalGrid(b *testing.B) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(800, 400))
	buffer := sshclient.TerminalBuffer{MaxCharacters: maxTerminalCharacters}
	line := []byte("\x1b[32mINFO\x1b[0m request completed successfully in 12ms\r\n")
	for i := 0; i < 500; i++ {
		buffer.Process(line)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buffer.Process(line)
		updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), false)
	}
}
