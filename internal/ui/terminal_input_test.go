package ui

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"mshell/internal/sshclient"
)

func TestTerminalUnderscoreVisibleOnBottomInputRow(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	w := test.NewWindow(nil)
	defer w.Close()
	terminal := newInteractiveTerminal(nil)
	w.SetContent(container.NewStack(canvas.NewRectangle(terminalBackgroundColor), terminal))
	cell := terminalCellSize()
	w.Resize(fyne.NewSize(cell.Width*40, cell.Height*5))
	prefix := strings.Repeat("previous output\n", 20)
	underscorePixels := func(suffix string) int {
		terminal.SetText(prefix + "$ test 1234" + suffix)
		without := w.Canvas().Capture()
		terminal.SetText(prefix + "$ test_1234" + suffix)
		with := w.Canvas().Capture()
		different := 0
		for y := with.Bounds().Min.Y; y < with.Bounds().Max.Y; y++ {
			for x := with.Bounds().Min.X; x < with.Bounds().Max.X; x++ {
				if with.At(x, y) != without.At(x, y) {
					different++
				}
			}
		}
		return different
	}
	inputPixels := underscorePixels("")
	historyPixels := underscorePixels("\n")
	if inputPixels == 0 || inputPixels < historyPixels {
		t.Fatalf("input underscore has %d visible pixels, want at least %d as in completed output", inputPixels, historyPixels)
	}
}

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

func TestTerminalDragSelectAndCopy(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(400, 200))
	updateTerminalGrid(terminal, []rune("hello 中文\nnext line"), nil, true)
	point := func(row, col int) fyne.Position {
		return terminal.PositionForCursorLocation(row, col).Add(fyne.NewPos(1, 1))
	}
	terminal.MouseDown(&desktop.MouseEvent{PointEvent: fyne.PointEvent{Position: point(0, 6)}, Button: desktop.MouseButtonPrimary})
	terminal.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: point(1, 4)}})
	terminal.DragEnd()
	if got := terminal.selectedText(); got != "中文\nnext" {
		t.Fatalf("selection = %q", got)
	}
	clipboard := test.NewClipboard()
	terminal.TypedShortcut(&fyne.ShortcutCopy{Clipboard: clipboard})
	if got := clipboard.Content(); got != "中文\nnext" {
		t.Fatalf("clipboard = %q", got)
	}
	if len(terminal.selectionStyles) == 0 {
		t.Fatal("selection has no highlight")
	}
	// Reverse dragging must select the same text.
	terminal.MouseDown(&desktop.MouseEvent{PointEvent: fyne.PointEvent{Position: point(1, 4)}, Button: desktop.MouseButtonPrimary})
	terminal.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: point(0, 6)}})
	terminal.DragEnd()
	if got := terminal.selectedText(); got != "中文\nnext" {
		t.Fatalf("reverse selection = %q", got)
	}
}

func TestTerminalDoubleTapSelectsWord(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(400, 200))
	for _, tc := range []struct {
		name, text string
		row, col   int
		want       string
	}{
		{"middle", "hello world!", 0, 8, "world"},
		{"first", "hello world!", 0, 0, "hello"},
		{"identifier", "(hello_123)", 0, 7, "hello_123"},
		{"punctuation", "hello,world", 0, 5, ","},
		{"spaces", "hello  world", 0, 5, "  "},
		{"wide padding", "hello 中文!", 0, 9, "中文"},
		{"hard newline", "hello\nworld", 1, 2, "world"},
		{"past end", "hello", 0, 8, ""},
		{"empty", "", 0, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			updateTerminalGrid(terminal, []rune(tc.text), nil, true)
			position := terminal.PositionForCursorLocation(tc.row, tc.col).Add(fyne.NewPos(1, 1))
			mouse := &desktop.MouseEvent{PointEvent: fyne.PointEvent{Position: position}, Button: desktop.MouseButtonPrimary}
			for range 2 {
				terminal.MouseDown(mouse)
				terminal.MouseUp(mouse)
			}
			terminal.DoubleTapped(&mouse.PointEvent)
			if got := terminal.selectedText(); got != tc.want {
				t.Fatalf("selection = %q, want %q", got, tc.want)
			}
			clipboard := test.NewClipboard()
			terminal.TypedShortcut(&fyne.ShortcutCopy{Clipboard: clipboard})
			if got := clipboard.Content(); got != tc.want {
				t.Fatalf("copied text = %q, want %q", got, tc.want)
			}
			if tc.want != "" && len(terminal.selectionStyles) == 0 {
				t.Fatal("double-tapped word has no highlight")
			}
		})
	}
}

