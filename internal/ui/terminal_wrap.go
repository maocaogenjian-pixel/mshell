package ui

import (
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"github.com/mattn/go-runewidth"
	"mshell/internal/sshclient"
)

// Match TextGrid's rounded cell metrics. Output is wrapped by terminal cells,
// rather than words, so paths and other unbroken strings also fit the viewport.
func terminalCellSize() fyne.Size {
	cell := fyne.MeasureText("M", theme.Size(theme.SizeNameText), fyne.TextStyle{Monospace: true})
	return fyne.NewSize(float32(math.Round(float64(cell.Width))), float32(math.Round(float64(cell.Height))))
}

func terminalWrapColumns(size fyne.Size) int {
	width := terminalCellSize().Width
	if size.Width <= 0 || width <= 0 {
		return 0
	}
	columns := int(size.Width / width)
	if columns < 2 {
		columns = 2
	}
	return columns
}

// Row starts map display rows back to logical output. Soft breaks do not
// change the terminal buffer, ANSI cursor addressing, or copied text.
func wrapTerminalOutput(chars []rune, styles []sshclient.TerminalStyle, columns int) ([]rune, []sshclient.TerminalStyle, []terminalPoint) {
	var buffer terminalWrapBuffer
	return buffer.wrap(chars, styles, columns)
}

// Reuse the reflow workspace across output frames. In particular, a styled
// scrollback window otherwise allocates a large style slice on every update.
type terminalWrapBuffer struct {
	characters []rune
	styles     []sshclient.TerminalStyle
	starts     []terminalPoint
}

func (b *terminalWrapBuffer) wrap(chars []rune, styles []sshclient.TerminalStyle, columns int) ([]rune, []sshclient.TerminalStyle, []terminalPoint) {
	starts := append(b.starts[:0], terminalPoint{})
	if columns <= 0 {
		row := 0
		for _, character := range chars {
			if character == '\n' {
				row++
				starts = append(starts, terminalPoint{row: row})
			}
		}
		b.starts = starts
		return chars, styles, starts
	}
	wrapped := b.characters[:0]
	if cap(wrapped) < len(chars) {
		wrapped = make([]rune, 0, len(chars))
	}
	var wrappedStyles []sshclient.TerminalStyle
	if len(styles) > 0 {
		wrappedStyles = b.styles[:0]
		if cap(wrappedStyles) < len(chars) {
			wrappedStyles = make([]sshclient.TerminalStyle, 0, len(chars))
		}
	}
	appendCharacter := func(character rune, style sshclient.TerminalStyle) {
		wrapped = append(wrapped, character)
		if wrappedStyles != nil {
			wrappedStyles = append(wrappedStyles, style)
		}
	}
	row, logicalColumn, displayColumn := 0, 0, 0
	for index, character := range chars {
		style := sshclient.TerminalStyle{}
		if index < len(styles) {
			style = styles[index]
		}
		if character == '\n' {
			appendCharacter(character, style)
			row++
			logicalColumn, displayColumn = 0, 0
			starts = append(starts, terminalPoint{row: row})
			continue
		}
		width := runewidth.RuneWidth(character)
		if width < 1 {
			width = 1
		}
		if displayColumn > 0 && displayColumn+width > columns {
			appendCharacter('\n', sshclient.TerminalStyle{})
			starts = append(starts, terminalPoint{row: row, column: logicalColumn})
			displayColumn = 0
		}
		appendCharacter(character, style)
		logicalColumn += width
		displayColumn += width
	}
	b.characters, b.starts = wrapped, starts
	if wrappedStyles != nil {
		b.styles = wrappedStyles
	}
	return wrapped, wrappedStyles, starts
}

func (t *interactiveTerminal) displayCursor(row, column int) (int, int) {
	for displayRow, start := range t.displayRowStarts {
		if start.row != row {
			continue
		}
		if displayRow+1 < len(t.displayRowStarts) {
			next := t.displayRowStarts[displayRow+1]
			if next.row == row && next.column <= column {
				continue
			}
		}
		column -= start.column
		if !t.renderFullScreen {
			if columns := terminalWrapColumns(t.Size()); columns > 0 && column >= columns {
				// At the right margin the terminal awaits the next printable rune.
				column = columns - 1
			}
		}
		return displayRow, column
	}
	return row, column
}
