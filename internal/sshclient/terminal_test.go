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

func TestTerminalBufferExtendedColors(t *testing.T) {
	tests := []struct {
		name, sequence string
		want           TerminalStyle
	}{
		{"palette", "38;5;33", TerminalStyle{Foreground: 34}},
		{"last palette", "38;5;255", TerminalStyle{Foreground: 256}},
		{"palette black preserves bold", "1;38;5;0", TerminalStyle{Foreground: 1, Bold: true}},
		{"rgb", "38;2;12;34;56", TerminalStyle{ForegroundRGB: 0x0c2238, ForegroundTrueColor: true}},
		{"rgb black", "38;2;0;0;0", TerminalStyle{ForegroundTrueColor: true}},
		{"background", "48;5;196", TerminalStyle{Background: 197}},
		{"rgb background", "48;2;255;128;0", TerminalStyle{BackgroundRGB: 0xff8000, BackgroundTrueColor: true}},
		{"colon palette", "38:5:33", TerminalStyle{Foreground: 34}},
		{"colon rgb", "38:2::12:34:56", TerminalStyle{ForegroundRGB: 0x0c2238, ForegroundTrueColor: true}},
		{"reset foreground", "1;38;2;12;34;56;39", TerminalStyle{Bold: true}},
		{"reset background", "48;5;196;49", TerminalStyle{}},
		{"basic replaces rgb", "38;2;12;34;56;34", TerminalStyle{Foreground: 5}},
		{"reset all", "38;5;33;48;2;255;128;0;0", TerminalStyle{}},
		{"invalid palette is consumed", "1;38;5;300", TerminalStyle{Bold: true}},
		{"incomplete rgb", "1;38;2;0", TerminalStyle{Bold: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buffer TerminalBuffer
			buffer.Process([]byte("\x1b[" + tt.sequence + "mX"))
			if buffer.Text() != "X" || len(buffer.Styles) != 1 || buffer.Styles[0] != tt.want {
				t.Fatalf("text=%q styles=%+v want=%+v", buffer.Text(), buffer.Styles, tt.want)
			}
		})
	}
}

func TestVimScrollAtBottomPreservesStatus(t *testing.T) {
	var buffer TerminalBuffer
	buffer.SetRows(5)
	buffer.Process([]byte("\x1b[?1049hfirst\r\nsecond\r\nthird\r\nstatus\r\ncommand"))
	buffer.Process([]byte("\x1b[1;3r\x1b[3;1H\nnew\x1b[K"))
	if got, want := buffer.Text(), "second\nthird\nnew\nstatus\ncommand"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	row, column := buffer.CursorPosition()
	if row != 2 || column != 3 {
		t.Fatalf("cursor = %d,%d", row, column)
	}
}

func TestVimLineScrolling(t *testing.T) {
	for _, test := range []struct{ sequence, want string }{
		{"\x1b[2;1H\x1b[M", "first\nthird\n\nstatus\ncommand"},
		{"\x1b[2;1H\x1b[L", "first\n\nsecond\nstatus\ncommand"},
		{"\x1b[S", "second\nthird\n\nstatus\ncommand"},
		{"\x1b[T", "\nfirst\nsecond\nstatus\ncommand"},
		{"\x1b[1;1H\x1bM", "\nfirst\nsecond\nstatus\ncommand"},
		{"\x1b[99S", "\n\n\nstatus\ncommand"},
		{"\x1b[4;1H\x1b[M", "first\nsecond\nthird\nstatus\ncommand"},
	} {
		t.Run(test.sequence, func(t *testing.T) {
			var buffer TerminalBuffer
			buffer.SetRows(5)
			buffer.Process([]byte("\x1b[?1049hfirst\r\n\x1b[31msecond\x1b[0m\r\nthird\r\nstatus\r\ncommand\x1b[1;3r"))
			buffer.Process([]byte(test.sequence))
			if got := buffer.Text(); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
			if len(buffer.Styles) != len(buffer.Characters) {
				t.Fatal("styles out of sync")
			}
			for i, character := range buffer.Characters {
				if character == 's' && i+1 < len(buffer.Characters) && buffer.Characters[i+1] == 'e' && buffer.Styles[i].Foreground != 2 {
					t.Fatal("scrolled line lost its color")
				}
			}
		})
	}
}

func TestAlternateScreenDefaultScrollBoundary(t *testing.T) {
	var buffer TerminalBuffer
	buffer.SetRows(3)
	buffer.Process([]byte("$ vim\x1b[?1049hone\r\ntwo\r\nthree\r\nfour"))
	if got := buffer.Text(); got != "two\nthree\nfour" {
		t.Fatalf("got %q", got)
	}
	buffer.Process([]byte("\x1b[?1049l\r\n$ "))
	if got := buffer.Text(); got != "$ vim\n$ " {
		t.Fatalf("got %q", got)
	}
}

func TestVimScrollRegionResize(t *testing.T) {
	var buffer TerminalBuffer
	buffer.SetRows(5)
	buffer.Process([]byte("\x1b[?1049hheader\r\none\r\ntwo\r\nstatus\r\ncommand\x1b[2;3r\x1b[S"))
	if got := buffer.Text(); got != "header\ntwo\n\nstatus\ncommand" {
		t.Fatalf("got %q", got)
	}
	// Repeated output at the same size must not reset Vim's margins.
	buffer.SetRows(5)
	buffer.Process([]byte("\x1b[3;1H\nnew"))
	if got := buffer.Text(); got != "header\n\nnew\nstatus\ncommand" {
		t.Fatalf("got %q", got)
	}
	// A resize resets to the new screen height until Vim supplies new margins.
	buffer.SetRows(6)
	buffer.Process([]byte("\x1b[6;1Hbottom\r\nnext"))
	if got := buffer.Text(); got != "\nnew\nstatus\ncommand\nbottom\nnext" {
		t.Fatalf("got %q", got)
	}
}

func TestTerminalReverseVideoReset(t *testing.T) {
	var buffer TerminalBuffer
	buffer.Process([]byte("\x1b[7mA\x1b[27mB\x1b[7mC\x1b[0mD"))
	for i, want := range []bool{true, false, true, false} {
		if buffer.Styles[i].Reverse != want {
			t.Fatalf("style %d reverse = %v, want %v", i, buffer.Styles[i].Reverse, want)
		}
	}
}
