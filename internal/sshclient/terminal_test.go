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
