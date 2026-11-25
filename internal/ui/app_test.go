package ui

import (
	"fmt"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"mshell/internal/config"
	"mshell/internal/sshclient"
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

func TestSessionListDisplaysOnlyName(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()
	a.sessions = []config.Session{{Name: "生产服务器", Folder: "生产环境", Host: "192.168.2.104", Port: 22, Username: "webuser"}}
	a.rebuildSessionRows()

	item := a.list.CreateItem()
	// Row 0 is the folder, row 1 is the session.
	a.list.UpdateItem(1, item)
	row, ok := item.(*sessionListRow)
	if !ok {
		t.Fatalf("list item type = %T", item)
	}
	if row.label.Text != "生产服务器" {
		t.Fatalf("list label = %q", row.label.Text)
	}
	a.list.UpdateItem(0, item)
	if row.connectButton.Visible() || row.editButton.Visible() || row.deleteButton.Visible() {
		t.Fatal("unhovered folder row should hide all action buttons")
	}
	row.MouseIn(nil)
	if row.connectButton.Visible() || !row.editButton.Visible() || !row.deleteButton.Visible() {
		t.Fatal("hovered folder row should show only edit and delete actions")
	}

	a.list.UpdateItem(1, item)
	if row.connectButton.Visible() || row.editButton.Visible() || row.deleteButton.Visible() {
		t.Fatal("unhovered session row should hide all action buttons")
	}
	row.MouseIn(nil)
	if !row.connectButton.Visible() || !row.editButton.Visible() || !row.deleteButton.Visible() {
		t.Fatal("hovered session row should show connect, edit, and delete actions")
	}
}

func TestSessionFoldersGroupAndCollapse(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()
	a.sessions = []config.Session{
		{Name: "web-1", Folder: "生产环境"},
		{Name: "db-1", Folder: "生产环境"},
		{Name: "test-1", Folder: "测试环境"},
	}
	a.rebuildSessionRows()
	if len(a.sessionRows) != 5 {
		t.Fatalf("expanded rows = %d, want 5", len(a.sessionRows))
	}
	folder := a.sessionRows[0].folderName
	a.collapsedFolders[folder] = true
	a.rebuildSessionRows()
	if len(a.sessionRows) >= 5 {
		t.Fatalf("folder did not collapse: %#v", a.sessionRows)
	}
}

func TestUngroupedSessionsAppearFirstWithoutFolderRow(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()
	a.sessions = []config.Session{
		{Name: "生产服务器", Folder: "生产环境"},
		{Name: "本地测试"},
	}
	a.rebuildSessionRows()

	if len(a.sessionRows) != 3 {
		t.Fatalf("rows = %d, want 3", len(a.sessionRows))
	}
	if a.sessionRows[0].folder || a.sessionRows[0].label != "本地测试" {
		t.Fatalf("first row = %#v, want ungrouped session", a.sessionRows[0])
	}
	if a.sessionRows[0].nested {
		t.Fatal("ungrouped session should be displayed at the top level")
	}
	if !a.sessionRows[2].nested {
		t.Fatal("session inside a folder should remain indented")
	}
	for _, row := range a.sessionRows {
		if row.folder && row.folderName == "未分组" {
			t.Fatal("ungrouped folder row should not be displayed")
		}
	}
}

func TestFolderWithSessionsCannotBeDeleted(t *testing.T) {
	a := &application{sessions: []config.Session{{Name: "server", Folder: "生产环境"}}}
	if !a.folderHasSessions("生产环境") {
		t.Fatal("folder containing a session should be protected from deletion")
	}
	if a.folderHasSessions("空文件夹") {
		t.Fatal("empty folder should be deletable")
	}
}

func TestMoveSessionToFolderPersistsAssignment(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "sessions.json"))
	a := &application{
		store:    store,
		folders:  []string{"生产环境"},
		sessions: []config.Session{{Name: "server", Host: "127.0.0.1", Port: 22, Username: "root"}},
	}
	if err := a.moveSessionToFolder(0, "生产环境"); err != nil {
		t.Fatal(err)
	}
	if a.sessions[0].Folder != "生产环境" {
		t.Fatalf("folder = %q, want 生产环境", a.sessions[0].Folder)
	}
	saved, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].Folder != "生产环境" {
		t.Fatalf("saved sessions = %#v", saved)
	}
}

