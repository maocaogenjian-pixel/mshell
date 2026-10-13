package sshclient

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

var ansiSequence = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07]*(?:\x07|\x1b\\)|\([0-2A-Z]|[=>]|c|[@-_])`)

// TerminalStyle contains the common SGR attributes supported by the UI.
// Palette indices use 0 for default and 1-256 for xterm colors.
// RGB flags distinguish true black from the default foreground/background.
type TerminalStyle struct {
	Foreground          uint16
	Background          uint16
	ForegroundRGB       uint32
	BackgroundRGB       uint32
	ForegroundTrueColor bool
	BackgroundTrueColor bool
	Bold                bool
	Reverse             bool
}

// TerminalBuffer applies terminal control output across multiple chunks.
type TerminalBuffer struct {
	Characters      []rune
	Styles          []TerminalStyle
	LineStart       int
	Cursor          int
	MaxCharacters   int
	CurrentStyle    TerminalStyle
	AlternateScreen bool
	rows            int
	scrollTop       int
	scrollBottom    int
	savedCharacters []rune
	savedStyles     []TerminalStyle
	savedCursor     int
	savedLineStart  int
	savedStyle      TerminalStyle
}

func (b *TerminalBuffer) Process(data []byte) {
	if bytes.IndexByte(data, 0x1b) == -1 {
		b.feedText(data)
		b.trim()
		return
	}
	matches := ansiSequence.FindAllIndex(data, -1)
	start := 0
	for _, match := range matches {
		b.feedText(data[start:match[0]])
		b.feedEscape(data[match[0]:match[1]])
		start = match[1]
	}
	b.feedText(data[start:])
	b.trim()
}

func (b *TerminalBuffer) Feed(data []byte) string {
	b.Process(data)
	return b.Text()
}

func (b *TerminalBuffer) currentLineStart() int {
	if b.Cursor <= 0 {
		return 0
	}
	for i := b.Cursor - 1; i >= 0; i-- {
		if b.Characters[i] == '\n' {
			return i + 1
		}
	}
	return 0
}

func (b *TerminalBuffer) currentLineEnd() int {
	for i := b.Cursor; i < len(b.Characters); i++ {
		if b.Characters[i] == '\n' {
			return i
		}
	}
	return len(b.Characters)
}

func (b *TerminalBuffer) currentRow() int {
	row := 1
	for i := 0; i < b.Cursor && i < len(b.Characters); i++ {
		if b.Characters[i] == '\n' {
			row++
		}
	}
	return row
}

func terminalRuneWidth(value rune) int {
	width := runewidth.RuneWidth(value)
	if width < 1 {
		return 1
	}
	return width
}

func (b *TerminalBuffer) currentColumn() int {
	start := b.currentLineStart()
	end := b.Cursor
	if end > len(b.Characters) {
		end = len(b.Characters)
	}
	column := 0
	for _, character := range b.Characters[start:end] {
		column += terminalRuneWidth(character)
	}
	return column
}

// lineStartForRow returns the start of a one-based terminal row. Missing rows
// are materialized so cursor-addressed programs can draw into a blank screen.
func (b *TerminalBuffer) lineStartForRow(row int) int {
	if row < 1 {
		row = 1
	}
	currentRow := 1
	if row == currentRow {
		return 0
	}
	for i, character := range b.Characters {
		if character == '\n' {
			currentRow++
			if currentRow == row {
				return i + 1
			}
		}
	}
	for currentRow < row {
		b.Characters = append(b.Characters, '\n')
		b.Styles = append(b.Styles, TerminalStyle{})
		currentRow++
	}
	return len(b.Characters)
}

func (b *TerminalBuffer) cursorUp(n int) {
	if n <= 0 {
		n = 1
	}
	for i := 0; i < n; i++ {
		start := b.currentLineStart()
		if start == 0 {
			return
		}
		prevEnd := start - 1
		prevStart := 0
		for j := prevEnd - 1; j >= 0; j-- {
			if b.Characters[j] == '\n' {
				prevStart = j + 1
				break
			}
		}
		col := b.Cursor - start
		prevLen := prevEnd - prevStart
		if col > prevLen {
			col = prevLen
		}
		b.Cursor = prevStart + col
	}
}

func (b *TerminalBuffer) cursorDown(n int) {
	if n <= 0 {
		n = 1
	}
	for i := 0; i < n; i++ {
		end := b.currentLineEnd()
		if end >= len(b.Characters) {
			return
		}
		nextStart := end + 1
		nextEnd := len(b.Characters)
		for j := nextStart; j < len(b.Characters); j++ {
			if b.Characters[j] == '\n' {
				nextEnd = j
				break
			}
		}
		col := b.Cursor - b.currentLineStart()
		nextLen := nextEnd - nextStart
		if col > nextLen {
			col = nextLen
		}
		b.Cursor = nextStart + col
	}
}

func (b *TerminalBuffer) cursorForward(n int) {
	if n <= 0 {
		n = 1
	}
	end := b.currentLineEnd()
	b.Cursor += n
	if b.Cursor > end {
		b.Cursor = end
	}
}

func (b *TerminalBuffer) cursorBackward(n int) {
	if n <= 0 {
		n = 1
	}
	start := b.currentLineStart()
	b.Cursor -= n
	if b.Cursor < start {
		b.Cursor = start
	}
}

func (b *TerminalBuffer) cursorHorizontalAbsolute(col int) {
	if col < 1 {
		col = 1
	}
	start := b.currentLineStart()
	end := b.currentLineEnd()
	target := start + (col - 1)
	if target > end {
		spaces := make([]rune, target-end)
		for i := range spaces {
			spaces[i] = ' '
		}
		styles := make([]TerminalStyle, len(spaces))
		b.Characters = append(b.Characters[:end], append(spaces, b.Characters[end:]...)...)
		b.Styles = append(b.Styles[:end], append(styles, b.Styles[end:]...)...)
	}
	b.Cursor = target
}

func (b *TerminalBuffer) setCursorPosition(row, col int) {
	if row < 1 {
		row = 1
	}
	if col < 1 {
		col = 1
	}
	start := b.lineStartForRow(row)
	end := len(b.Characters)
	for i := start; i < len(b.Characters); i++ {
		if b.Characters[i] == '\n' {
			end = i
			break
		}
	}
	target := start + (col - 1)
	if target > end {
		spaces := make([]rune, target-end)
		for i := range spaces {
			spaces[i] = ' '
		}
		styles := make([]TerminalStyle, len(spaces))
		b.Characters = append(b.Characters[:end], append(spaces, b.Characters[end:]...)...)
		b.Styles = append(b.Styles[:end], append(styles, b.Styles[end:]...)...)
	}
	b.Cursor = target
	b.LineStart = start
}

func (b *TerminalBuffer) deleteCharacters(n int) {
	if n <= 0 {
		n = 1
	}
	end := b.currentLineEnd()
	if b.Cursor >= end {
		return
	}
	deleteEnd := b.Cursor + n
	if deleteEnd > end {
		deleteEnd = end
	}
	b.Characters = append(b.Characters[:b.Cursor], b.Characters[deleteEnd:]...)
	b.Styles = append(b.Styles[:b.Cursor], b.Styles[deleteEnd:]...)
}

func (b *TerminalBuffer) insertBlankCharacters(n int) {
	if n <= 0 {
		n = 1
	}
	spaces := make([]rune, n)
	for i := range spaces {
		spaces[i] = ' '
	}
	styles := make([]TerminalStyle, n)
	for i := range styles {
		styles[i] = b.CurrentStyle
	}
	b.Characters = append(b.Characters[:b.Cursor], append(spaces, b.Characters[b.Cursor:]...)...)
	b.Styles = append(b.Styles[:b.Cursor], append(styles, b.Styles[b.Cursor:]...)...)
}

func parseParam(param string, defaultVal int) int {
	if param == "" {
		return defaultVal
	}
	val, err := strconv.Atoi(param)
	if err != nil || val <= 0 {
		return defaultVal
	}
	return val
}

func (b *TerminalBuffer) feedText(data []byte) {
	for offset := 0; offset < len(data); {
		r, size := utf8.DecodeRune(data[offset:])
		offset += size
		if r < 32 && r != '\r' && r != '\n' && r != '\t' && r != '\b' {
			continue
		}
		switch r {
		case '\r':
			if offset < len(data) && data[offset] == '\n' {
				offset++
				b.newLine()
				continue
			}
			b.Cursor = b.currentLineStart()
		case '\b':
			if b.Cursor > b.currentLineStart() {
				b.Cursor--
			}
		case '\n':
			b.newLine()
		case '\t':
			spaces := 8 - (b.currentColumn() % 8)
			for range spaces {
				b.writeRune(' ')
			}
		default:
			b.writeRune(r)
		}
	}
}

func (b *TerminalBuffer) writeRune(value rune) {
	if b.Cursor < len(b.Characters) {
		if b.Characters[b.Cursor] == '\n' {
			b.Characters = append(b.Characters, 0)
			copy(b.Characters[b.Cursor+1:], b.Characters[b.Cursor:])
			b.Characters[b.Cursor] = value

			b.Styles = append(b.Styles, TerminalStyle{})
			copy(b.Styles[b.Cursor+1:], b.Styles[b.Cursor:])
			b.Styles[b.Cursor] = b.CurrentStyle
		} else {
			b.Characters[b.Cursor] = value
			b.Styles[b.Cursor] = b.CurrentStyle
		}
	} else {
		b.Characters = append(b.Characters, value)
		b.Styles = append(b.Styles, b.CurrentStyle)
	}
	b.Cursor++
}

func (b *TerminalBuffer) newLine() {
	if top, bottom := b.scrollRegion(); bottom > 0 && b.currentRow() == bottom {
		b.setCursorPosition(bottom, 1)
		b.scrollLines(top, bottom, 1, false)
		return
	}
	// Normal shell output appends at the end of the buffer. Handle that hot path
	// directly instead of finding the current row and then scanning the complete
	// scrollback buffer again to materialize the next row. Without this shortcut,
	// long-running sessions become progressively slower as their history grows.
	if b.Cursor == len(b.Characters) {
		b.Characters = append(b.Characters, '\n')
		b.Styles = append(b.Styles, TerminalStyle{})
		b.Cursor++
		b.LineStart = b.Cursor
		return
	}
	row := b.currentRow()
	b.setCursorPosition(row+1, 1)
}

func (b *TerminalBuffer) feedEscape(sequence []byte) {
	seqStr := string(sequence)
	if seqStr == "\x1bc" {
		b.Reset()
		return
	}
	if seqStr == "\x1bM" {
		if top, bottom := b.scrollRegion(); bottom > 0 && b.currentRow() == top {
			b.scrollLines(top, bottom, 1, true)
		} else {
			b.cursorUp(1)
		}
		return
	}
	if len(sequence) < 3 || sequence[0] != '\x1b' || sequence[1] != '[' {
		return
	}
	final := sequence[len(sequence)-1]
	parameters := string(sequence[2 : len(sequence)-1])
	if strings.HasPrefix(parameters, "?") {
		b.applyPrivateMode(strings.TrimPrefix(parameters, "?"), final)
		return
	}
	switch final {
	case 'r':
		parts := strings.Split(parameters, ";")
		top, bottom := 1, b.rows
		if len(parts) > 0 {
			top = parseParam(parts[0], 1)
		}
		if len(parts) > 1 {
			bottom = parseParam(parts[1], b.rows)
		}
		if top < bottom && (b.rows == 0 || bottom <= b.rows) {
			b.scrollTop, b.scrollBottom = top, bottom
			b.setCursorPosition(1, 1)
		}
	case 'L', 'M':
		top, bottom := b.scrollRegion()
		row := b.currentRow()
		if bottom > 0 && row >= top && row <= bottom {
			b.scrollLines(row, bottom, parseParam(parameters, 1), final == 'L')
		}
	case 'S', 'T':
		top, bottom := b.scrollRegion()
		if bottom > 0 {
			b.scrollLines(top, bottom, parseParam(parameters, 1), final == 'T')
		}
	case 'm':
		b.applySGR(parameters)
	case 'K':
		switch parameters {
		case "", "0":
			b.eraseToEndOfLine()
		case "1":
			b.eraseToStartOfLine()
		case "2":
			b.eraseEntireLine()
		}
	case 'J':
		switch parameters {
		case "", "0":
			b.eraseToEndOfDisplay()
		case "2", "3":
			b.clearContent()
		}
	case 'A':
		b.cursorUp(parseParam(parameters, 1))
	case 'B':
		b.cursorDown(parseParam(parameters, 1))
	case 'C':
		b.cursorForward(parseParam(parameters, 1))
	case 'D':
		b.cursorBackward(parseParam(parameters, 1))
	case 'G':
		b.cursorHorizontalAbsolute(parseParam(parameters, 1))
	case 'd':
		b.setCursorPosition(parseParam(parameters, 1), b.Cursor-b.currentLineStart()+1)
	case 'E':
		b.setCursorPosition(b.currentRow()+parseParam(parameters, 1), 1)
	case 'F':
		b.setCursorPosition(b.currentRow()-parseParam(parameters, 1), 1)
	case 'H', 'f':
		parts := strings.Split(parameters, ";")
		row := 1
		col := 1
		if len(parts) >= 1 && parts[0] != "" {
			row = parseParam(parts[0], 1)
		}
		if len(parts) >= 2 && parts[1] != "" {
			col = parseParam(parts[1], 1)
		}
		b.setCursorPosition(row, col)
	case 'P':
		b.deleteCharacters(parseParam(parameters, 1))
	case '@':
		b.insertBlankCharacters(parseParam(parameters, 1))
	}
}

func (b *TerminalBuffer) applyPrivateMode(parameters string, final byte) {
	if parameters != "1049" {
		return
	}
	switch final {
	case 'h':
		if b.AlternateScreen {
			return
		}
		b.savedCharacters = append([]rune(nil), b.Characters...)
		b.savedStyles = append([]TerminalStyle(nil), b.Styles...)
		b.savedCursor = b.Cursor
		b.savedLineStart = b.LineStart
		b.savedStyle = b.CurrentStyle
		b.clearContent()
		b.AlternateScreen = true
		b.scrollTop, b.scrollBottom = 0, 0
	case 'l':
		if !b.AlternateScreen {
			return
		}
		b.Characters = b.savedCharacters
		b.Styles = b.savedStyles
		b.Cursor = b.savedCursor
		b.LineStart = b.savedLineStart
		b.CurrentStyle = b.savedStyle
		b.savedCharacters = nil
		b.savedStyles = nil
		b.AlternateScreen = false
		b.scrollTop, b.scrollBottom = 0, 0
	}
}

func (b *TerminalBuffer) applySGR(parameters string) {
	if parameters == "" {
		parameters = "0"
	}
	var tokens []string
	for _, parameter := range strings.Split(parameters, ";") {
		parts := strings.Split(parameter, ":")
		// Colon-form RGB can include an empty/default color-space identifier.
		if len(parts) == 6 && parts[1] == "2" {
			parts = append(parts[:2], parts[3:]...)
		}
		tokens = append(tokens, parts...)
	}
	for i := 0; i < len(tokens); i++ {
		code, err := strconv.Atoi(tokens[i])
		if tokens[i] == "" {
			code = 0
			err = nil
		}
		if err != nil {
			continue
		}
		if code == 38 || code == 48 {
			if i+1 >= len(tokens) {
				break
			}
			mode, _ := strconv.Atoi(tokens[i+1])
			count := 0
			if mode == 5 {
				count = 1
			} else if mode == 2 {
				count = 3
			} else {
				break
			}
			if i+1+count >= len(tokens) {
				break
			}
			values := make([]int, count)
			valid := true
			for j := range values {
				value, parseErr := strconv.Atoi(tokens[i+2+j])
				values[j] = value
				if parseErr != nil || value < 0 || value > 255 {
					valid = false
				}
			}
			i += 1 + count
			if !valid {
				continue
			}
			var palette uint16
			var rgb uint32
			if mode == 5 {
				palette = uint16(values[0] + 1)
			} else {
				rgb = uint32(values[0])<<16 | uint32(values[1])<<8 | uint32(values[2])
			}
			if code == 38 {
				b.CurrentStyle.Foreground = palette
				b.CurrentStyle.ForegroundRGB = rgb
				b.CurrentStyle.ForegroundTrueColor = mode == 2
			} else {
				b.CurrentStyle.Background = palette
				b.CurrentStyle.BackgroundRGB = rgb
				b.CurrentStyle.BackgroundTrueColor = mode == 2
			}
			continue
		}
		switch {
		case code == 0:
			b.CurrentStyle = TerminalStyle{}
		case code == 1:
			b.CurrentStyle.Bold = true
		case code == 22:
			b.CurrentStyle.Bold = false
		case code == 7:
			b.CurrentStyle.Reverse = true
		case code == 27:
			b.CurrentStyle.Reverse = false
		case code == 39:
			b.CurrentStyle.Foreground = 0
			b.CurrentStyle.ForegroundRGB = 0
			b.CurrentStyle.ForegroundTrueColor = false
		case code == 49:
			b.CurrentStyle.Background = 0
			b.CurrentStyle.BackgroundRGB = 0
			b.CurrentStyle.BackgroundTrueColor = false
		case code >= 30 && code <= 37 || code >= 90 && code <= 97:
			index := code - 29
			if code >= 90 {
				index = code - 81
			}
			b.CurrentStyle.Foreground = uint16(index)
			b.CurrentStyle.ForegroundRGB = 0
			b.CurrentStyle.ForegroundTrueColor = false
		case code >= 40 && code <= 47 || code >= 100 && code <= 107:
			index := code - 39
			if code >= 100 {
				index = code - 91
			}
			b.CurrentStyle.Background = uint16(index)
			b.CurrentStyle.BackgroundRGB = 0
			b.CurrentStyle.BackgroundTrueColor = false
		}
	}
}

func (b *TerminalBuffer) eraseToEndOfLine() {
	end := b.currentLineEnd()
	if b.Cursor < end {
		b.Characters = append(b.Characters[:b.Cursor], b.Characters[end:]...)
		b.Styles = append(b.Styles[:b.Cursor], b.Styles[end:]...)
	}
}

func (b *TerminalBuffer) eraseToStartOfLine() {
	start := b.currentLineStart()
	for i := start; i < b.Cursor && i < len(b.Characters); i++ {
		b.Characters[i] = ' '
		b.Styles[i] = b.CurrentStyle
	}
}

func (b *TerminalBuffer) eraseEntireLine() {
	start := b.currentLineStart()
	end := b.currentLineEnd()
	b.Characters = append(b.Characters[:start], b.Characters[end:]...)
	b.Styles = append(b.Styles[:start], b.Styles[end:]...)
	b.Cursor = start
}

func (b *TerminalBuffer) eraseToEndOfDisplay() {
	if b.Cursor < len(b.Characters) {
		b.Characters = b.Characters[:b.Cursor]
		b.Styles = b.Styles[:b.Cursor]
	}
}

func (b *TerminalBuffer) clearContent() {
	b.Characters = nil
	b.Styles = nil
	b.LineStart = 0
	b.Cursor = 0
}

func (b *TerminalBuffer) trim() {
	if b.MaxCharacters <= 0 || len(b.Characters) <= b.MaxCharacters {
		return
	}
	cut := len(b.Characters) - b.MaxCharacters
	n := copy(b.Characters, b.Characters[cut:])
	b.Characters = b.Characters[:n]
	nStyles := copy(b.Styles, b.Styles[cut:])
	b.Styles = b.Styles[:nStyles]

	// If capacity expanded way beyond MaxCharacters during a large burst, shrink it
	if cap(b.Characters) > b.MaxCharacters*2 {
		newChars := make([]rune, len(b.Characters), b.MaxCharacters+1024)
		copy(newChars, b.Characters)
		b.Characters = newChars

		newStyles := make([]TerminalStyle, len(b.Styles), b.MaxCharacters+1024)
		copy(newStyles, b.Styles)
		b.Styles = newStyles
	}

	b.LineStart -= cut
	b.Cursor -= cut
	if b.LineStart < 0 {
		b.LineStart = 0
	}
	if b.Cursor < 0 {
		b.Cursor = 0
	}
}

func (b *TerminalBuffer) Text() string { return string(b.Characters) }

func (b *TerminalBuffer) CharactersSlice() []rune { return b.Characters }

func (b *TerminalBuffer) StylesSlice() []TerminalStyle { return b.Styles }

func (b *TerminalBuffer) StylesCopy() []TerminalStyle {
	return append([]TerminalStyle(nil), b.Styles...)
}

func (b *TerminalBuffer) CursorPosition() (row, column int) {
	for index := 0; index < b.Cursor && index < len(b.Characters); index++ {
		if b.Characters[index] == '\n' {
			row++
		}
	}
	return row, b.currentColumn()
}

func (b *TerminalBuffer) Reset() {
	b.clearContent()
	b.CurrentStyle = TerminalStyle{}
	b.AlternateScreen = false
	b.savedCharacters = nil
	b.savedStyles = nil
	b.scrollTop, b.scrollBottom = 0, 0
}

func (b *TerminalBuffer) IsAlternateScreen() bool { return b.AlternateScreen }

func PlainText(data []byte) string {
	var buffer TerminalBuffer
	return buffer.Feed(data)
}
