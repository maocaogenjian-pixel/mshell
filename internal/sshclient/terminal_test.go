package sshclient

import "testing"

func TestPlainText(t *testing.T) {
	got := PlainText([]byte("\x1b[31mred\x1b[0m\r\nnext"))
	if got != "red\nnext" {
		t.Fatalf("got %q", got)
	}
}

func TestPlainTextAppliesCarriageReturnAndBackspace(t *testing.T) {
	got := PlainText([]byte("old prompt\r[new prompt]$ e\bexit"))
	if got != "[new prompt]$ exit" {
		t.Fatalf("got %q", got)
	}
}

func TestTerminalBufferAppliesBackspaceAcrossChunks(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Feed([]byte("[admin@host ~]% l"))
	got := buffer.Feed([]byte("\bll"))
	if got != "[admin@host ~]% ll" {
		t.Fatalf("got %q", got)
	}
}

func TestTerminalBufferCursorUsesDisplayWidthForChinese(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Feed([]byte("[root@localhost ~]# 你好A"))

	row, column := buffer.CursorPosition()
	if row != 0 {
		t.Fatalf("row = %d, want 0", row)
	}
	wantColumn := len("[root@localhost ~]# ") + 5
	if column != wantColumn {
		t.Fatalf("column = %d, want %d", column, wantColumn)
	}
}

func TestTerminalBufferTabUsesDisplayWidthForChinese(t *testing.T) {
	var buffer TerminalBuffer
	got := buffer.Feed([]byte("你\tA"))
	if got != "你      A" {
		t.Fatalf("got %q", got)
	}
}

func TestTerminalBufferClearScreen(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Feed([]byte("old output\n[admin@host ~]% clear"))
	got := buffer.Feed([]byte("\x1b[H\x1b[2J[admin@host ~]% "))
	if got != "[admin@host ~]% " {
		t.Fatalf("got %q", got)
	}
}

func TestTerminalBufferResetSequence(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Feed([]byte("old output"))
	got := buffer.Feed([]byte("\x1bcnew prompt"))
	if got != "new prompt" {
		t.Fatalf("got %q", got)
	}
}

func TestTerminalBufferKeepsCommandWhenShellMovesToNextLine(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Feed([]byte("[admin@host ~]% ll"))
	got := buffer.Feed([]byte("\r\r\nfile.txt\r\n[admin@host ~]% "))
	want := "[admin@host ~]% ll\nfile.txt\n[admin@host ~]% "
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTerminalBufferClearsToEndOfLine(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Feed([]byte("                                                                                \r"))
	got := buffer.Feed([]byte("[admin@host ~]% \x1b[K"))
	if got != "[admin@host ~]% " {
		t.Fatalf("got %q", got)
	}
}

func TestTerminalBufferPreservesANSIStyles(t *testing.T) {
	var buffer TerminalBuffer
	got := buffer.Feed([]byte("\x1b[31mred\x1b[0m plain \x1b[1;94mblue"))
	if got != "red plain blue" {
		t.Fatalf("got %q", got)
	}
	if buffer.Styles[0].Foreground != 2 {
		t.Fatalf("red style = %#v", buffer.Styles[0])
	}
	if buffer.Styles[4] != (TerminalStyle{}) {
		t.Fatalf("reset style = %#v", buffer.Styles[4])
	}
	last := buffer.Styles[len(buffer.Styles)-1]
	if last.Foreground != 13 || !last.Bold {
		t.Fatalf("bright blue style = %#v", last)
	}
}

func TestTerminalBufferIgnoresBellAndControlChars(t *testing.T) {
	var buffer TerminalBuffer
	got := buffer.Feed([]byte("[admin@host ~]% cd D\a\x00\x07o\a"))
	want := "[admin@host ~]% cd Do"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTerminalBufferCursorUpAndRedraw(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Feed([]byte("line1\nline2"))
	buffer.Feed([]byte("\x1b[A\rnewline1"))
	got := buffer.Text()
	want := "newline1\nline2"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTerminalBufferEraseToEndOfDisplay(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Feed([]byte("[admin@host ~]% cd D\nDocuments/\nDownloads/"))
	// Move cursor up 2 lines, carriage return, and erase to end of display
	buffer.Feed([]byte("\x1b[2A\r\x1b[J[admin@host ~]% cd Documents/"))
	got := buffer.Text()
	want := "[admin@host ~]% cd Documents/"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTerminalBufferSupportsTopCursorAddressing(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Feed([]byte("\x1b[?1049h\x1b(B\x1b=\x1b[H\x1b[2JProcesses: 100 total\x1b[1;30H12:00:00"))
	buffer.Feed([]byte("\r\x1b[2dLoad Avg: 1.00\r\x1b[4dPID  COMMAND\x1b[5;1H42   top"))

	want := "Processes: 100 total         12:00:00\nLoad Avg: 1.00\n\nPID  COMMAND\n42   top"
	if got := buffer.Text(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if !buffer.IsAlternateScreen() {
		t.Fatal("top should be using the alternate screen")
	}
}

func TestTerminalBufferRestoresPromptAfterTopExits(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Feed([]byte("[admin@host ~]% top"))
	buffer.Feed([]byte("\x1b[?1049h\x1b[H\x1b[2JProcesses: 100 total"))
	got := buffer.Feed([]byte("\x1b[?1049l\r\n[admin@host ~]% "))
	want := "[admin@host ~]% top\n[admin@host ~]% "
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if buffer.IsAlternateScreen() {
		t.Fatal("alternate screen should be closed")
	}
}

func TestTerminalBufferTrim(t *testing.T) {
	var buffer TerminalBuffer
	buffer.MaxCharacters = 10
	buffer.Feed([]byte("123456789012345"))
	if got := buffer.Text(); got != "6789012345" {
		t.Fatalf("got %q, want %q", got, "6789012345")
	}
	if len(buffer.Characters) != 10 {
		t.Fatalf("len = %d, want 10", len(buffer.Characters))
	}
	if len(buffer.Styles) != 10 {
		t.Fatalf("styles len = %d, want 10", len(buffer.Styles))
	}
	// Append more to verify capacity reuse
	buffer.Feed([]byte("abc"))
	if got := buffer.Text(); got != "9012345abc" {
		t.Fatalf("got %q, want %q", got, "9012345abc")
	}
}

func BenchmarkTerminalBufferFeed(b *testing.B) {
	data := []byte("2026-09-11 12:00:00 [INFO] application started successfully with 42 workers\r\n")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var buf TerminalBuffer
		buf.MaxCharacters = 60_000
		for j := 0; j < 100; j++ {
			buf.Feed(data)
		}
	}
}
