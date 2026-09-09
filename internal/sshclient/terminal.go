package sshclient

import (
	"regexp"
	"strconv"
	"strings"
)

var ansiSequence = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07]*(?:\x07|\x1b\\)|c|[@-_])`)

// TerminalStyle contains the common SGR attributes supported by the UI.
// Foreground is 0 for default, 1-8 for ANSI colors and 9-16 for bright colors.
type TerminalStyle struct {
	Foreground uint8
	Bold       bool
}

// TerminalBuffer applies terminal control output across multiple chunks.
type TerminalBuffer struct {
	Characters    []rune
	Styles        []TerminalStyle
	LineStart     int
	Cursor        int
	MaxCharacters int
	CurrentStyle  TerminalStyle
}

func (b *TerminalBuffer) Feed(data []byte) string {
	matches := ansiSequence.FindAllIndex(data, -1)
	start := 0
	for _, match := range matches {
		b.feedText(data[start:match[0]])
		b.feedEscape(data[match[0]:match[1]])
		start = match[1]
	}
	b.feedText(data[start:])
	b.trim()
	return b.Text()
}

func (b *TerminalBuffer) feedText(data []byte) {
	runes := []rune(string(data))
	for index := 0; index < len(runes); index++ {
		switch runes[index] {
		case '\x00':
			continue
		case '\r':
			if index+1 < len(runes) && runes[index+1] == '\n' {
				b.newLine()
				index++
				continue
			}
			b.Cursor = b.LineStart
		case '\b':
			if b.Cursor > b.LineStart {
				b.Cursor--
			}
		case '\n':
			b.newLine()
		case '\t':
			spaces := 8 - ((b.Cursor - b.LineStart) % 8)
			for range spaces {
				b.writeRune(' ')
			}
		default:
			b.writeRune(runes[index])
		}
	}
}

func (b *TerminalBuffer) writeRune(value rune) {
	if b.Cursor < len(b.Characters) {
		b.Characters[b.Cursor] = value
		b.Styles[b.Cursor] = b.CurrentStyle
	} else {
		b.Characters = append(b.Characters, value)
		b.Styles = append(b.Styles, b.CurrentStyle)
	}
	b.Cursor++
}

func (b *TerminalBuffer) newLine() {
	b.Characters = append(b.Characters, '\n')
	b.Styles = append(b.Styles, TerminalStyle{})
	b.LineStart = len(b.Characters)
	b.Cursor = b.LineStart
}

func (b *TerminalBuffer) feedEscape(sequence []byte) {
	if string(sequence) == "\x1bc" {
		b.Reset()
		return
	}
	if len(sequence) < 3 || sequence[0] != '\x1b' || sequence[1] != '[' {
		return
	}
	final := sequence[len(sequence)-1]
	parameters := string(sequence[2 : len(sequence)-1])
	switch final {
	case 'm':
		b.applySGR(parameters)
	case 'K':
		if parameters == "" || parameters == "0" {
			b.eraseToEndOfLine()
		}
	case 'J':
		if parameters == "2" || parameters == "3" {
			b.clearContent()
		}
	}
}

func (b *TerminalBuffer) applySGR(parameters string) {
	if parameters == "" {
		parameters = "0"
	}
	for _, parameter := range strings.Split(parameters, ";") {
		code, err := strconv.Atoi(parameter)
		if err != nil {
			continue
		}
		switch {
		case code == 0:
			b.CurrentStyle = TerminalStyle{}
		case code == 1:
			b.CurrentStyle.Bold = true
		case code == 22:
			b.CurrentStyle.Bold = false
		case code == 39:
			b.CurrentStyle.Foreground = 0
		case code >= 30 && code <= 37:
			b.CurrentStyle.Foreground = uint8(code - 29)
		case code >= 90 && code <= 97:
			b.CurrentStyle.Foreground = uint8(code - 81)
		}
	}
}

func (b *TerminalBuffer) eraseToEndOfLine() {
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
	b.Characters = b.Characters[cut:]
	b.Styles = b.Styles[cut:]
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

func (b *TerminalBuffer) StylesCopy() []TerminalStyle {
	return append([]TerminalStyle(nil), b.Styles...)
}

func (b *TerminalBuffer) CursorPosition() (row, column int) {
	for index := 0; index < b.Cursor && index < len(b.Characters); index++ {
		if b.Characters[index] == '\n' {
			row++
		}
	}
	return row, b.Cursor - b.LineStart
}

func (b *TerminalBuffer) Reset() {
	b.clearContent()
	b.CurrentStyle = TerminalStyle{}
}

func PlainText(data []byte) string {
	var buffer TerminalBuffer
	return buffer.Feed(data)
}