func TestTerminalDoubleTapSelectsWordAcrossSoftWrap(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	cell := terminalCellSize()
	terminal.Resize(fyne.NewSize(cell.Width*5, cell.Height*5))
	updateTerminalGrid(terminal, []rune("abcdefghijX\nnext"), nil, false)
	for _, point := range []terminalPoint{{0, 2}, {1, 2}, {2, 0}} {
		position := terminal.PositionForCursorLocation(point.row, point.column).Add(fyne.NewPos(1, 1))
		terminal.DoubleTapped(&fyne.PointEvent{Position: position})
		if got := terminal.selectedText(); got != "abcdefghijX" {
			t.Fatalf("double tap at %v selected %q", point, got)
		}
	}
}

func TestTerminalSelectionPreservesStylesAndSurvivesAppend(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	styles := []sshclient.TerminalStyle{{Foreground: 2, Bold: true}}
	updateTerminalGrid(terminal, []rune("red"), styles, true)
	original := terminal.Rows[0].Cells[0].Style
	terminal.selectionAnchor = terminalPoint{0, 0}
	terminal.selectionEnd = terminalPoint{0, 3}
	terminal.highlightSelection()
	updateTerminalGrid(terminal, []rune("red\nmore"), styles, true)
	if got := terminal.selectedText(); got != "red" {
		t.Fatalf("selection after output = %q", got)
	}
	terminal.clearSelection()
	if terminal.Rows[0].Cells[0].Style != original {
		t.Fatal("ANSI style was not restored")
	}
	terminal.selectionEnd = terminalPoint{0, 3}
	terminal.highlightSelection()
	updateTerminalGrid(terminal, []rune("new"), nil, true)
	if terminal.selectedText() != "" {
		t.Fatal("changed output retained stale selection")
	}
}

func TestSelectedChineseGlyphsRemainFullyVisible(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	for _, fullScreen := range []bool{false, true} {
		t.Run(fmt.Sprintf("fullScreen=%v", fullScreen), func(t *testing.T) {
			terminal := newInteractiveTerminal(nil)
			window := test.NewWindow(terminal)
			defer window.Close()
			window.Resize(fyne.NewSize(400, 150))
			text := []rune("A中文测试B\n下一行")
			styles := make([]sshclient.TerminalStyle, len(text))
			for i := range styles {
				styles[i] = sshclient.TerminalStyle{ForegroundTrueColor: true, ForegroundRGB: 0x00ffff}
			}
			updateTerminalGrid(terminal, text, styles, fullScreen)
			foreground := color.NRGBA{G: 255, B: 255, A: 255}
			ink := func(img image.Image) int {
				count := 0
				for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
					for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
						if color.NRGBAModel.Convert(img.At(x, y)) == foreground {
							count++
						}
					}
				}
				return count
			}
			before := ink(window.Canvas().Capture())
			if before == 0 {
				t.Fatal("baseline image has no rendered text")
			}
			for _, reverse := range []bool{false, true} {
				// Selection must also override opaque ANSI backgrounds, including
				// those on the padding cells in the second half of Chinese glyphs.
				for i := range styles {
					styles[i].Background = 2
				}
				updateTerminalGrid(terminal, text, styles, fullScreen)
				terminal.selectionAnchor = terminalPoint{0, 1}
				terminal.selectionEnd = terminalPoint{1, 6}
				if reverse {
					terminal.selectionAnchor, terminal.selectionEnd = terminal.selectionEnd, terminal.selectionAnchor
				}
				terminal.highlightSelection()
				terminal.Refresh()
				if after := ink(window.Canvas().Capture()); after != before {
					t.Fatalf("reverse=%v: selected text has %d foreground pixels, want %d; glyphs were obscured", reverse, after, before)
				}
				if got := terminal.selectedText(); got != "中文测试B\n下一行" {
					t.Fatalf("selected text = %q", got)
				}
				if len(terminal.selectionBackground.Objects) != 2 {
					t.Fatal("expected one background rectangle per selected row")
				}
				cell := terminalCellSize()
				background := terminal.selectionBackground.Objects[0]
				if background.Position() != fyne.NewPos(cell.Width, 0) || background.Size() != fyne.NewSize(9*cell.Width, cell.Height) {
					t.Fatal("highlight does not cover both halves of selected Chinese characters")
				}
				terminal.clearSelection()
				terminal.Refresh()
				if terminal.Rows[0].Cells[2].Style.BackgroundColor() != terminalANSIColor(2) {
					t.Fatal("clearing selection did not restore the padding cell's ANSI background")
				}
				if len(terminal.selectionBackground.Objects) != 0 {
					t.Fatal("selection background remained after clearing selection")
				}
			}
		})
	}
}