func TestRecentSessionsAreNewestFirstAndLimited(t *testing.T) {
	a := &application{sessions: []config.Session{
		{ID: "old", Name: "old", LastConnectedAt: 10},
		{ID: "never", Name: "never"},
		{ID: "new", Name: "new", LastConnectedAt: 30},
		{ID: "middle", Name: "middle", LastConnectedAt: 20},
	}}
	recent := a.recentSessions(2)
	if len(recent) != 2 || recent[0].ID != "new" || recent[1].ID != "middle" {
		t.Fatalf("recent sessions = %#v", recent)
	}
}

func TestSuccessfulConnectionTimestampIsPersisted(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "sessions.json"))
	a := &application{
		store: store,
		sessions: []config.Session{{
			ID: "server-1", Name: "server", Host: "127.0.0.1", Port: 22, Username: "root", AuthMethod: "password",
		}},
	}
	if err := a.markSessionConnected("server-1"); err != nil {
		t.Fatal(err)
	}
	if a.sessions[0].LastConnectedAt == 0 {
		t.Fatal("connection timestamp was not recorded")
	}
	saved, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].LastConnectedAt == 0 {
		t.Fatalf("saved sessions = %#v", saved)
	}
}

func TestSessionListRowDoubleTapConnects(t *testing.T) {
	connectedID := -1
	row := newSessionListRow(nil, func(id widget.ListItemID) { connectedID = id }, nil, nil)
	row.id = 3
	test.DoubleTap(row)
	if connectedID != 3 {
		t.Fatalf("connected session = %d, want 3", connectedID)
	}
}

func TestSessionRowUsesMoveCursorWhenDraggable(t *testing.T) {
	row := newSessionListRow(nil, nil, nil, nil)
	dragging := false
	row.dragCursorActive = func() bool { return dragging }
	if row.Cursor() != desktop.DefaultCursor {
		t.Fatal("session row should use the default cursor before dragging")
	}
	dragging = true
	if row.Cursor() != sessionMoveCursor {
		t.Fatal("session row should use the four-way cursor while dragging")
	}
}

func TestSessionRowProvidesInlineActions(t *testing.T) {
	connected, edited, deleted := -1, -1, -1
	row := newSessionListRow(nil,
		func(id widget.ListItemID) { connected = id },
		func(id widget.ListItemID) { edited = id },
		func(id widget.ListItemID) { deleted = id },
	)
	row.id = 2
	test.Tap(row.connectButton)
	test.Tap(row.editButton)
	test.Tap(row.deleteButton)
	if connected != 2 || edited != 2 || deleted != 2 {
		t.Fatalf("inline actions = connect:%d edit:%d delete:%d", connected, edited, deleted)
	}
}

