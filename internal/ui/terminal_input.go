package ui

import (
	"image/color"
	"strings"
	"unicode"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
	"github.com/mattn/go-runewidth"
	"mshell/internal/sshclient"
)

// interactiveTerminal adds keyboard focus and terminal key translation to
// TextGrid while retaining its scrolling and rendering behaviour.
type interactiveTerminal struct {
	widget.TextGrid
	previousRowSignatures   []uint64
	currentRowSignatures    []uint64
	renderCharacters        []rune
	renderStyles            []sshclient.TerminalStyle
	renderFullScreen        bool
	wrapBuffer              terminalWrapBuffer
	displayRowStarts        []terminalPoint
	cursorRow, cursorColumn int
	cursor                  *canvas.Rectangle
	scrollViewport          *container.Scroll
	gridContent             fyne.CanvasObject
	clipboardSource         func() fyne.Clipboard
	onInput                 func([]byte)
	onResize                func(fyne.Size)
	onEscape                func() bool
	selectionAnchor         terminalPoint
	selectionEnd            terminalPoint
	selecting               bool
	selectionStyles         map[terminalPoint]widget.TextGridStyle
	selectionBackground     *fyne.Container
}

func newInteractiveTerminal(onInput func([]byte)) *interactiveTerminal {
	return newInteractiveTerminalWithCursor(onInput, nil)
}

func newInteractiveTerminalWithCursor(onInput func([]byte), cursor *canvas.Rectangle) *interactiveTerminal {
	terminal := &interactiveTerminal{onInput: onInput, cursor: cursor}
	terminal.Scroll = fyne.ScrollBoth
	terminal.ExtendBaseWidget(terminal)
	terminal.SetText("")
	return terminal
}

func (t *interactiveTerminal) AcceptsTab() bool { return true }

func (t *interactiveTerminal) FocusGained() {}

func (t *interactiveTerminal) FocusLost() {}