func TestTerminalCopyShortcutDoesNotSendInterrupt(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	var received []byte
	terminal := newInteractiveTerminal(func(data []byte) { received = append(received, data...) })
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(300, 150))
	clipboard := test.NewClipboard()
	terminal.clipboardSource = func() fyne.Clipboard { return clipboard }
	terminal.SetText("output" + strings.Repeat("\nprevious output", 40))
	terminal.scrollViewport.ScrollToTop()
	terminal.selectionEnd = terminalPoint{0, 6}
	terminal.highlightSelection()
	before := terminal.scrollViewport.Offset
	terminal.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyC, Modifier: fyne.KeyModifierControl})
	if len(received) != 0 {
		t.Fatalf("copy sent input: %q", received)
	}
	if clipboard.Content() != "output" {
		t.Fatal("Ctrl+C did not copy")
	}
	if terminal.scrollViewport.Offset != before || terminal.selectedText() != "output" {
		t.Fatal("copy changed the history viewport or selection")
	}
	terminal.clearSelection()
	terminal.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyC, Modifier: fyne.KeyModifierControl})
	if string(received) != "\x03" {
		t.Fatalf("Ctrl+C without selection = %q", received)
	}
}

func TestTerminalOutputKeepsScrolledViewport(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(300, 150))
	text := strings.Repeat("a long output line that extends beyond the viewport width\n", 40)
	updateTerminalGrid(terminal, []rune(text), nil, false)
	scroll := terminal.scrollViewport
	if scroll == nil {
		t.Fatal("terminal scroll container was not captured")
	}
	if !terminal.followingOutput() {
		t.Fatalf("initial output did not follow bottom: offset=%v viewport=%v content=%v min=%v terminal=%v", scroll.Offset, scroll.Size(), scroll.Content.Size(), scroll.Content.MinSize(), terminal.Size())
	}
	scroll.ScrollToOffset(fyne.NewPos(20, 100))
	before := scroll.Offset
	for i := 0; i < 5; i++ {
		text += "new output\n"
		updateTerminalGrid(terminal, []rune(text), nil, false)
		if scroll.Offset != before {
			t.Fatalf("output moved viewport from %v to %v", before, scroll.Offset)
		}
	}
	scroll.ScrollToBottom()
	if !terminal.followingOutput() {
		t.Fatal("scrolling to bottom did not resume following")
	}
	oldBottom := scroll.Offset.Y
	text += "latest output\n"
	updateTerminalGrid(terminal, []rune(text), nil, false)
	if scroll.Offset.Y <= oldBottom || !terminal.followingOutput() {
		t.Fatal("new output did not follow bottom")
	}
	if scroll.Offset.X != before.X {
		t.Fatal("following output moved horizontal position")
	}
	// A mouse press pauses following before a selection range exists.
	terminal.selecting = true
	before = scroll.Offset
	updateTerminalGrid(terminal, []rune(text+"during selection\n"), nil, false)
	if !terminal.selecting {
		t.Fatal("output cancelled mouse selection")
	}
	if scroll.Offset != before {
		t.Fatal("output moved viewport while starting selection")
	}
}

