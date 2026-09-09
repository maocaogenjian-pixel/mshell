package ui

import (
	"testing"

	"fyne.io/fyne/v2/test"
)

func TestAuthenticationFieldsSwitchVisibility(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	w := test.NewWindow(nil)
	defer w.Close()

	a := &application{window: w, selected: -1}
	a.build()
	if a.terminal.TabWidth != 8 {
		t.Fatalf("terminal tab width = %d, want 8", a.terminal.TabWidth)
	}
	if !a.passwordRow.Visible() || a.keyFormRow.Visible() || a.passphraseRow.Visible() {
		t.Fatal("password authentication fields have an unexpected initial state")
	}

	a.updateAuthFields("私钥")
	if a.passwordRow.Visible() || !a.keyFormRow.Visible() || !a.passphraseRow.Visible() {
		t.Fatal("private-key authentication fields did not switch correctly")
	}
}

func TestOutputBeforeFirstRenderDoesNotPanic(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	w := test.NewWindow(nil)
	defer w.Close()

	a := &application{window: w, selected: -1}
	a.build()
	// A local shell may print its prompt before TextGrid creates its renderer.
	a.appendOutput("local prompt$ ")
	if got := a.terminal.Text(); got != "local prompt$ " {
		t.Fatalf("terminal text = %q", got)
	}
}

func TestShellPrompt(t *testing.T) {
	if got := shellPrompt("root", "nj-web1-com"); got != "[root@nj-web1-com ~]#" {
		t.Fatalf("root prompt = %q", got)
	}
	if got := shellPrompt("deploy", "server"); got != "[deploy@server ~]$" {
		t.Fatalf("user prompt = %q", got)
	}
}

func TestTerminalDisplayKeepsUnderscoreVisible(t *testing.T) {
	got := terminalDisplayText("jbr_err_pid2406.log")
	if got != "jbrˍerrˍpid2406.log" {
		t.Fatalf("display text = %q", got)
	}
}