func (t *interactiveTerminal) Resize(size fyne.Size) {
	previousSize := t.Size()
	t.TextGrid.Resize(size)
	if previousSize.Width != size.Width && t.renderCharacters != nil {
		updateTerminalGrid(t, t.renderCharacters, t.renderStyles, t.renderFullScreen)
	}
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

var terminalKeySequences = map[fyne.KeyName]string{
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

func (t *interactiveTerminal) TypedKey(event *fyne.KeyEvent) {
	if event.Name == fyne.KeyEscape && t.onEscape != nil && t.onEscape() {
		return
	}
	if sequence, ok := terminalKeySequences[event.Name]; ok {
		t.send([]byte(sequence))
	}
}

func (t *interactiveTerminal) TypedShortcut(shortcut fyne.Shortcut) {
	if copy, ok := shortcut.(*fyne.ShortcutCopy); ok {
		if t.selectedText() != "" {
			t.copySelection(copy.Clipboard)
		} else if copy.Mod()&fyne.KeyModifierControl != 0 {
			t.send([]byte("\x03"))
		}
		return
	}
	if keyboard, ok := shortcut.(fyne.KeyboardShortcut); ok && keyboard.Key() == fyne.KeyC && keyboard.Mod()&(fyne.KeyModifierControl|fyne.KeyModifierSuper) != 0 && t.selectedText() != "" {
		t.copySelection(t.clipboard())
		return
	}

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
		t.revealInputCursor()
		t.onInput(data)
	}
}

// Reveal the current input position before sending any keyboard or paste
// input, without waiting for the shell to echo it. Copying a selection does
// not pass through send, so it keeps the history viewport and selection.
func (t *interactiveTerminal) revealInputCursor() {
	if t.selecting || t.selectedText() != "" {
		t.clearSelection()
		t.Refresh()
	}
	scroll := t.scrollViewport
	if scroll == nil || scroll.Content == nil {
		return
	}
	row, column := t.displayCursor(t.cursorRow, t.cursorColumn)
	position := t.PositionForCursorLocation(row, column).Add(scroll.Offset)
	cell := terminalCellSize()
	contentSize := scroll.Content.MinSize()
	bottom := position.Y + cell.Height
	if row == len(t.Rows)-1 {
		// Include the descender padding so typing at the shell prompt also
		// resumes following subsequent output.
		bottom = fyne.Max(bottom, contentSize.Height)
	}
	offset := scroll.Offset
	if position.Y < offset.Y {
		offset.Y = position.Y
	} else if bottom > offset.Y+scroll.Size().Height {
		offset.Y = bottom - scroll.Size().Height
	}
	if position.X < offset.X {
		offset.X = position.X
	} else if position.X+cell.Width > offset.X+scroll.Size().Width {
		offset.X = position.X + cell.Width - scroll.Size().Width
	}
	if offset != scroll.Offset {
		scroll.Content.Resize(fyne.NewSize(fyne.Max(contentSize.Width, scroll.Size().Width), fyne.Max(contentSize.Height, scroll.Size().Height)))
		scroll.ScrollToOffset(offset)
		t.refreshVisibleRows()
	}
}

// Selection coordinates refer to display cells, including wide-character padding.
type terminalPoint struct{ row, column int }

func (p terminalPoint) before(q terminalPoint) bool {
	return p.row < q.row || p.row == q.row && p.column < q.column
}

func (t *interactiveTerminal) selectionBounds() (terminalPoint, terminalPoint) {
	start, end := t.selectionAnchor, t.selectionEnd
	if end.before(start) {
		start, end = end, start
	}
	return start, end
}

func (t *interactiveTerminal) pointAt(position fyne.Position) terminalPoint {
	row, column := t.CursorLocationForPosition(position)
	if len(t.Rows) == 0 {
		return terminalPoint{}
	}
	if row < 0 {
		row = 0
	}
	if row >= len(t.Rows) {
		row = len(t.Rows) - 1
		column = len(t.Rows[row].Cells)
	}
	if column < 0 {
		column = 0
	}
	if column > len(t.Rows[row].Cells) {
		column = len(t.Rows[row].Cells)
	}
	// Treat a wide rune and its padding as one selectable character.
	for i := 0; i < len(t.Rows[row].Cells); i++ {
		width := runewidth.RuneWidth(t.Rows[row].Cells[i].Rune)
		if width < 1 {
			width = 1
		}
		if column > i && column < i+width {
			column = i
			break
		}
		i += width - 1
	}
	return terminalPoint{row, column}
}

func (t *interactiveTerminal) MouseDown(event *desktop.MouseEvent) {
	if event.Button != desktop.MouseButtonPrimary {
		return
	}
	t.Tapped(&event.PointEvent)
	t.clearSelection()
	t.selectionAnchor = t.pointAt(event.Position)
	t.selectionEnd = t.selectionAnchor
	t.selecting = true
	t.Refresh()
}

func (t *interactiveTerminal) DoubleTapped(event *fyne.PointEvent) {
	t.Tapped(event)
	t.clearSelection()
	defer t.Refresh()
	point := t.pointAt(event.Position)
	if len(t.Rows) == 0 || point.column >= len(t.Rows[point.row].Cells) {
		return
	}

	// Search the whole logical line, including any soft-wrapped display rows.
	first, last := point.row, point.row
	for first > 0 && first < len(t.displayRowStarts) && t.displayRowStarts[first].column > 0 {
		first--
	}
	for last+1 < len(t.Rows) && last+1 < len(t.displayRowStarts) && t.displayRowStarts[last+1].column > 0 {
		last++
	}
	type character struct {
		value      rune
		start, end terminalPoint
	}
	var characters []character
	hit := -1
	for row := first; row <= last; row++ {
		for column := 0; column < len(t.Rows[row].Cells); {
			value := t.Rows[row].Cells[column].Rune
			width := runewidth.RuneWidth(value)
			if width < 1 {
				width = 1
			}
			start := terminalPoint{row, column}
			end := terminalPoint{row, min(column+width, len(t.Rows[row].Cells))}
			if start == point {
				hit = len(characters)
			}
			characters = append(characters, character{value, start, end})
			column += width
		}
	}
	if hit < 0 {
		return
	}
	// Letters, digits, combining marks and underscores form words. Keep
	// punctuation separate so surrounding quotes and delimiters are excluded.
	class := func(value rune) int {
		if value == 0 || unicode.IsSpace(value) {
			return 0
		}
		if value == '_' || unicode.IsLetter(value) || unicode.IsDigit(value) || unicode.IsMark(value) {
			return 1
		}
		return 2
	}
	from, to := hit, hit
	if kind := class(characters[hit].value); kind != 2 {
		for from > 0 && class(characters[from-1].value) == kind {
			from--
		}
		for to+1 < len(characters) && class(characters[to+1].value) == kind {
			to++
		}
	}
	t.selectionAnchor, t.selectionEnd = characters[from].start, characters[to].end
	t.highlightSelection()
}

func (t *interactiveTerminal) MouseUp(event *desktop.MouseEvent) {
	if event.Button == desktop.MouseButtonPrimary {
		t.selecting = false
	}
}

func (t *interactiveTerminal) Dragged(event *fyne.DragEvent) {
	if !t.selecting {
		return
	}
	t.restoreSelectionStyles()
	t.selectionEnd = t.pointAt(event.Position)
	t.highlightSelection()
	t.Refresh()
}

func (t *interactiveTerminal) DragEnd() { t.selecting = false }

func (t *interactiveTerminal) selectedText() string {
	start, end := t.selectionBounds()
	if start == end || start.row < 0 || end.row >= len(t.Rows) {
		return ""
	}
	var result strings.Builder
	for row := start.row; row <= end.row; row++ {
		from, to := 0, len(t.Rows[row].Cells)
		if row == start.row {
			from = start.column
		}
		if row == end.row {
			to = end.column
		}
		for col := 0; col < len(t.Rows[row].Cells); {
			cell := t.Rows[row].Cells[col]
			width := runewidth.RuneWidth(cell.Rune)
			if width < 1 {
				width = 1
			}
			if col < to && col+width > from {
				if cell.Rune == 0 {
					result.WriteByte(' ')
				} else {
					result.WriteRune(cell.Rune)
				}
			}
			col += width
		}
		if row < end.row && (row+1 >= len(t.displayRowStarts) || t.displayRowStarts[row+1].column == 0) {
			result.WriteByte('\n')
		}
	}
	return result.String()
}

func (t *interactiveTerminal) restoreSelectionStyles() {
	for point, style := range t.selectionStyles {
		if point.row < len(t.Rows) && point.column < len(t.Rows[point.row].Cells) {
			t.Rows[point.row].Cells[point.column].Style = style
		}
	}
	t.selectionStyles = nil
}

func (t *interactiveTerminal) clearSelection() {
	t.restoreSelectionStyles()
	t.selectionAnchor, t.selectionEnd = terminalPoint{}, terminalPoint{}
	t.selecting = false
}

func (t *interactiveTerminal) highlightSelection() {
	start, end := t.selectionBounds()
	t.selectionStyles = make(map[terminalPoint]widget.TextGridStyle)
	for row := start.row; row <= end.row && row < len(t.Rows); row++ {
		for col := range t.Rows[row].Cells {
			point := terminalPoint{row, col}
			if point.before(start) || !point.before(end) {
				continue
			}
			cell := &t.Rows[row].Cells[col]
			t.selectionStyles[point] = cell.Style
			style := cell.Style
			if style == nil {
				style = t.Rows[row].Style
			}
			// Cell backgrounds are painted after the preceding cell's glyph.
			// Keep these transparent so padding cannot cover a wide character.
			highlighted := &widget.CustomTextGridStyle{TextStyle: fyne.TextStyle{Monospace: true}, FGColor: terminalForegroundColor, BGColor: color.Transparent}
			if style != nil {
				highlighted.TextStyle = style.Style()
				highlighted.FGColor = style.TextColor()
			}
			cell.Style = highlighted
		}
	}
}

func (t *interactiveTerminal) clipboard() fyne.Clipboard {
	if t.clipboardSource != nil {
		return t.clipboardSource()
	}
	return nil
}

func (t *interactiveTerminal) copySelection(clipboard fyne.Clipboard) {
	if value := t.selectedText(); value != "" && clipboard != nil {
		clipboard.SetContent(value)
	}
}

func (t *interactiveTerminal) TappedSecondary(event *fyne.PointEvent) {
	if t.selectedText() == "" {
		return
	}
	if canvas := fyne.CurrentApp().Driver().CanvasForObject(t); canvas != nil {
		menu := widget.NewPopUpMenu(fyne.NewMenu("", fyne.NewMenuItem("复制", func() { t.copySelection(t.clipboard()) })), canvas)
		menu.ShowAtPosition(event.AbsolutePosition)
	}
}

func (t *interactiveTerminal) SetText(text string) {
	t.clearSelection()
	updateTerminalGrid(t, []rune(text), nil, false)
}

// Keep a reference to the grid's public scroll container so output can follow
// the bottom only when the user was already viewing it.
func (t *interactiveTerminal) CreateRenderer() fyne.WidgetRenderer {
	renderer := t.TextGrid.CreateRenderer()
	for _, object := range renderer.Objects() {
		if scroll, ok := object.(*container.Scroll); ok {
			t.scrollViewport = scroll
			t.gridContent = scroll.Content
			t.selectionBackground = container.NewWithoutLayout()
			// Share the scroll viewport so highlights are clipped and move with text.
			layers := []fyne.CanvasObject{t.selectionBackground, scroll.Content}
			if t.cursor != nil {
				// The caret shares the text's scroll offset and viewport clipping.
				layers = append(layers, container.NewWithoutLayout(t.cursor))
			}
			scroll.Content = container.New(&terminalContentLayout{terminal: t}, layers...)
			break
		}
	}
	return &terminalSelectionRenderer{WidgetRenderer: renderer, terminal: t}
}

// TextGrid's cell height is rounded, while glyphs can extend below it. Keep
// space inside the scrollable content so the last row's underscore/descenders
// are not clipped when following the prompt at the bottom of the viewport.
type terminalContentLayout struct {
	terminal *interactiveTerminal
}

func (l *terminalContentLayout) bottomPadding() float32 {
	if l.terminal.renderFullScreen {
		return 0
	}
	return 4
}

func (l *terminalContentLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	size := l.terminal.gridContent.MinSize()
	size.Height += l.bottomPadding()
	return size
}

func (l *terminalContentLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	size.Height = fyne.Max(0, size.Height-l.bottomPadding())
	for _, object := range objects {
		object.Move(fyne.Position{})
		object.Resize(size)
	}
}

type terminalSelectionRenderer struct {
	fyne.WidgetRenderer
	terminal *interactiveTerminal
}

func (r *terminalSelectionRenderer) Refresh() {
	t := r.terminal
	if t.selectionBackground != nil {
		objects := []fyne.CanvasObject{}
		if len(t.selectionStyles) > 0 {
			start, end := t.selectionBounds()
			cell := terminalCellSize()
			for row := start.row; row <= end.row && row < len(t.Rows); row++ {
				from, to := 0, len(t.Rows[row].Cells)
				if row == start.row {
					from = start.column
				}
				if row == end.row && end.column < to {
					to = end.column
				}
				if to <= from {
					continue
				}
				background := canvas.NewRectangle(color.NRGBA{R: 55, G: 95, B: 150, A: 255})
				background.Move(fyne.NewPos(float32(from)*cell.Width, float32(row)*cell.Height))
				background.Resize(fyne.NewSize(float32(to-from)*cell.Width, cell.Height))
				objects = append(objects, background)
			}
		}
		t.selectionBackground.Objects = objects
		t.selectionBackground.Refresh()
	}
	r.WidgetRenderer.Refresh()
}

func (t *interactiveTerminal) followingOutput() bool {
	if t.selecting || t.selectedText() != "" {
		return false
	}
	scroll := t.scrollViewport
	if len(t.Rows) == 0 || len(t.Rows) == 1 && len(t.Rows[0].Cells) == 0 {
		return true
	}
	if scroll == nil || scroll.Content == nil {
		return true
	}
	return scroll.Offset.Y+scroll.Size().Height >= scroll.Content.MinSize().Height-1
}

func (t *interactiveTerminal) rowTexts() []string {
	rows := make([]string, len(t.Rows))
	for i, row := range t.Rows {
		var text strings.Builder
		for _, cell := range row.Cells {
			text.WriteRune(cell.Rune)
		}
		rows[i] = text.String()
	}
	return rows
}

func removedTerminalRows[T comparable](previous, current []T) int {
	if len(current) == 0 {
		return len(previous)
	}
	// Ignore the previous last row: new bytes can extend an unfinished line.
	for removed := 0; removed < len(previous)-1; removed++ {
		overlap := len(previous) - removed - 1
		if overlap > len(current) {
			continue
		}
		matches := true
		for i := 0; i < overlap; i++ {
			if previous[removed+i] != current[i] {
				matches = false
				break
			}
		}
		if matches {
			return removed
		}
	}
	return 0
}

// TextGrid virtualizes rows. Programmatic ScrollToOffset does not notify its
// OnScrolled handler, and a refresh can add rows without laying them out when
// content size is unchanged. Synchronize those rows before placing the cursor.
func (t *interactiveTerminal) refreshVisibleRows() {
	scroll := t.scrollViewport
	if scroll == nil || scroll.Content == nil {
		return
	}
	if scroll.OnScrolled != nil {
		scroll.OnScrolled(scroll.Offset)
	}
	scroll.Content.Refresh()
}

// Snapshot rows without allocating a string and builder buffers for every row.
func (t *interactiveTerminal) rowSignatures(storage []uint64) []uint64 {
	if cap(storage) < len(t.Rows) {
		storage = make([]uint64, len(t.Rows))
	} else {
		storage = storage[:len(t.Rows)]
	}
	for i, row := range t.Rows {
		hash := uint64(14695981039346656037)
		for _, cell := range row.Cells {
			hash ^= uint64(uint32(cell.Rune))
			hash *= 1099511628211
		}
		storage[i] = hash
	}
	return storage
}
