package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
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

func TestTerminalDisplayPreservesUnderscore(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()
	a.appendOutput("jbr_err_pid2406.log\n")
	got := a.terminal.Text()
	if !strings.Contains(got, "jbr_err_pid2406.log") {
		t.Fatalf("display text = %q, want underscore preserved", got)
	}
}

type mockTerminalSession struct {
	written []byte
}

func (m *mockTerminalSession) Write(data []byte) error {
	m.written = append(m.written, data...)
	return nil
}
func (m *mockTerminalSession) Wait() error  { return nil }
func (m *mockTerminalSession) Close() error { return nil }

func TestQuickCommandsInitialStateAndExecution(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()

	if len(a.quickCommands) == 0 {
		t.Fatal("expected default quick commands, got none")
	}
	if len(a.quickCommandsBox.Objects) != len(a.quickCommands) {
		t.Fatalf("buttons count = %d, want %d", len(a.quickCommandsBox.Objects), len(a.quickCommands))
	}

	mock := &mockTerminalSession{}
	a.client = mock

	firstBtn := a.quickCommandsBox.Objects[0].(*quickCommandButton)
	test.Tap(firstBtn)

	expectedCommand := a.quickCommands[0].Command + "\n"
	if string(mock.written) != expectedCommand {
		t.Fatalf("written = %q, want %q", string(mock.written), expectedCommand)
	}
}

func TestTerminalHeaderConnectionNameAndFullScreenButton(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()

	if a.connTitle == nil || a.connTitle.Text != "本机终端" {
		t.Fatalf("expected initial connection title to be '本机终端', got %v", a.connTitle)
	}

	terminalPanel := a.terminalCard.Content.(*fyne.Container)
	for i, obj := range terminalPanel.Objects {
		t.Logf("terminalPanel.Objects[%d] = %T", i, obj)
	}
	// Let's find fullScreenBtn anywhere in terminalPanel
	var fullScreenBtn *widget.Button
	var searchBtn func(fyne.CanvasObject)
	searchBtn = func(obj fyne.CanvasObject) {
		if btn, ok := obj.(*widget.Button); ok {
			if btn.Text == "全屏" || btn.Text == "退出全屏" {
				fullScreenBtn = btn
				return
			}
		}
		if c, ok := obj.(*fyne.Container); ok {
			for _, child := range c.Objects {
				searchBtn(child)
			}
		}
	}
	searchBtn(terminalPanel)
	if fullScreenBtn == nil {
		t.Fatalf("expected button in terminal header, but none found")
	}
	if fullScreenBtn.Text != "全屏" {
		t.Fatalf("expected button text to be '全屏', got %q", fullScreenBtn.Text)
	}

	// Test toggle
	test.Tap(fullScreenBtn)
	if fullScreenBtn.Text != "退出全屏" {
		t.Fatalf("expected button text to be '退出全屏' after toggle, got %q", fullScreenBtn.Text)
	}
	test.Tap(fullScreenBtn)
	if fullScreenBtn.Text != "全屏" {
		t.Fatalf("expected button text to be '全屏' after toggle back, got %q", fullScreenBtn.Text)
	}

	// Test connection title updates
	a.setConnectionTitle("生产服务器")
	if a.connTitle.Text != "生产服务器" {
		t.Fatalf("expected connection title '生产服务器', got %q", a.connTitle.Text)
	}

	// Test tab close button
	if a.tabCloseBtn == nil {
		t.Fatal("expected tabCloseBtn to be initialized, got nil")
	}
	mock := &mockTerminalSession{}
	a.client = mock
	a.sessionKind = "local"
	test.Tap(a.tabCloseBtn)
	if a.connTitle.Text != "未连接" {
		t.Fatalf("expected connection title '未连接' after closing tab, got %q", a.connTitle.Text)
	}
	if a.client != nil {
		t.Fatal("expected client to be nil after closing active terminal")
	}
}