func TestEditingSessionKeepsSavedPasswordHiddenAndReusable(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()
	a.sessions = []config.Session{{
		ID: "saved", Name: "server", Host: "example.com", Port: 22,
		Username: "root", AuthMethod: "password", Password: "saved-secret",
	}}

	a.selectSession(0)
	if a.password.Text != "" {
		t.Fatal("saved password should not be filled into the edit form")
	}
	session, err := a.formSession()
	if err != nil {
		t.Fatal(err)
	}
	if session.Password != "saved-secret" {
		t.Fatalf("form password = %q, want saved password", session.Password)
	}

	a.password.SetText("replacement")
	session, err = a.formSession()
	if err != nil {
		t.Fatal(err)
	}
	if session.Password != "replacement" {
		t.Fatalf("form password = %q, want replacement", session.Password)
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

func TestAppendBoundedKeepsNewestOutput(t *testing.T) {
	queue := appendBounded([]byte("123456"), []byte("789"), 8)
	if got := string(queue); got != "23456789" {
		t.Fatalf("unexpected bounded queue: got %q", got)
	}

	queue = appendBounded(queue, []byte("abcdefghijk"), 8)
	if got := string(queue); got != "defghijk" {
		t.Fatalf("oversized write should keep its newest bytes: got %q", got)
	}
}

func TestTerminalRetainedHistoryIsAllScrollable(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	window := test.NewWindow(terminal)
	defer window.Close()
	window.Resize(fyne.NewSize(600, 150))
	tab := &terminalTab{id: "history", terminal: terminal}
	tab.output.MaxCharacters = maxTerminalCharacters
	a := &application{tabs: []*terminalTab{tab}, activeTabID: tab.id}
	for i := 0; i < 2000; i++ {
		a.appendTabOutput(tab, fmt.Sprintf("line %04d: previous output\r\n", i))
	}
	retained := tab.output.Text()
	if len(tab.output.CharactersSlice()) > maxTerminalCharacters {
		t.Fatal("output exceeded the history buffer limit")
	}
	if got := string(terminal.renderCharacters); got != retained {
		t.Fatal("the display hid retained history")
	}
	if len(terminal.Rows) <= 400 {
		t.Fatal("history was limited to the latest 400 rows")
	}
	terminal.scrollViewport.ScrollToTop()
	terminal.refreshVisibleRows()
	if terminal.scrollViewport.Offset.Y != 0 || terminal.followingOutput() {
		t.Fatal("cannot reach the oldest retained output")
	}
	if !strings.HasPrefix(terminal.Text(), strings.SplitN(retained, "\n", 2)[0]) {
		t.Fatal("oldest retained output is missing from the grid")
	}
}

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

func TestActiveTabConnectsVisuallyToTerminal(t *testing.T) {
	tab := newTabItemWidget("server", true, statusConnectedColor, nil, nil)
	renderer := tab.CreateRenderer().(*tabItemRenderer)
	size := fyne.NewSize(160, 32)
	renderer.Layout(size)
	if renderer.bg.FillColor != terminalBackgroundColor {
		t.Fatalf("active tab background = %#v, terminal = %#v", renderer.bg.FillColor, terminalBackgroundColor)
	}
	if renderer.bg.Size().Height != size.Height {
		t.Fatalf("active tab background height = %v, want %v", renderer.bg.Size().Height, size.Height)
	}
	if renderer.bottomBridge.FillColor != terminalBackgroundColor || renderer.bottomBridge.Position().Y >= size.Height {
		t.Fatal("active tab bottom bridge does not merge into terminal")
	}
	inactive := newTabItemWidget("other", false, statusConnectedColor, nil, nil)
	inactiveRenderer := inactive.CreateRenderer().(*tabItemRenderer)
	inactiveRenderer.Layout(size)
	if inactiveRenderer.bg.Size().Height >= size.Height {
		t.Fatal("inactive tab should preserve its bottom spacing")
	}
	_, _, _, alpha := inactiveRenderer.bottomBridge.FillColor.RGBA()
	if alpha != 0 {
		t.Fatal("inactive tab should not paint a bottom bridge")
	}
}

func TestCloseTabsOnEitherSide(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()
	second := a.createTab("second", "local", config.Session{})
	third := a.createTab("third", "local", config.Session{})
	fourth := a.createTab("fourth", "local", config.Session{})
	a.tabs = append(a.tabs, second, third, fourth)

	a.closeTabsLeftOf(third.id)
	if len(a.tabs) != 2 || a.tabs[0].id != third.id || a.tabs[1].id != fourth.id {
		t.Fatalf("tabs after closing left = %#v", a.tabs)
	}

	left := a.createTab("left", "local", config.Session{})
	a.tabs = append([]*terminalTab{left}, a.tabs...)
	a.closeTabsRightOf(third.id)
	if len(a.tabs) != 2 || a.tabs[0].id != left.id || a.tabs[1].id != third.id {
		t.Fatalf("tabs after closing right = %#v", a.tabs)
	}
}

func TestTabSecondaryTapIsHandled(t *testing.T) {
	called := false
	tab := newTabItemWidget("server", false, statusConnectedColor, nil, nil)
	tab.onSecondary = func(*fyne.PointEvent) { called = true }
	tab.TappedSecondary(&fyne.PointEvent{})
	if !called {
		t.Fatal("secondary tap did not open the tab menu")
	}
}

func TestSessionManagerOpensFromFolderButton(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()

	if a.managerBtn == nil {
		t.Fatal("session manager folder button was not created")
	}
	if a.managerDialog != nil {
		t.Fatal("session manager should be closed initially")
	}
	test.Tap(a.managerBtn)
	if a.managerDialog == nil {
		t.Fatal("folder button did not open session manager")
	}
	a.managerDialog.Hide()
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

func TestBackgroundTabDoesNotRenderUntilSelected(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()

	tab1 := a.activeTab()
	tab2 := a.createTab("远程服务器", "ssh", config.Session{})
	a.tabs = append(a.tabs, tab2)

	// active tab is tab1
	a.appendTabOutput(tab2, "background output line 1\n")
	if !tab2.dirty {
		t.Fatal("expected tab2 to be marked dirty when receiving background output")
	}
	if tab2.terminal.Text() != "" {
		t.Fatalf("expected tab2 terminal not to render in background, got %q", tab2.terminal.Text())
	}

	// Switch to tab2
	a.selectTab(tab2.id)
	if tab2.dirty {
		t.Fatal("expected tab2 dirty flag to be cleared after selectTab")
	}
	if !strings.Contains(tab2.terminal.Text(), "background output line 1") {
		t.Fatalf("expected tab2 terminal to render after selection, got %q", tab2.terminal.Text())
	}
	_ = tab1
}

type asyncMockSession struct {
	mockTerminalSession
	writeCh chan []byte
}

type closingMockSession struct {
	mockTerminalSession
	closed bool
}

func (m *closingMockSession) Close() error {
	m.closed = true
	return nil
}

func TestConnectionPreservesFocusedTab(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		connected  bool
	}{
		{"local", "local", true},
		{"ssh", "ssh", true},
		{"disconnected ssh", "ssh", false},
		{"starting local", "local", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := test.NewWindow(nil)
			defer w.Close()
			a := &application{window: w, selected: -1}
			a.build()
			defer a.closeSession()
			first := a.activeTab()
			focused := a.createTab("focused", tc.kind, config.Session{})
			last := a.createTab("last", "ssh", config.Session{})
			a.tabs = append(a.tabs, focused, last)
			a.selectTab(focused.id)
			oldClient := &closingMockSession{}
			if tc.connected {
				focused.client = oldClient
			}
			a.appendTabOutput(focused, "existing output\n")
			session := config.Session{Name: "new server", Host: "example.test", Port: 22}
			replacement := a.prepareConnectionTab(session)
			if len(a.tabs) != 4 || a.tabs[0] != first || a.tabs[1] != focused || a.tabs[2] != replacement || a.tabs[3] != last {
				t.Fatal("connection did not open beside the focused tab")
			}
			if oldClient.closed || a.activeTab() != replacement || w.Canvas().Focused() != replacement.terminal {
				t.Fatal("previous session was closed or new terminal did not receive focus")
			}
			if !strings.Contains(focused.terminal.Text(), "existing output") {
				t.Fatal("previous terminal lost its output")
			}
			if replacement.session != session || replacement.kind != "ssh" {
				t.Fatal("replacement lost SSH session information")
			}
			a.selectTab(focused.id)
			if a.activeTab() != focused || (tc.connected && a.client != oldClient) {
				t.Fatal("previous terminal could not be selected with its original client")
			}
		})
	}
}

func TestConnectionReusesFocusedEmptyTab(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()
	defer a.closeSession()
	a.closeTab(a.activeTabID)
	empty := a.activeTab()
	last := a.createTab("last", "ssh", config.Session{})
	a.tabs = append(a.tabs, last)
	session := config.Session{Name: "new server", Host: "example.test", Port: 22}
	connected := a.prepareConnectionTab(session)
	if len(a.tabs) != 2 || a.tabs[0] != connected || a.tabs[1] != last || a.getTab(empty.id) != nil {
		t.Fatal("connection did not reuse the focused empty tab in place")
	}
	if a.activeTab() != connected || w.Canvas().Focused() != connected.terminal || connected.session != session {
		t.Fatal("new connection lost its session or focus")
	}
}

func TestDisconnectPreservesSessionAndFocus(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()
	defer a.closeSession()
	tab := a.activeTab()
	tab.kind = "ssh"
	tab.session = config.Session{Name: "server", Host: "example.test", Port: 22}
	session := tab.session
	client := &closingMockSession{}
	tab.client = client
	a.client = client
	a.disconnect()
	if !client.closed || len(a.tabs) != 1 || a.activeTab() != tab {
		t.Fatal("disconnect should close the connection and retain its tab")
	}
	a.finishTabDisconnect(tab, client, "ssh", nil)
	if tab.client != nil || a.client != nil || tab.session != session || tab.kind != "ssh" {
		t.Fatal("disconnected tab must retain its session for reconnect")
	}
	// Match logical output: a narrow viewport can soft-wrap the reconnect prompt.
	if w.Canvas().Focused() != tab.terminal || !strings.Contains(string(tab.terminal.renderCharacters), "按回车重新连接") {
		t.Fatal("disconnected terminal should have keyboard focus and reconnect prompt")
	}
}

func (m *asyncMockSession) Write(data []byte) error {
	cp := make([]byte, len(data))
	copy(cp, data)
	m.writeCh <- cp
	return nil
}

func TestSendTerminalInputNonBlocking(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1}
	a.build()

	mock := &asyncMockSession{writeCh: make(chan []byte, 10)}
	tab := a.activeTab()
	tab.client = mock

	a.sendTerminalInput([]byte("echo hello\r"))

	select {
	case data := <-mock.writeCh:
		if string(data) != "echo hello\r" {
			t.Fatalf("expected input 'echo hello\\r', got %q", string(data))
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for input delivered to tab.client")
	}
}

func TestTerminalCursorScrollsWithTextAndIsClipped(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w}
	tab := a.createTab("terminal", "ssh", config.Session{})
	a.tabs = []*terminalTab{tab}
	a.activeTabID = tab.id
	defer func() {
		tab.inputCloseOnce.Do(func() { close(tab.inputStop) })
		tab.resizeMu.Lock()
		if tab.resizeTimer != nil {
			tab.resizeTimer.Stop()
		}
		tab.resizeMu.Unlock()
	}()
	w.SetContent(tab.terminalViewport)
	w.Resize(fyne.NewSize(600, 300))
	tab.client = &mockTerminalSession{}
	a.appendTabOutput(tab, strings.Repeat("previous output\r\n", 60)+"$ ")
	// Put the caret a few rows above the bottom to observe it moving before
	// it leaves the viewport. No output arrives during the scroll operations.
	a.updateTabTerminalCursorAt(tab, 57, 2)
	cursorPixels := func() (count int, meanY float32) {
		img := w.Canvas().Capture()
		totalY := 0
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
			for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
				if color.NRGBAModel.Convert(img.At(x, y)) == terminalCursorColor {
					count++
					totalY += y
				}
			}
		}
		if count > 0 {
			meanY = float32(totalY) / float32(count)
		}
		return
	}
	count, originalY := cursorPixels()
	if count == 0 {
		t.Fatal("caret is not visible before scrolling")
	}
	scroll := tab.terminal.scrollViewport
	height := terminalCellSize().Height
	scroll.ScrollToOffset(scroll.Offset.Subtract(fyne.NewPos(0, height)))
	count, scrolledY := cursorPixels()
	if count == 0 || scrolledY-originalY != height {
		t.Fatalf("caret moved by %v pixels, want %v", scrolledY-originalY, height)
	}
	scroll.ScrollToTop()
	// A blink must not paint the offscreen caret over historical output.
	a.setTabTerminalCursorVisible(tab, true)
	if count, _ := cursorPixels(); count != 0 {
		t.Fatal("offscreen caret remained visible over scrollback")
	}
	a.appendTabOutput(tab, "new output\r\n$ ")
	if count, _ := cursorPixels(); count != 0 {
		t.Fatal("output restored the caret over scrollback")
	}
	scroll.ScrollToBottom()
	if count, _ := cursorPixels(); count == 0 {
		t.Fatal("caret did not return when scrolling back to the prompt")
	}
}