func TestTerminalInputReturnsFromScrollback(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	inputs := []struct {
		name, want string
		typeInput  func(*interactiveTerminal)
	}{
		{"return", "\r", func(t *interactiveTerminal) { t.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) }},
		{"enter", "\r", func(t *interactiveTerminal) { t.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter}) }},
		{"letter", "a", func(t *interactiveTerminal) { t.TypedRune('a') }},
		{"Chinese", "中", func(t *interactiveTerminal) { t.TypedRune('中') }},
		{"backspace", "\x7f", func(t *interactiveTerminal) { t.TypedKey(&fyne.KeyEvent{Name: fyne.KeyBackspace}) }},
		{"arrow", "\x1b[D", func(t *interactiveTerminal) { t.TypedKey(&fyne.KeyEvent{Name: fyne.KeyLeft}) }},
		{"paste", "pasted text", func(t *interactiveTerminal) {
			clipboard := test.NewClipboard()
			clipboard.SetContent("pasted text")
			t.TypedShortcut(&fyne.ShortcutPaste{Clipboard: clipboard})
		}},
		{"control", "\x01", func(t *interactiveTerminal) {
			t.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyA, Modifier: fyne.KeyModifierControl})
		}},
	}
	for _, input := range inputs {
		for _, selected := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/selected=%v", input.name, selected), func(t *testing.T) {
				var received []byte
				terminal := newInteractiveTerminal(nil)
				window := test.NewWindow(terminal)
				defer window.Close()
				window.Resize(fyne.NewSize(300, 150))
				text := strings.Repeat("previous output\n", 40) + "$ "
				terminal.SetText(text)
				terminal.cursorRow, terminal.cursorColumn = 40, 2
				scroll := terminal.scrollViewport
				scroll.ScrollToTop()
				if selected {
					terminal.selectionEnd = terminalPoint{0, 8}
					terminal.highlightSelection()
					terminal.selecting = true
					terminal.Refresh()
				}
				if terminal.followingOutput() {
					t.Fatal("expected viewport to be viewing history")
				}
				terminal.onInput = func(data []byte) {
					if !terminal.followingOutput() {
						t.Fatal("input did not restore the viewport before sending")
					}
					received = append(received, data...)
				}
				input.typeInput(terminal)
				if string(received) != input.want {
					t.Fatalf("input = %q, want %q", received, input.want)
				}
				if terminal.selectedText() != "" || terminal.selecting || len(terminal.selectionBackground.Objects) != 0 {
					t.Fatal("input retained the history selection")
				}
				before := scroll.Offset.Y
				updateTerminalGrid(terminal, []rune(text+"\nnew output\n$ "), nil, false)
				if scroll.Offset.Y <= before || !terminal.followingOutput() {
					t.Fatal("output after input did not follow the prompt")
				}
			})
		}
	}
}

func TestTerminalInputRevealsActualFullScreenCursor(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	for _, cursor := range []terminalPoint{{5, 60}, {30, 2}} {
		t.Run(fmt.Sprintf("row=%d/column=%d", cursor.row, cursor.column), func(t *testing.T) {
			terminal := newInteractiveTerminal(nil)
			window := test.NewWindow(terminal)
			defer window.Close()
			window.Resize(fyne.NewSize(300, 150))
			updateTerminalGrid(terminal, []rune(strings.Repeat(strings.Repeat("x", 80)+"\n", 40)), nil, true)
			terminal.cursorRow, terminal.cursorColumn = cursor.row, cursor.column
			scroll := terminal.scrollViewport
			if cursor.row < 20 {
				scroll.ScrollToBottom()
			} else {
				scroll.ScrollToOffset(fyne.NewPos(300, 0))
			}
			terminal.onInput = func(data []byte) {
				position := terminal.PositionForCursorLocation(cursor.row, cursor.column)
				cell := terminalCellSize()
				if position.X < 0 || position.Y < 0 || position.X+cell.Width > scroll.Size().Width+1 || position.Y+cell.Height > scroll.Size().Height+1 {
					t.Fatalf("cursor is outside viewport before sending: position=%v viewport=%v", position, scroll.Size())
				}
			}
			terminal.TypedRune('a')
			if terminal.followingOutput() {
				t.Fatal("input jumped to the bottom instead of the full-screen cursor")
			}
			before := scroll.Offset
			terminal.TypedRune('b')
			if scroll.Offset != before {
				t.Fatal("input moved the viewport when the cursor was already visible")
			}
		})
	}
}

