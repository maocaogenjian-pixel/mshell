package ui

import (
	"image/png"
	"os"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"mshell/internal/config"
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

func TestTerminalDimensionsGrowWithViewport(t *testing.T) {
	smallRows, smallColumns := terminalDimensions(fyne.NewSize(800, 500))
	largeRows, largeColumns := terminalDimensions(fyne.NewSize(1600, 1000))
	if largeRows <= smallRows || largeColumns <= smallColumns {
		t.Fatalf("terminal dimensions did not grow: small=%dx%d large=%dx%d", smallRows, smallColumns, largeRows, largeColumns)
	}
}

type mockTerminalSession struct {
	written []byte
	rows    int
	columns int
}

func (m *mockTerminalSession) Write(data []byte) error {
	m.written = append(m.written, data...)
	return nil
}
func (m *mockTerminalSession) Resize(rows, columns int) error {
	m.rows, m.columns = rows, columns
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
	a.terminal.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if fullScreenBtn.Text != "全屏" {
		t.Fatalf("expected Escape to leave fullscreen, got button text %q", fullScreenBtn.Text)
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

func TestMultiTabCreationSwitchAndClose(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()

	if len(a.tabs) != 1 {
		t.Fatalf("expected initial tab count 1, got %d", len(a.tabs))
	}
	tab1 := a.tabs[0]
	if tab1.title != "本机终端" {
		t.Fatalf("expected tab 1 title '本机终端', got %q", tab1.title)
	}
	if a.activeTabID != tab1.id {
		t.Fatalf("expected activeTabID %s, got %s", tab1.id, a.activeTabID)
	}

	// Click "+" button to open a second tab
	if a.newTabBtn == nil {
		t.Fatal("expected newTabBtn to be initialized, got nil")
	}
	test.Tap(a.newTabBtn)

	if len(a.tabs) != 2 {
		t.Fatalf("expected tab count 2 after tapping newTabBtn, got %d", len(a.tabs))
	}
	tab2 := a.tabs[1]
	if tab2.title != "本机终端 2" {
		t.Fatalf("expected tab 2 title '本机终端 2', got %q", tab2.title)
	}
	if a.activeTabID != tab2.id {
		t.Fatalf("expected activeTabID to be tab2 %s, got %s", tab2.id, a.activeTabID)
	}

	// Verify terminal output isolation between tabs
	a.appendTabOutput(tab1, "hello tab 1")
	a.appendTabOutput(tab2, "hello tab 2")

	if tab1.output.Text() != "hello tab 1" {
		t.Fatalf("tab1 plain text mismatch: got %q", tab1.output.Text())
	}
	if tab2.output.Text() != "hello tab 2" {
		t.Fatalf("tab2 plain text mismatch: got %q", tab2.output.Text())
	}

	// Switch back to tab 1
	a.selectTab(tab1.id)
	if a.activeTabID != tab1.id {
		t.Fatalf("expected activeTabID %s, got %s", tab1.id, a.activeTabID)
	}
	if a.connTitle.Text != "本机终端" {
		t.Fatalf("expected connTitle '本机终端', got %q", a.connTitle.Text)
	}

	// Close tab 1; tab 2 should become active
	a.closeTab(tab1.id)
	if len(a.tabs) != 1 {
		t.Fatalf("expected tab count 1 after closing tab 1, got %d", len(a.tabs))
	}
	if a.activeTabID != tab2.id {
		t.Fatalf("expected activeTabID %s, got %s", tab2.id, a.activeTabID)
	}
	if a.connTitle.Text != "本机终端 2" {
		t.Fatalf("expected connTitle '本机终端 2', got %q", a.connTitle.Text)
	}

	// Close remaining tab 2; should reset to '未连接'
	a.closeTab(tab2.id)
	if len(a.tabs) != 1 {
		t.Fatalf("expected single tab remaining in reset state, got %d", len(a.tabs))
	}
	if a.connTitle.Text != "未连接" {
		t.Fatalf("expected connTitle '未连接', got %q", a.connTitle.Text)
	}
}

func TestCaptureAppUI(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	w.Resize(fyne.NewSize(1000, 640))
	a := &application{window: w, selected: -1}
	a.build()

	tab2 := a.createTab("生产服务器-Web", "ssh", config.Session{})
	tab3 := a.createTab("测试环境-DB", "ssh", config.Session{})
	a.tabs = append(a.tabs, tab2, tab3)
	a.renderTabBar()
	a.selectTab(tab2.id)

	img := w.Canvas().Capture()
	f, err := os.Create("/Users/admin/.gemini/antigravity/brain/cef4795c-4253-4ef0-807d-1832e50afdec/scratch/multi_tab_ui_preview.png")
	if err == nil {
		defer f.Close()
		_ = png.Encode(f, img)
	}
}