func TestDisconnectedSSHInputIsNotQueued(t *testing.T) {
	w := test.NewWindow(nil)
	defer w.Close()
	a := &application{window: w, selected: -1, connecting: true}
	a.build()

	tab := a.activeTab()
	tab.kind = "ssh"
	tab.client = nil

	a.sendTerminalInput([]byte("ignored"))
	if got := len(tab.inputQueue); got != 0 {
		t.Fatalf("disconnected SSH input queue length = %d, want 0", got)
	}

	// connecting=true prevents a real connection attempt while still verifying
	// that Enter follows the disconnected-session path without being queued.
	a.sendTerminalInput([]byte("\r"))
	if got := len(tab.inputQueue); got != 0 {
		t.Fatalf("reconnect Enter queue length = %d, want 0", got)
	}
}

func TestExtendedTerminalColorsReachGrid(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	var buffer sshclient.TerminalBuffer
	buffer.Process([]byte("\x1b[38;5;33mdir\x1b[0m \x1b[38;2;12;34;56;48;5;196mlink\x1b[0m plain"))
	updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), true)
	first := terminal.Rows[0].Cells[0].Style
	if got := first.TextColor(); got != terminalDirectoryColor {
		t.Fatalf("directory color=%v", got)
	}
	link := terminal.Rows[0].Cells[4].Style
	if got := link.TextColor(); got != (color.NRGBA{R: 12, G: 34, B: 56, A: 255}) {
		t.Fatalf("link color=%v", got)
	}
	if got := link.BackgroundColor(); got != (color.NRGBA{R: 255, G: 0, B: 0, A: 255}) {
		t.Fatalf("background=%v", got)
	}
	if terminal.Rows[0].Cells[9].Style != nil {
		t.Fatal("color reset did not restore default text")
	}
	if got := terminalANSIColor(256); got != (color.NRGBA{R: 238, G: 238, B: 238, A: 255}) {
		t.Fatalf("grayscale color=%v", got)
	}
}