func TestTerminalViewportStaysOnSameLineWhenHistoryIsTrimmed(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(300, 150))
	lines := make([]string, 40)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i)
	}
	updateTerminalGrid(terminal, []rune(strings.Join(lines, "\n")), nil, false)
	height := terminal.PositionForCursorLocation(1, 0).Y - terminal.PositionForCursorLocation(0, 0).Y
	scroll := terminal.scrollViewport
	scroll.ScrollToOffset(fyne.NewPos(0, height*10))
	lines = append(lines[3:], "line 40", "line 41", "line 42")
	updateTerminalGrid(terminal, []rune(strings.Join(lines, "\n")), nil, false)
	row, _ := terminal.CursorLocationForPosition(fyne.NewPos(1, 1))
	if got := terminal.rowTexts()[row]; got != "line 10" {
		t.Fatalf("visible row after trimming = %q", got)
	}
}

func TestTerminalPromptIsRenderedAfterEnter(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(600, 150))
	var buffer sshclient.TerminalBuffer
	buffer.Process([]byte(strings.Repeat("previous output\r\n", 30) + "[root@host ~]# "))
	updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), false)
	for _, chunk := range []string{"ls\r\n", "keys  nginx.conf  README.txt  vhost\r\n", "[root@host ~]# "} {
		buffer.Process([]byte(chunk))
		updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), false)
	}
	row, _ := buffer.CursorPosition()
	cellHeight := terminal.PositionForCursorLocation(1, 0).Y - terminal.PositionForCursorLocation(0, 0).Y
	expectedY := float32(row) * cellHeight
	renderer := test.WidgetRenderer(terminal.gridContent.(fyne.Widget))
	var prompt strings.Builder
	found := false
	for _, object := range renderer.Objects() {
		if object.Position().Y != expectedY {
			continue
		}
		found = true
		column := 0
		width := terminal.PositionForCursorLocation(0, 1).X - terminal.PositionForCursorLocation(0, 0).X
		for _, cell := range test.WidgetRenderer(object.(fyne.Widget)).Objects() {
			if text, ok := cell.(*canvas.Text); ok {
				if text.Position().X != float32(column)*width {
					t.Fatalf("prompt cell %d has x=%v, want %v", column, text.Position().X, float32(column)*width)
				}
				column++
				prompt.WriteString(text.Text)
			}
		}
	}
	if !found {
		t.Fatalf("prompt row %d was not laid out at y=%v", row, expectedY)
	}
	if !strings.HasPrefix(prompt.String(), "[root@host ~]# ") {
		t.Fatalf("visible prompt = %q", prompt.String())
	}
}

func TestTerminalVimScreenAfterScrollback(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(600, 150))
	var buffer sshclient.TerminalBuffer
	buffer.Process([]byte(strings.Repeat("shell output\r\n", 80) + "$ vim"))
	updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), false)
	if terminal.scrollViewport.Offset.Y == 0 {
		t.Fatal("expected scrollback before starting Vim")
	}
	// Vim clears the alternate screen before sending its first frame.
	buffer.Process([]byte("\x1b[?1049h\x1b[H\x1b[2J"))
	updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), true)
	buffer.Process([]byte("\x1b[1;1Hfile contents\x1b[8;1H~\x1b[10;1Hstatus\x1b[H"))
	updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), true)
	if got := terminal.scrollViewport.Offset; got != (fyne.Position{}) {
		t.Fatalf("Vim viewport retained shell scroll offset: %v", got)
	}
	row, col := terminal.CursorLocationForPosition(fyne.NewPos(1, 1))
	if row != 0 || col != 0 {
		t.Fatalf("Vim first visible cell = (%d, %d)", row, col)
	}
	// Check the virtualized renderer as well as the buffer and scroll offset.
	renderer := test.WidgetRenderer(terminal.gridContent.(fyne.Widget))
	var visibleText strings.Builder
	for _, object := range renderer.Objects() {
		if object.Position().Y != 0 {
			continue
		}
		for _, cell := range test.WidgetRenderer(object.(fyne.Widget)).Objects() {
			if text, ok := cell.(*canvas.Text); ok {
				visibleText.WriteString(text.Text)
			}
		}
	}
	if got := strings.TrimRight(visibleText.String(), " "); got != "file contents" {
		t.Fatalf("rendered Vim first row = %q", got)
	}
	buffer.Process([]byte("\x1b[?1049l\r\n$ "))
	updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), false)
	if !terminal.followingOutput() {
		t.Fatal("exiting Vim did not return to the shell prompt")
	}
}
