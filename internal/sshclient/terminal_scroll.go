package sshclient

// SetRows keeps the screen's scrolling boundary in sync with the PTY height.
func (b *TerminalBuffer) SetRows(rows int) {
	if rows <= 0 || rows == b.rows {
		return
	}
	b.rows = rows
	b.scrollTop, b.scrollBottom = 0, 0
}

func (b *TerminalBuffer) scrollRegion() (int, int) {
	if b.scrollBottom > 0 {
		return b.scrollTop, b.scrollBottom
	}
	if b.AlternateScreen {
		return 1, b.rows
	}
	return 0, 0
}

// scrollLines moves whole rows, including their styles, without disturbing
// Vim's status and command lines outside the scrolling region.
func (b *TerminalBuffer) scrollLines(top, bottom, count int, down bool) {
	if top < 1 || bottom < top {
		return
	}
	if count > bottom-top+1 {
		count = bottom - top + 1
	}
	row, column := b.currentRow(), b.Cursor-b.currentLineStart()+1
	b.lineStartForRow(bottom)
	starts := make([]int, bottom-top+1)
	ends := make([]int, len(starts))
	start := b.lineStartForRow(top)
	end := start
	for i := range starts {
		starts[i] = end
		for end < len(b.Characters) && b.Characters[end] != '\n' {
			end++
		}
		ends[i] = end
		if i < len(starts)-1 {
			end++
		}
	}
	characters := append([]rune(nil), b.Characters[:start]...)
	styles := append([]TerminalStyle(nil), b.Styles[:start]...)
	for i := range starts {
		source := i + count
		if down {
			source = i - count
		}
		if source >= 0 && source < len(starts) {
			characters = append(characters, b.Characters[starts[source]:ends[source]]...)
			styles = append(styles, b.Styles[starts[source]:ends[source]]...)
		}
		if i < len(starts)-1 {
			characters = append(characters, '\n')
			styles = append(styles, TerminalStyle{})
		}
	}
	characters = append(characters, b.Characters[end:]...)
	styles = append(styles, b.Styles[end:]...)
	b.Characters, b.Styles = characters, styles
	b.setCursorPosition(row, column)
}