func BenchmarkBackgroundTerminalOutput(b *testing.B) {
	app := test.NewApp()
	defer app.Quit()
	a := &application{}
	tab := &terminalTab{terminal: newInteractiveTerminal(nil)}
	tab.output.MaxCharacters = maxTerminalCharacters
	chunk := []byte(strings.Repeat("continuous output line\r\n", 128))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tab.outputFlushScheduled = true
		a.queueTabOutput(tab, chunk)
		a.flushTabOutputQueue(tab)
	}
}

func BenchmarkPausedTerminalRowSnapshot(b *testing.B) {
	terminal := &interactiveTerminal{}
	terminal.Rows = make([]widget.TextGridRow, 400)
	for i := range terminal.Rows {
		terminal.Rows[i].Cells = make([]widget.TextGridCell, 80)
		for j := range terminal.Rows[i].Cells {
			terminal.Rows[i].Cells[j].Rune = 'x'
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	var storage []uint64
	for i := 0; i < b.N; i++ {
		storage = terminal.rowSignatures(storage)
	}
}

func TestTerminalLongLineStorageIsReleasedAfterRewrite(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	terminal := newInteractiveTerminal(nil)
	updateTerminalGrid(terminal, []rune(strings.Repeat("x", 2000)), nil, true)
	updateTerminalGrid(terminal, []rune("prompt"), nil, true)
	if terminal.Text() != "prompt" {
		t.Fatalf("rewritten text=%q", terminal.Text())
	}
	if cap(terminal.Rows[0].Cells) > 256 {
		t.Fatalf("short line retained %d cells", cap(terminal.Rows[0].Cells))
	}
}

func TestReusedOutputBatchesPreserveTextAndReleaseBursts(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	a := &application{}
	tab := &terminalTab{terminal: newInteractiveTerminal(nil)}
	tab.output.MaxCharacters = maxTerminalCharacters
	var want strings.Builder
	for i := 0; i < 20; i++ {
		chunk := fmt.Sprintf("batch %d\r\n", i)
		want.WriteString(fmt.Sprintf("batch %d\n", i))
		tab.outputFlushScheduled = true
		a.queueTabOutput(tab, []byte(chunk))
		a.flushTabOutputQueue(tab)
	}
	if tab.output.Text() != want.String() {
		t.Fatalf("batch output=%q", tab.output.Text())
	}
	if len(tab.outputQueueSpare) != 0 || cap(tab.outputQueueSpare) == 0 {
		t.Fatal("ordinary output batch was not recycled")
	}
	tab.outputFlushScheduled = true
	a.queueTabOutput(tab, []byte(strings.Repeat("x", 128*1024)))
	a.flushTabOutputQueue(tab)
	if tab.outputQueueSpare != nil {
		t.Fatal("large output burst was retained")
	}
}

func TestSessionCopyButtonDuplicatesInSameFolder(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	window := test.NewWindow(nil)
	defer window.Close()
	store := config.NewStore(filepath.Join(t.TempDir(), "sessions.json"))
	a := &application{window: window, store: store, selected: -1}
	a.build()
	original := config.Session{ID: "original", Name: "生产服务器", Folder: "生产环境", Host: "192.0.2.10", Port: 2222, Username: "admin", AuthMethod: "password", Password: "test-password", PrivateKeyPath: "/test/key", HostKeyFingerprint: "SHA256:test", LastConnectedAt: 123}
	a.sessions = []config.Session{original, {ID: "other", Name: "另一台", Folder: "生产环境"}}
	a.rebuildSessionRows()
	item := a.list.CreateItem().(*sessionListRow)
	a.list.UpdateItem(0, item)
	item.MouseIn(nil)
	if item.copyButton.Visible() {
		t.Fatal("folder has a copy button")
	}
	a.list.UpdateItem(1, item)
	item.MouseIn(nil)
	if !item.copyButton.Visible() || item.copyButton.Text != "" {
		t.Fatal("session copy button is missing")
	}
	test.Tap(item.copyButton)
	if len(a.sessions) != 3 {
		t.Fatalf("session count=%d", len(a.sessions))
	}
	duplicate := a.sessions[1]
	if duplicate.ID == "" || duplicate.ID == original.ID {
		t.Fatal("copy did not get a new ID")
	}
	if duplicate.Name != "生产服务器（副本）" || duplicate.LastConnectedAt != 0 {
		t.Fatalf("copy metadata=%+v", duplicate)
	}
	duplicate.ID = original.ID
	duplicate.Name = original.Name
	duplicate.LastConnectedAt = original.LastConnectedAt
	if duplicate != original {
		t.Fatal("copy did not retain the original connection settings")
	}
	if a.sessions[0] != original || a.sessions[2].ID != "other" {
		t.Fatal("copy moved or changed original sessions")
	}
	stored, err := store.Load()
	if err != nil || len(stored) != 3 {
		t.Fatalf("saved copies=%d err=%v", len(stored), err)
	}
	_, err = a.duplicateSession(0)
	if err != nil || a.sessions[1].Name != "生产服务器（副本） 2" {
		t.Fatal("repeated copy did not use a unique name")
	}
}

func TestCopySessionSaveFailureLeavesConfigurationIntact(t *testing.T) {
	dir := t.TempDir()
	blockingFile := filepath.Join(dir, "file")
	if err := os.WriteFile(blockingFile, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	original := config.Session{ID: "original", Name: "local", Folder: "", Host: "localhost", Port: 22}
	a := &application{store: config.NewStore(filepath.Join(blockingFile, "sessions.json")), sessions: []config.Session{original}}
	if _, err := a.duplicateSession(0); err == nil {
		t.Fatal("copy unexpectedly saved to invalid path")
	}
	if len(a.sessions) != 1 || a.sessions[0] != original {
		t.Fatal("failed save changed configuration")
	}
	a.store = nil
	if _, err := a.duplicateSession(0); err != nil || a.sessions[1].Folder != "" {
		t.Fatal("ungrouped copy did not remain ungrouped")
	}
}

func TestVimSearchHighlightColors(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()
	for _, tc := range []struct {
		name, sequence         string
		foreground, background color.Color
	}{
		{"yellow search", "48;5;11", terminalANSIColor(1), terminalANSIColor(12)},
		{"rgb yellow search", "48;2;255;255;0", terminalANSIColor(1), color.NRGBA{R: 255, G: 255, A: 255}},
		{"dark background", "44", terminalForegroundColor, terminalANSIColor(5)},
		{"explicit text", "31;48;5;11", terminalANSIColor(2), terminalANSIColor(12)},
		{"reverse default", "7", terminalBackgroundColor, terminalForegroundColor},
		{"reverse yellow", "33;7", terminalBackgroundColor, terminalANSIColor(4)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			terminal := newInteractiveTerminal(nil)
			var buffer sshclient.TerminalBuffer
			buffer.Process([]byte("\x1b[" + tc.sequence + "mpublic\x1b[0m/plain"))
			updateTerminalGrid(terminal, buffer.CharactersSlice(), buffer.StylesSlice(), true)
			style := terminal.Rows[0].Cells[0].Style
			if style.TextColor() != tc.foreground || style.BackgroundColor() != tc.background {
				t.Fatalf("highlight colors = %v / %v, want %v / %v", style.TextColor(), style.BackgroundColor(), tc.foreground, tc.background)
			}
			if terminal.Rows[0].Cells[6].Style != nil {
				t.Fatal("highlight leaked into normal text")
			}
		})
	}
}
