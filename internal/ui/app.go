package ui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"mshell/internal/config"
	"mshell/internal/localterminal"
	"mshell/internal/sshclient"
)

const maxTerminalCharacters = 250_000

type application struct {
	window fyne.Window
	store  *config.Store

	sessions    []config.Session
	selected    int
	client      terminalSession
	sessionKind string
	connecting  bool

	list             *widget.List
	name             *widget.Entry
	host             *widget.Entry
	port             *widget.Entry
	username         *widget.Entry
	auth             *widget.Select
	password         *widget.Entry
	keyPath          *widget.Entry
	passphrase       *widget.Entry
	passwordRow      *fyne.Container
	keyFormRow       *fyne.Container
	passphraseRow    *fyne.Container
	terminal         *interactiveTerminal
	terminalCursor   *canvas.Rectangle
	terminalViewport *fyne.Container
	quickCommands    []config.QuickCommand
	quickCommandsBox *fyne.Container
	connTitle        *widget.Label
	status           *widget.Label
	statusDot        *canvas.Circle
	tabCloseBtn      *widget.Button
	newTabBtn        *widget.Button
	connectBtn       *widget.Button
	disconnectBtn    *widget.Button
	lastSelectTime   time.Time
	settingsForm     fyne.CanvasObject
	settingsDialog   *dialog.CustomDialog
	mainSplit        *container.Split
	terminalCard     *widget.Card
	fullScreenBtn    *widget.Button
	terminalOnly     bool
	cursorBlinkStop  chan struct{}
	cursorBlinkPulse chan struct{}
	cursorBlinkClose sync.Once

	tabs              []*terminalTab
	activeTabID       string
	tabBarBox         *fyne.Container
	terminalContainer *fyne.Container

	outputMu             sync.Mutex
	output               sshclient.TerminalBuffer
	outputQueueMu        sync.Mutex
	outputQueue          []byte
	outputFlushScheduled bool
}

type terminalTab struct {
	id             string
	title          string
	kind           string // "local" or "ssh"
	client         terminalSession
	session        config.Session
	statusDotColor color.Color

	terminal         *interactiveTerminal
	terminalCursor   *canvas.Rectangle
	terminalViewport *fyne.Container

	outputMu             sync.Mutex
	output               sshclient.TerminalBuffer
	outputQueueMu        sync.Mutex
	outputQueue          []byte
	outputFlushScheduled bool

	resizeMu       sync.Mutex
	resizeTimer    *time.Timer
	desiredRows    int
	desiredColumns int
	appliedRows    int
	appliedColumns int
}

type tabOutputWriter struct {
	app *application
	tab *terminalTab
}

func (w tabOutputWriter) Write(data []byte) (int, error) {
	w.app.queueTabOutput(w.tab, data)
	return len(data), nil
}

type terminalSession interface {
	Write([]byte) error
	Resize(rows, columns int) error
	Wait() error
	Close() error
}

type tabCloseBtn struct {
	widget.BaseWidget
	onTapped func()
}

func newTabCloseBtn(onTapped func()) *tabCloseBtn {
	b := &tabCloseBtn{onTapped: onTapped}
	b.ExtendBaseWidget(b)
	return b
}

func (b *tabCloseBtn) Tapped(_ *fyne.PointEvent) {
	if b.onTapped != nil {
		b.onTapped()
	}
}

func (b *tabCloseBtn) CreateRenderer() fyne.WidgetRenderer {
	text := canvas.NewText("×", color.NRGBA{R: 160, G: 170, B: 185, A: 255})
	text.TextSize = 13
	text.TextStyle = fyne.TextStyle{Bold: true}
	text.Alignment = fyne.TextAlignCenter
	return &tabCloseBtnRenderer{btn: b, text: text}
}

type tabCloseBtnRenderer struct {
	btn  *tabCloseBtn
	text *canvas.Text
}

func (r *tabCloseBtnRenderer) Destroy() {}
func (r *tabCloseBtnRenderer) Layout(s fyne.Size) {
	r.text.Resize(s)
	r.text.Move(fyne.NewPos(0, 0))
}
func (r *tabCloseBtnRenderer) MinSize() fyne.Size {
	return fyne.NewSize(16, 16)
}
func (r *tabCloseBtnRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.text}
}
func (r *tabCloseBtnRenderer) Refresh() {
	r.text.Refresh()
}

type tabItemWidget struct {
	widget.BaseWidget
	title    string
	active   bool
	dotColor color.Color
	textSize fyne.Size
	onSelect func()
	onClose  func()
}

func newTabItemWidget(title string, active bool, dotColor color.Color, onSelect func(), onClose func()) *tabItemWidget {
	ts := fyne.MeasureText(title, 12, fyne.TextStyle{Bold: active})
	w := &tabItemWidget{
		title:    title,
		active:   active,
		dotColor: dotColor,
		textSize: ts,
		onSelect: onSelect,
		onClose:  onClose,
	}
	w.ExtendBaseWidget(w)
	return w
}

func (t *tabItemWidget) Tapped(_ *fyne.PointEvent) {
	if t.onSelect != nil {
		t.onSelect()
	}
}

func (t *tabItemWidget) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(color.NRGBA{R: 26, G: 29, B: 36, A: 255})
	bg.CornerRadius = 6
	bg.StrokeWidth = 1
	bg.StrokeColor = color.NRGBA{R: 45, G: 50, B: 62, A: 255}

	textColor := color.NRGBA{R: 148, G: 163, B: 184, A: 255}
	if t.active {
		bg.FillColor = color.NRGBA{R: 44, G: 50, B: 62, A: 255}
		bg.StrokeColor = color.NRGBA{R: 80, G: 92, B: 112, A: 255}
		textColor = color.NRGBA{R: 248, G: 250, B: 252, A: 255}
	}

	dot := canvas.NewCircle(t.dotColor)
	dotBox := container.NewGridWrap(fyne.NewSize(8, 8), dot)

	title := canvas.NewText(t.title, textColor)
	title.TextSize = 12
	title.TextStyle = fyne.TextStyle{Bold: t.active}

	closeBtn := newTabCloseBtn(t.onClose)
	closeBox := container.NewGridWrap(fyne.NewSize(16, 16), closeBtn)

	return &tabItemRenderer{
		tab:      t,
		bg:       bg,
		dotBox:   dotBox,
		title:    title,
		closeBox: closeBox,
	}
}

type tabItemRenderer struct {
	tab      *tabItemWidget
	bg       *canvas.Rectangle
	dotBox   *fyne.Container
	title    *canvas.Text
	closeBox *fyne.Container
}

func (r *tabItemRenderer) Destroy() {}

func (r *tabItemRenderer) Layout(s fyne.Size) {
	r.bg.Resize(s)
	r.bg.Move(fyne.NewPos(0, 0))

	dotSize := fyne.NewSize(8, 8)
	r.dotBox.Resize(dotSize)
	r.dotBox.Move(fyne.NewPos(10, (s.Height-dotSize.Height)/2))

	textSize := r.tab.textSize
	r.title.Resize(textSize)
	r.title.Move(fyne.NewPos(24, (s.Height-textSize.Height)/2))

	closeSize := fyne.NewSize(16, 16)
	r.closeBox.Resize(closeSize)
	r.closeBox.Move(fyne.NewPos(s.Width-closeSize.Width-6, (s.Height-closeSize.Height)/2))
}

func (r *tabItemRenderer) MinSize() fyne.Size {
	w := 10 + 8 + 6 + r.tab.textSize.Width + 8 + 16 + 8
	return fyne.NewSize(w, 28)
}

func (r *tabItemRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.dotBox, r.title, r.closeBox}
}

func (r *tabItemRenderer) Refresh() {
	if r.tab.active {
		r.bg.FillColor = color.NRGBA{R: 44, G: 50, B: 62, A: 255}
		r.bg.StrokeColor = color.NRGBA{R: 80, G: 92, B: 112, A: 255}
		r.title.Color = color.NRGBA{R: 248, G: 250, B: 252, A: 255}
		r.title.TextStyle = fyne.TextStyle{Bold: true}
	} else {
		r.bg.FillColor = color.NRGBA{R: 26, G: 29, B: 36, A: 255}
		r.bg.StrokeColor = color.NRGBA{R: 45, G: 50, B: 62, A: 255}
		r.title.Color = color.NRGBA{R: 148, G: 163, B: 184, A: 255}
		r.title.TextStyle = fyne.TextStyle{Bold: false}
	}
	r.title.Text = r.tab.title
	r.bg.Refresh()
	r.title.Refresh()
	r.dotBox.Refresh()
	r.closeBox.Refresh()
}

func Run() {
	store, err := config.DefaultStore()
	if err != nil {
		panic(err)
	}
	fyneApp := app.NewWithID("com.mshell.client")
	fyneApp.Settings().SetTheme(newAppTheme())
	w := fyneApp.NewWindow("MShell - SSH 客户端")
	a := &application{
		window: w, store: store, selected: -1,
		cursorBlinkStop: make(chan struct{}), cursorBlinkPulse: make(chan struct{}, 1),
	}
	a.output.MaxCharacters = maxTerminalCharacters
	a.build()
	if err := a.load(); err != nil {
		a.showError(err)
	}
	w.Resize(fyne.NewSize(1180, 760))
	w.SetCloseIntercept(func() {
		a.stopCursorBlink()
		a.closeSession()
		w.Close()
	})
	fyneApp.Lifecycle().SetOnStarted(func() {
		a.startCursorBlink()
		// Let Fyne create the TextGrid renderer before the local PTY can emit its
		// first prompt. TextGrid.ScrollToBottom requires that renderer.
		time.AfterFunc(150*time.Millisecond, func() { fyne.Do(a.startLocalShell) })
	})
	w.ShowAndRun()
}

func (a *application) build() {
	a.name = widget.NewEntry()
	a.name.SetPlaceHolder("例如：生产服务器")
	a.host = widget.NewEntry()
	a.host.SetPlaceHolder("IP 地址或域名")
	a.port = widget.NewEntry()
	a.port.SetText("22")
	a.username = widget.NewEntry()
	a.auth = widget.NewSelect([]string{"密码", "私钥"}, a.updateAuthFields)
	a.auth.SetSelected("密码")
	a.password = widget.NewPasswordEntry()
	a.password.SetPlaceHolder("仅保留在内存中，不会保存")
	a.keyPath = widget.NewEntry()
	a.keyPath.SetPlaceHolder("OpenSSH 私钥路径")
	chooseKey := widget.NewButtonWithIcon("选择", theme.FolderOpenIcon(), a.choosePrivateKey)
	keyPicker := container.NewBorder(nil, nil, nil, chooseKey, a.keyPath)
	a.passphrase = widget.NewPasswordEntry()
	a.passphrase.SetPlaceHolder("如私钥未加密，请留空")
	a.passwordRow = settingsField("密码", a.password)
	a.keyFormRow = settingsField("私钥文件", keyPicker)
	a.passphraseRow = settingsField("私钥密码", a.passphrase)

	generalFields := container.NewGridWithColumns(2,
		settingsField("会话名称", a.name), settingsField("主机地址", a.host),
		settingsField("端口", a.port), settingsField("用户名", a.username),
	)
	authFields := container.NewGridWithColumns(2, settingsField("认证方式", a.auth), a.passwordRow)
	form := container.NewVBox(
		widget.NewLabelWithStyle("基本信息", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewSeparator(),
		generalFields,
		widget.NewLabelWithStyle("认证信息", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewSeparator(),
		authFields,
		a.keyFormRow,
		a.passphraseRow,
	)
	a.settingsForm = container.NewPadded(form)

	a.list = widget.NewList(
		func() int { return len(a.sessions) },
		func() fyne.CanvasObject {
			name := widget.NewLabelWithStyle("会话", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			detail := widget.NewLabel("user@host:22")
			return container.NewVBox(name, detail)
		},
		func(id widget.ListItemID, object fyne.CanvasObject) {
			if id >= 0 && id < len(a.sessions) {
				item := object.(*fyne.Container)
				s := a.sessions[id]
				item.Objects[0].(*widget.Label).SetText(s.Name)
				item.Objects[1].(*widget.Label).SetText(fmt.Sprintf("%s@%s:%d", s.Username, s.Host, s.Port))
			}
		},
	)
	a.list.OnSelected = a.selectSession
	newBtn := widget.NewButtonWithIcon("新建会话", theme.ContentAddIcon(), func() {
		a.newSession()
		a.showConnectionSettings()
	})
	newBtn.Importance = widget.HighImportance
	editBtn := widget.NewButtonWithIcon("编辑", theme.DocumentCreateIcon(), a.showConnectionSettings)
	deleteBtn := widget.NewButtonWithIcon("删除", theme.DeleteIcon(), a.deleteCurrent)
	deleteBtn.Importance = widget.DangerImportance
	sidebarHeader := container.NewBorder(nil, nil,
		container.NewVBox(
			widget.NewLabelWithStyle("SSH 会话", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			widget.NewLabel("选择或创建一个远程连接"),
		), nil, nil)
	a.connectBtn = widget.NewButtonWithIcon("连接", theme.LoginIcon(), a.connect)
	a.connectBtn.Importance = widget.HighImportance
	a.disconnectBtn = widget.NewButtonWithIcon("断开", theme.LogoutIcon(), a.disconnect)
	a.disconnectBtn.Disable()
	sidebarActions := container.NewVBox(
		container.NewGridWithColumns(2, a.connectBtn, a.disconnectBtn),
		newBtn,
		container.NewGridWithColumns(2, editBtn, deleteBtn),
	)
	sidebarContent := container.NewBorder(sidebarHeader, sidebarActions, nil, nil, a.list)
	left := widget.NewCard("", "", sidebarContent)

	a.quickCommandsBox = container.NewHBox()
	if a.store != nil {
		cmds, err := a.store.LoadQuickCommands()
		if err == nil && len(cmds) > 0 {
			a.quickCommands = cmds
		} else {
			a.quickCommands = config.DefaultQuickCommands()
		}
	} else {
		a.quickCommands = config.DefaultQuickCommands()
	}
	a.refreshQuickCommands()

	quickCommandsScroll := container.NewHScroll(a.quickCommandsBox)
	addQuickCmdBtn := widget.NewButtonWithIcon("添加", theme.ContentAddIcon(), a.showAddQuickCommandDialog)
	manageQuickCmdBtn := widget.NewButtonWithIcon("管理", theme.DocumentCreateIcon(), a.showManageQuickCommandsDialog)
	quickCmdActions := container.NewHBox(addQuickCmdBtn, manageQuickCmdBtn)
	quickCmdLabel := widget.NewLabelWithStyle("常用命令:", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	quickCommandsBar := container.NewBorder(nil, nil, quickCmdLabel, quickCmdActions, quickCommandsScroll)

	a.connTitle = widget.NewLabelWithStyle("本机终端", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	a.status = widget.NewLabel("未连接")
	a.statusDot = canvas.NewCircle(statusConnectedColor)

	a.tabCloseBtn = widget.NewButtonWithIcon("", theme.CancelIcon(), a.closeActiveTerminal)
	a.tabCloseBtn.Importance = widget.LowImportance

	a.newTabBtn = widget.NewButtonWithIcon("", theme.ContentAddIcon(), func() {
		a.newLocalTab()
	})
	a.newTabBtn.Importance = widget.LowImportance

	a.fullScreenBtn = widget.NewButtonWithIcon("全屏", theme.ViewFullScreenIcon(), nil)
	a.fullScreenBtn.OnTapped = func() { a.toggleTerminalOnly(a.fullScreenBtn) }

	a.tabBarBox = container.NewHBox()
	tabScroll := container.NewHScroll(a.tabBarBox)
	terminalHeader := container.NewBorder(nil, nil, nil, container.NewCenter(a.fullScreenBtn), tabScroll)

	a.terminalContainer = container.NewStack()
	terminalPanel := container.NewBorder(terminalHeader, container.NewPadded(quickCommandsBar), nil, nil, a.terminalContainer)
	a.terminalCard = widget.NewCard("", "", terminalPanel)

	if len(a.tabs) == 0 {
		initialTab := a.createTab("本机终端", "local", config.Session{})
		a.tabs = append(a.tabs, initialTab)
		a.activeTabID = initialTab.id
		a.terminal = initialTab.terminal
		a.terminalCursor = initialTab.terminalCursor
		a.terminalViewport = initialTab.terminalViewport
		a.terminalContainer.Objects = []fyne.CanvasObject{initialTab.terminalViewport}
	}
	a.renderTabBar()

	a.mainSplit = container.NewHSplit(left, a.terminalCard)
	a.mainSplit.Offset = 0.27
	a.window.SetContent(container.NewPadded(a.mainSplit))
	a.updateAuthFields(a.auth.Selected)
}

func (a *application) load() error {
	sessions, err := a.store.Load()
	if err != nil {
		return err
	}
	a.sessions = sessions
	a.list.Refresh()
	if len(sessions) > 0 {
		a.list.Select(0)
	} else {
		a.newSession()
	}
	if commands, err := a.store.LoadQuickCommands(); err == nil && len(commands) > 0 {
		a.quickCommands = commands
		a.refreshQuickCommands()
	}
	return nil
}

func (a *application) newSession() {
	a.list.UnselectAll()
	a.selected = -1
	a.name.SetText("")
	a.host.SetText("")
	a.port.SetText("22")
	a.username.SetText("")
	a.auth.SetSelected("密码")
	a.password.SetText("")
	a.keyPath.SetText("")
	a.passphrase.SetText("")
}

func (a *application) selectSession(id widget.ListItemID) {
	if id < 0 || id >= len(a.sessions) {
		return
	}
	now := time.Now()
	isDoubleClick := a.selected == id && now.Sub(a.lastSelectTime) < 500*time.Millisecond
	a.lastSelectTime = now
	a.selected = id
	s := a.sessions[id]
	a.name.SetText(s.Name)
	a.host.SetText(s.Host)
	a.port.SetText(strconv.Itoa(s.Port))
	a.username.SetText(s.Username)
	if s.AuthMethod == "key" {
		a.auth.SetSelected("私钥")
	} else {
		a.auth.SetSelected("密码")
	}
	a.password.SetText("")
	a.keyPath.SetText(s.PrivateKeyPath)
	a.passphrase.SetText("")
	if isDoubleClick {
		a.connect()
	}
}

func (a *application) formSession() (config.Session, error) {
	port, err := strconv.Atoi(strings.TrimSpace(a.port.Text))
	if err != nil {
		return config.Session{}, errors.New("端口必须是数字")
	}
	s := config.Session{
		Name: a.name.Text, Host: a.host.Text, Port: port, Username: a.username.Text,
		AuthMethod: "password", PrivateKeyPath: a.keyPath.Text,
	}
	if a.auth.Selected == "私钥" {
		s.AuthMethod = "key"
	}
	if a.selected >= 0 && a.selected < len(a.sessions) {
		previous := a.sessions[a.selected]
		s.ID = previous.ID
		// A saved fingerprint belongs to one host and port only. Editing either
		// must trigger a fresh first-connection confirmation.
		if strings.EqualFold(strings.TrimSpace(previous.Host), s.Host) && previous.Port == s.Port {
			s.HostKeyFingerprint = previous.HostKeyFingerprint
		}
	}
	s = config.Normalize(s)
	return s, config.Validate(s)
}

func (a *application) saveCurrent() bool {
	s, err := a.formSession()
	if err != nil {
		a.showError(err)
		return false
	}
	if a.selected >= 0 && a.selected < len(a.sessions) {
		a.sessions[a.selected] = s
	} else {
		a.sessions = append(a.sessions, s)
		a.selected = len(a.sessions) - 1
	}
	if err := a.store.Save(a.sessions); err != nil {
		a.showError(err)
		return false
	}
	a.list.Refresh()
	a.list.Select(a.selected)
	a.setStatus("会话已保存")
	return true
}

func (a *application) deleteCurrent() {
	if a.selected < 0 || a.selected >= len(a.sessions) {
		return
	}
	name := a.sessions[a.selected].Name
	dialog.ShowConfirm("删除会话", fmt.Sprintf("确定删除“%s”吗？", name), func(ok bool) {
		if !ok {
			return
		}
		a.sessions = append(a.sessions[:a.selected], a.sessions[a.selected+1:]...)
		a.selected = -1
		if err := a.store.Save(a.sessions); err != nil {
			a.showError(err)
			return
		}
		a.list.Refresh()
		a.newSession()
	}, a.window)
}

func (a *application) updateAuthFields(method string) {
	if a.password == nil {
		return
	}
	if method == "私钥" {
		a.passwordRow.Hide()
		a.keyFormRow.Show()
		a.passphraseRow.Show()
		a.keyPath.Enable()
		a.passphrase.Enable()
	} else {
		a.passwordRow.Show()
		a.keyFormRow.Hide()
		a.passphraseRow.Hide()
		a.password.Enable()
	}
	a.resizeSettingsDialog()
}

func (a *application) showConnectionSettings() {
	d := dialog.NewCustomWithoutButtons("连接设置", a.settingsForm, a.window)
	a.settingsDialog = d
	cancelBtn := widget.NewButton("取消", func() {
		d.Hide()
		a.settingsDialog = nil
	})
	saveBtn := widget.NewButtonWithIcon("保存会话", theme.DocumentSaveIcon(), func() {
		if a.saveCurrent() {
			d.Hide()
			a.settingsDialog = nil
		}
	})
	saveBtn.Importance = widget.HighImportance
	d.SetButtons([]fyne.CanvasObject{cancelBtn, saveBtn})
	d.SetIcon(theme.SettingsIcon())
	a.resizeSettingsDialog()
	d.Show()
	a.window.Canvas().Focus(a.name)
}

func (a *application) resizeSettingsDialog() {
	if a.settingsDialog == nil {
		return
	}
	height := float32(330)
	if a.auth.Selected == "私钥" {
		height = 450
	}
	a.settingsDialog.Resize(fyne.NewSize(720, height))
}

func (a *application) toggleTerminalOnly(button *widget.Button) {
	a.terminalOnly = !a.terminalOnly
	if a.terminalOnly {
		button.SetText("退出全屏")
		button.SetIcon(theme.ViewRestoreIcon())
		a.window.SetContent(container.NewPadded(a.terminalCard))
		a.window.SetFullScreen(true)
	} else {
		button.SetText("全屏")
		button.SetIcon(theme.ViewFullScreenIcon())
		a.window.SetFullScreen(false)
		a.window.SetContent(container.NewPadded(a.mainSplit))
	}
}

func (a *application) choosePrivateKey() {
	d := dialog.NewFileOpen(func(file fyne.URIReadCloser, err error) {
		if err != nil {
			a.showError(err)
			return
		}
		if file == nil {
			return
		}
		path := file.URI().Path()
		_ = file.Close()
		a.keyPath.SetText(path)
	}, a.window)
	d.Show()
}

func (a *application) activeTab() *terminalTab {
	for _, t := range a.tabs {
		if t.id == a.activeTabID {
			return t
		}
	}
	if len(a.tabs) > 0 {
		return a.tabs[0]
	}
	return nil
}

func (a *application) getTab(id string) *terminalTab {
	for _, t := range a.tabs {
		if t.id == id {
			return t
		}
	}
	return nil
}

func (a *application) createTab(title string, kind string, session config.Session) *terminalTab {
	tab := &terminalTab{
		id:             fmt.Sprintf("tab-%d", time.Now().UnixNano()),
		title:          title,
		kind:           kind,
		session:        session,
		statusDotColor: statusConnectedColor,
	}
	tab.output.MaxCharacters = maxTerminalCharacters
	tab.terminal = newInteractiveTerminal(func(data []byte) {
		a.sendTerminalInput(data)
	})
	tab.terminal.onResize = func(size fyne.Size) {
		a.scheduleTerminalResize(tab, size)
	}
	tab.terminal.onEscape = func() bool {
		if !a.terminalOnly {
			return false
		}
		a.toggleTerminalOnly(a.fullScreenBtn)
		return true
	}
	tab.terminal.TabWidth = 8
	styleTerminalGrid(tab.terminal, "", nil)

	bg := canvas.NewRectangle(terminalBackgroundColor)
	tab.terminalCursor = canvas.NewRectangle(terminalCursorHidden)
	cursorLayer := container.NewWithoutLayout(tab.terminalCursor)
	tab.terminalViewport = container.NewStack(bg, container.NewPadded(tab.terminal), cursorLayer)
	return tab
}

func terminalDimensions(size fyne.Size) (rows, columns int) {
	cell := fyne.MeasureText("M", theme.Size(theme.SizeNameText), fyne.TextStyle{Monospace: true})
	if cell.Width <= 0 || cell.Height <= 0 {
		return 30, 100
	}
	columns = int(size.Width / cell.Width)
	rows = int(size.Height / cell.Height)
	if columns < 10 {
		columns = 10
	}
	if rows < 2 {
		rows = 2
	}
	return rows, columns
}

// scheduleTerminalResize coalesces the rapid layout events emitted while a
// window is being dragged, then forwards the final character grid size to the
// local PTY or remote SSH session. Full-screen programs receive SIGWINCH (or
// SSH window-change) and redraw using all available rows and columns.
func (a *application) scheduleTerminalResize(tab *terminalTab, size fyne.Size) {
	if tab == nil {
		return
	}
	rows, columns := terminalDimensions(size)
	tab.resizeMu.Lock()
	tab.desiredRows, tab.desiredColumns = rows, columns
	if tab.appliedRows == rows && tab.appliedColumns == columns {
		tab.resizeMu.Unlock()
		return
	}
	if tab.resizeTimer != nil {
		tab.resizeTimer.Stop()
	}
	tab.resizeTimer = time.AfterFunc(80*time.Millisecond, func() {
		tab.resizeMu.Lock()
		client := tab.client
		wantedRows, wantedColumns := tab.desiredRows, tab.desiredColumns
		if client == nil || (tab.appliedRows == wantedRows && tab.appliedColumns == wantedColumns) {
			tab.resizeMu.Unlock()
			return
		}
		tab.resizeMu.Unlock()

		if err := client.Resize(wantedRows, wantedColumns); err != nil {
			return
		}
		tab.resizeMu.Lock()
		tab.appliedRows, tab.appliedColumns = wantedRows, wantedColumns
		tab.resizeMu.Unlock()
	})
	tab.resizeMu.Unlock()
}

func (a *application) selectTab(tabID string) {
	tab := a.getTab(tabID)
	if tab == nil {
		return
	}
	a.activeTabID = tab.id
	a.terminal = tab.terminal
	a.client = tab.client
	a.sessionKind = tab.kind
	a.terminalCursor = tab.terminalCursor
	a.terminalViewport = tab.terminalViewport
	if a.connTitle != nil {
		a.connTitle.SetText(tab.title)
	}
	if a.statusDot != nil {
		a.statusDot.FillColor = tab.statusDotColor
		a.statusDot.Refresh()
	}
	if a.terminalContainer != nil {
		a.terminalContainer.Objects = []fyne.CanvasObject{tab.terminalViewport}
		a.terminalContainer.Refresh()
	}
	if a.window != nil && tab.terminal != nil {
		a.window.Canvas().Focus(tab.terminal)
	}
	if tab.kind == "ssh" && tab.client != nil {
		a.disconnectBtn.Enable()
		a.connectBtn.Disable()
	} else {
		a.disconnectBtn.Disable()
		a.connectBtn.Enable()
	}
	a.renderTabBar()
}

func (a *application) closeTab(tabID string) {
	idx := -1
	for i, t := range a.tabs {
		if t.id == tabID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	target := a.tabs[idx]
	target.resizeMu.Lock()
	if target.resizeTimer != nil {
		target.resizeTimer.Stop()
	}
	target.resizeMu.Unlock()
	if target.client != nil {
		_ = target.client.Close()
		target.client = nil
	}
	if a.client != nil && a.activeTabID == tabID {
		a.client = nil
	}

	if len(a.tabs) == 1 {
		target.title = "未连接"
		target.kind = ""
		target.statusDotColor = statusIdleColor
		target.terminal.SetText("")
		a.updateTabTerminalCursor(target, "")
		a.sessionKind = ""
		a.setConnectionTitle("未连接")
		if a.statusDot != nil {
			a.statusDot.FillColor = statusIdleColor
			a.statusDot.Refresh()
		}
		a.renderTabBar()
		return
	}

	a.tabs = append(a.tabs[:idx], a.tabs[idx+1:]...)
	if a.activeTabID == tabID {
		newIdx := idx
		if newIdx >= len(a.tabs) {
			newIdx = len(a.tabs) - 1
		}
		a.selectTab(a.tabs[newIdx].id)
	} else {
		a.renderTabBar()
	}
}

func (a *application) closeActiveTerminal() {
	if tab := a.activeTab(); tab != nil {
		a.closeTab(tab.id)
	}
}

func (a *application) renderTabBar() {
	if a.tabBarBox == nil {
		return
	}
	a.tabBarBox.Objects = nil

	for _, t := range a.tabs {
		tab := t
		isActive := tab.id == a.activeTabID
		item := newTabItemWidget(tab.title, isActive, tab.statusDotColor,
			func() {
				a.selectTab(tab.id)
			},
			func() {
				a.closeTab(tab.id)
			},
		)
		a.tabBarBox.Add(item)
	}

	a.tabBarBox.Add(a.newTabBtn)
	a.tabBarBox.Refresh()
}

func (a *application) newLocalTab() {
	localCount := 0
	for _, t := range a.tabs {
		if t.kind == "local" {
			localCount++
		}
	}
	title := "本机终端"
	if localCount > 0 {
		title = fmt.Sprintf("本机终端 %d", localCount+1)
	}

	tab := a.createTab(title, "local", config.Session{})
	a.tabs = append(a.tabs, tab)
	a.selectTab(tab.id)
	a.startLocalClientForTab(tab)
}

func (a *application) startLocalClientForTab(tab *terminalTab) {
	if tab == nil || tab.client != nil {
		return
	}
	rows, columns := terminalDimensions(tab.terminal.Size())
	go func() {
		client, err := localterminal.Start(tabOutputWriter{app: a, tab: tab}, rows, columns)
		fyne.Do(func() {
			if err != nil {
				tab.statusDotColor = statusErrorColor
				a.renderTabBar()
				a.appendTabOutput(tab, "本机终端启动失败："+err.Error()+"\n")
				a.showError(err)
				return
			}
			tab.client = client
			tab.resizeMu.Lock()
			tab.appliedRows, tab.appliedColumns = rows, columns
			tab.resizeMu.Unlock()
			a.scheduleTerminalResize(tab, tab.terminal.Size())
			tab.statusDotColor = statusConnectedColor
			if a.activeTab() == tab {
				a.client = client
				a.sessionKind = "local"
				a.setTerminalCursorVisible(true)
			}
			a.renderTabBar()
			go a.waitForTabDisconnect(tab, client, "local")
		})
	}()
}

func (a *application) connect() {
	if a.connecting {
		return
	}
	s, err := a.formSession()
	if err != nil {
		a.showError(err)
		return
	}
	a.connectSession(s, false)
}

func (a *application) connectSession(s config.Session, hostApproved bool) {
	a.connecting = true
	a.connectBtn.Disable()
	connName := s.Name
	if connName == "" {
		connName = netLabel(s)
	}

	tab := a.createTab(connName, "ssh", s)
	tab.statusDotColor = statusConnectingColor
	a.tabs = append(a.tabs, tab)
	a.selectTab(tab.id)

	a.appendTabOutput(tab, "\n--- 正在连接 "+netLabel(s)+" ---\n")
	if hostApproved && a.selected >= 0 && a.selected < len(a.sessions) {
		s.HostKeyFingerprint = a.sessions[a.selected].HostKeyFingerprint
	}
	rows, columns := terminalDimensions(tab.terminal.Size())
	options := sshclient.Options{
		Host: s.Host, Port: s.Port, Username: s.Username,
		HostKeyFingerprint: s.HostKeyFingerprint, Rows: rows, Columns: columns,
		Timeout: 12 * time.Second,
	}
	if s.AuthMethod == "key" {
		options.PrivateKeyPath = s.PrivateKeyPath
		options.PrivateKeyPassword = a.passphrase.Text
	} else {
		options.Password = a.password.Text
	}
	go func() {
		client, err := sshclient.Connect(context.Background(), options, tabOutputWriter{app: a, tab: tab})
		fyne.Do(func() {
			a.connecting = false
			if err != nil {
				a.connectBtn.Enable()
				var unknown *sshclient.UnknownHostKeyError
				if errors.As(err, &unknown) {
					a.confirmHostKey(s, unknown)
					return
				}
				tab.statusDotColor = statusErrorColor
				a.appendTabOutput(tab, "连接失败："+err.Error()+"\n")
				a.renderTabBar()
				a.showError(err)
				return
			}
			tab.client = client
			tab.resizeMu.Lock()
			tab.appliedRows, tab.appliedColumns = rows, columns
			tab.resizeMu.Unlock()
			a.scheduleTerminalResize(tab, tab.terminal.Size())
			tab.statusDotColor = statusConnectedColor
			if a.activeTab() == tab {
				a.client = client
				a.sessionKind = "ssh"
				a.connectBtn.Disable()
				a.disconnectBtn.Enable()
				a.window.Canvas().Focus(tab.terminal)
			}
			a.renderTabBar()
			go a.waitForTabDisconnect(tab, client, "ssh")
		})
	}()
}

func (a *application) confirmHostKey(s config.Session, unknown *sshclient.UnknownHostKeyError) {
	message := fmt.Sprintf("这是首次连接到 %s。\n\n服务器指纹：\n%s\n\n确认信任并保存此指纹吗？", unknown.Address, unknown.Fingerprint)
	dialog.ShowConfirm("确认服务器身份", message, func(ok bool) {
		if !ok {
			a.setStatus("已取消连接")
			a.closeActiveTerminal()
			return
		}
		s.HostKeyFingerprint = unknown.Fingerprint
		if a.selected >= 0 && a.selected < len(a.sessions) {
			a.sessions[a.selected].HostKeyFingerprint = unknown.Fingerprint
		} else {
			a.sessions = append(a.sessions, s)
			a.selected = len(a.sessions) - 1
			a.list.Refresh()
			a.list.Select(a.selected)
		}
		if err := a.store.Save(a.sessions); err != nil {
			a.showError(err)
			return
		}
		a.connectSession(s, true)
	}, a.window)
}

func (a *application) waitForTabDisconnect(tab *terminalTab, client terminalSession, kind string) {
	err := client.Wait()
	fyne.Do(func() {
		if tab.client != client {
			return
		}
		tab.client = nil
		tab.statusDotColor = statusIdleColor
		if a.activeTab() == tab {
			a.client = nil
			a.disconnectBtn.Disable()
			a.connectBtn.Enable()
			a.setTerminalCursorVisible(false)
		}
		if kind == "local" {
			a.appendTabOutput(tab, "\n--- 本机终端已退出 ---\n")
		} else {
			if err != nil && !strings.Contains(err.Error(), "closed") && !strings.Contains(err.Error(), "signal: killed") {
				a.appendTabOutput(tab, "\n--- 远程会话结束："+err.Error()+" ---\n")
			} else {
				a.appendTabOutput(tab, "\n--- 连接已断开 ---\n")
			}
		}
		a.renderTabBar()
	})
}

func (a *application) sendCommand(command string) {
	command = strings.TrimRight(command, "\r\n")
	if command == "" {
		return
	}
	tab := a.activeTab()
	var client terminalSession
	if tab != nil && tab.client != nil {
		client = tab.client
	} else if a.client != nil {
		client = a.client
		if tab != nil && tab.client == nil {
			tab.client = a.client
		}
	}
	if client == nil {
		a.setStatus("未连接终端，无法执行命令")
		return
	}
	if err := client.Write([]byte(command + "\n")); err != nil {
		a.showError(err)
		return
	}
	if a.window != nil && tab != nil && tab.terminal != nil {
		a.window.Canvas().Focus(tab.terminal)
	}
}

func (a *application) disconnect() {
	tab := a.activeTab()
	if tab == nil || tab.client == nil || tab.kind != "ssh" {
		return
	}
	a.closeTab(tab.id)
}

func (a *application) startLocalShell() {
	if len(a.tabs) > 0 && a.tabs[0].kind == "local" && a.tabs[0].client == nil {
		a.startLocalClientForTab(a.tabs[0])
		return
	}
	a.newLocalTab()
}

func (a *application) sendTerminalInput(data []byte) {
	tab := a.activeTab()
	if tab == nil || tab.client == nil || len(data) == 0 {
		return
	}
	if err := tab.client.Write(data); err != nil {
		a.setStatus("终端输入失败")
	}
}

func (a *application) closeSession() {
	for _, t := range a.tabs {
		if t.client != nil {
			_ = t.client.Close()
		}
	}
}

func (a *application) setConnectionTitle(title string) {
	if a.connTitle != nil {
		a.connTitle.SetText(title)
	}
}

func (a *application) setStatus(message string) {
	if a.status == nil {
		return
	}
	a.status.SetText(message)
	colour := statusIdleColor
	switch {
	case strings.Contains(message, "失败"):
		colour = statusErrorColor
	case strings.Contains(message, "正在连接"):
		colour = statusConnectingColor
	case strings.HasPrefix(message, "已连接"), a.sessionKind == "local" || a.sessionKind == "ssh":
		colour = statusConnectedColor
	}
	if a.statusDot != nil {
		a.statusDot.FillColor = colour
		a.statusDot.Refresh()
	}
}

func (a *application) showError(err error) {
	message := widget.NewLabel(err.Error())
	message.Wrapping = fyne.TextWrapWord
	content := container.NewPadded(message)
	d := dialog.NewCustom("错误", "好", content, a.window)
	d.Resize(fyne.NewSize(420, 150))
	d.Show()
}

func settingsField(title string, content fyne.CanvasObject) *fyne.Container {
	label := widget.NewLabel(title)
	return container.NewVBox(label, content)
}

func themeIcon(resource fyne.Resource) fyne.CanvasObject {
	icon := widget.NewIcon(resource)
	return container.NewGridWrap(fyne.NewSize(18, 18), icon)
}

func (a *application) clearTerminal() {
	tab := a.activeTab()
	if tab == nil {
		return
	}
	tab.outputQueueMu.Lock()
	tab.outputQueue = nil
	tab.outputQueueMu.Unlock()
	tab.outputMu.Lock()
	tab.output.Reset()
	tab.outputMu.Unlock()
	tab.terminal.SetText("")
	a.updateTabTerminalCursor(tab, "")
}

func styleTerminalGrid(term *interactiveTerminal, text string, styles []sshclient.TerminalStyle) {
	defaultStyle := &widget.CustomTextGridStyle{
		TextStyle: fyne.TextStyle{Monospace: true},
		FGColor:   terminalForegroundColor,
		BGColor:   color.Transparent,
	}
	for row := range term.Rows {
		term.Rows[row].Style = defaultStyle
	}
	styleCache := make(map[sshclient.TerminalStyle]*widget.CustomTextGridStyle)
	row, column := 0, 0
	for index, character := range []rune(text) {
		if character == '\n' {
			row++
			column = 0
			continue
		}
		if index < len(styles) && styles[index] != (sshclient.TerminalStyle{}) && row < len(term.Rows) && column < len(term.Rows[row].Cells) {
			terminalStyle := styles[index]
			gridStyle := styleCache[terminalStyle]
			if gridStyle == nil {
				foreground := terminalANSIColor(terminalStyle.Foreground)
				gridStyle = &widget.CustomTextGridStyle{
					TextStyle: fyne.TextStyle{Monospace: true, Bold: terminalStyle.Bold},
					FGColor:   foreground,
					BGColor:   color.Transparent,
				}
				styleCache[terminalStyle] = gridStyle
			}
			term.Rows[row].Cells[column].Style = gridStyle
		}
		column++
	}
	term.Refresh()
}

func (a *application) appendTabOutput(tab *terminalTab, text string) {
	if tab == nil || text == "" {
		return
	}
	tab.outputMu.Lock()
	value := tab.output.Feed([]byte(text))
	styles := tab.output.StylesCopy()
	cursorRow, cursorColumn := tab.output.CursorPosition()
	fullScreen := tab.output.IsAlternateScreen()
	tab.outputMu.Unlock()
	tab.terminal.SetText(value)
	styleTerminalGrid(tab.terminal, value, styles)
	if !fullScreen {
		safeScrollToBottom(tab.terminal)
	}
	a.updateTabTerminalCursorAt(tab, cursorRow, cursorColumn)
}

func (a *application) updateTabTerminalCursor(tab *terminalTab, value string) {
	lines := strings.Split(value, "\n")
	row := len(lines) - 1
	column := len([]rune(lines[row]))
	a.updateTabTerminalCursorAt(tab, row, column)
}

func (a *application) updateTabTerminalCursorAt(tab *terminalTab, row, column int) {
	if tab == nil || tab.terminalCursor == nil || tab.terminalViewport == nil {
		return
	}
	textSize := fyne.MeasureText("M", theme.Size(theme.SizeNameText), fyne.TextStyle{Monospace: true})
	padding := theme.Size(theme.SizeNamePadding)
	availableHeight := tab.terminalViewport.Size().Height - padding*2
	visibleRows := int(availableHeight / textSize.Height)
	position, cellSize, ok := terminalCellPosition(tab.terminal, row, column)
	if !ok {
		if visibleRows > 0 && row >= visibleRows {
			row = visibleRows - 1
		}
		position = fyne.NewPos(float32(column)*textSize.Width, float32(row)*textSize.Height)
		cellSize = textSize
	}
	x := padding + position.X - cellSize.Width*0.18
	if x < padding {
		x = padding
	}
	tab.terminalCursor.Resize(fyne.NewSize(cellSize.Width*0.35, cellSize.Height))
	tab.terminalCursor.Move(fyne.NewPos(x, padding+position.Y))
	if tab.client != nil {
		a.setTabTerminalCursorVisible(tab, true)
		select {
		case a.cursorBlinkPulse <- struct{}{}:
		default:
		}
	}
	tab.terminalCursor.Refresh()
}

func (a *application) setTabTerminalCursorVisible(tab *terminalTab, visible bool) {
	if tab == nil || tab.terminalCursor == nil {
		return
	}
	tab.terminalCursor.FillColor = terminalCursorHidden
	if visible {
		tab.terminalCursor.FillColor = terminalCursorColor
	}
	tab.terminalCursor.Refresh()
}

func (a *application) appendOutput(text string) {
	a.appendTabOutput(a.activeTab(), text)
}

func (a *application) updateTerminalCursor(value string) {
	a.updateTabTerminalCursor(a.activeTab(), value)
}

func (a *application) updateTerminalCursorAt(row, column int) {
	a.updateTabTerminalCursorAt(a.activeTab(), row, column)
}

func (a *application) setTerminalCursorVisible(visible bool) {
	a.setTabTerminalCursorVisible(a.activeTab(), visible)
}

func (a *application) styleTerminal(text string, styles []sshclient.TerminalStyle) {
	tab := a.activeTab()
	if tab != nil && tab.terminal != nil {
		styleTerminalGrid(tab.terminal, text, styles)
	}
}

func terminalCellPosition(terminal *interactiveTerminal, row, column int) (position fyne.Position, cell fyne.Size, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	position = terminal.PositionForCursorLocation(row, column)
	nextColumn := terminal.PositionForCursorLocation(row, column+1)
	nextRow := terminal.PositionForCursorLocation(row+1, column)
	cell = fyne.NewSize(nextColumn.X-position.X, nextRow.Y-position.Y)
	return position, cell, cell.Width > 0 && cell.Height > 0
}

func (a *application) startCursorBlink() {
	go func() {
		ticker := time.NewTicker(550 * time.Millisecond)
		defer ticker.Stop()
		visible := true
		for {
			select {
			case <-a.cursorBlinkStop:
				return
			case <-a.cursorBlinkPulse:
				visible = true
				ticker.Reset(550 * time.Millisecond)
				fyne.Do(func() {
					tab := a.activeTab()
					if tab != nil && tab.terminalCursor != nil && tab.client != nil {
						a.setTabTerminalCursorVisible(tab, true)
					}
				})
			case <-ticker.C:
				visible = !visible
				fyne.Do(func() {
					tab := a.activeTab()
					if tab != nil && tab.terminalCursor != nil {
						a.setTabTerminalCursorVisible(tab, tab.client != nil && visible)
					}
				})
			}
		}
	}()
}

func (a *application) stopCursorBlink() {
	a.cursorBlinkClose.Do(func() { close(a.cursorBlinkStop) })
}

// TextGrid initializes its internal scroller lazily. PTY output can arrive
// before the first frame is rendered, so scrolling must tolerate that window.
func safeScrollToBottom(terminal *interactiveTerminal) {
	defer func() { _ = recover() }()
	terminal.ScrollToBottom()
}

type outputWriter struct{ app *application }

func (w outputWriter) Write(data []byte) (int, error) {
	w.app.queueOutput(data)
	return len(data), nil
}

func (a *application) queueTabOutput(tab *terminalTab, data []byte) {
	if tab == nil || len(data) == 0 {
		return
	}
	tab.outputQueueMu.Lock()
	tab.outputQueue = append(tab.outputQueue, data...)
	if tab.outputFlushScheduled {
		tab.outputQueueMu.Unlock()
		return
	}
	tab.outputFlushScheduled = true
	tab.outputQueueMu.Unlock()
	time.AfterFunc(16*time.Millisecond, func() {
		fyne.Do(func() {
			a.flushTabOutputQueue(tab)
		})
	})
}

func (a *application) flushTabOutputQueue(tab *terminalTab) {
	if tab == nil {
		return
	}
	tab.outputQueueMu.Lock()
	data := append([]byte(nil), tab.outputQueue...)
	tab.outputQueue = tab.outputQueue[:0]
	tab.outputFlushScheduled = false
	tab.outputQueueMu.Unlock()
	if len(data) > 0 {
		a.appendTabOutput(tab, string(data))
	}
}

func (a *application) queueOutput(data []byte) {
	a.queueTabOutput(a.activeTab(), data)
}

func (a *application) flushOutputQueue() {
	a.flushTabOutputQueue(a.activeTab())
}

func netLabel(s config.Session) string {
	return fmt.Sprintf("%s@%s:%d", s.Username, s.Host, s.Port)
}

func localPrompt() string {
	username := os.Getenv("USER")
	if username == "" {
		username = "user"
	}
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "localhost"
	}
	return shellPrompt(username, hostname)
}

func shellPrompt(username, hostname string) string {
	marker := "$"
	if username == "root" {
		marker = "#"
	}
	return fmt.Sprintf("[%s@%s ~]%s", username, hostname, marker)
}

var _ io.Writer = outputWriter{}

type quickCommandButton struct {
	widget.Button
	app     *application
	command config.QuickCommand
}

func newQuickCommandButton(app *application, cmd config.QuickCommand) *quickCommandButton {
	b := &quickCommandButton{app: app, command: cmd}
	b.Text = cmd.Name
	b.Importance = widget.LowImportance
	b.OnTapped = func() {
		app.sendCommand(cmd.Command)
	}
	b.ExtendBaseWidget(b)
	return b
}

func (b *quickCommandButton) TappedSecondary(pe *fyne.PointEvent) {
	if b.app == nil || b.app.window == nil {
		return
	}
	menu := fyne.NewMenu("",
		fyne.NewMenuItem("执行: "+b.command.Command, func() {
			b.app.sendCommand(b.command.Command)
		}),
		fyne.NewMenuItem("编辑", func() {
			b.app.showEditQuickCommandDialog(b.command)
		}),
		fyne.NewMenuItem("删除", func() {
			b.app.deleteQuickCommand(b.command.ID)
		}),
	)
	widget.ShowPopUpMenuAtPosition(menu, b.app.window.Canvas(), pe.AbsolutePosition)
}

func (a *application) refreshQuickCommands() {
	if a.quickCommandsBox == nil {
		return
	}
	a.quickCommandsBox.Objects = nil
	for i := range a.quickCommands {
		b := newQuickCommandButton(a, a.quickCommands[i])
		a.quickCommandsBox.Add(b)
	}
	a.quickCommandsBox.Refresh()
}

func (a *application) saveQuickCommands() {
	if a.store != nil {
		if err := a.store.SaveQuickCommands(a.quickCommands); err != nil {
			a.showError(err)
		}
	}
}

func (a *application) showAddQuickCommandDialog() {
	nameEntry := widget.NewEntry()
	nameEntry.SetPlaceHolder("例如：查看端口")
	cmdEntry := widget.NewEntry()
	cmdEntry.SetPlaceHolder("例如：netstat -tuln")

	items := []*widget.FormItem{
		widget.NewFormItem("命令名称", nameEntry),
		widget.NewFormItem("执行命令", cmdEntry),
	}

	d := dialog.NewForm("添加常用命令", "保存", "取消", items, func(ok bool) {
		if !ok {
			return
		}
		command := strings.TrimSpace(cmdEntry.Text)
		if command == "" {
			return
		}
		name := strings.TrimSpace(nameEntry.Text)
		if name == "" {
			name = command
		}
		newCmd := config.QuickCommand{
			ID:      fmt.Sprintf("%d", time.Now().UnixNano()),
			Name:    name,
			Command: command,
		}
		a.quickCommands = append(a.quickCommands, newCmd)
		a.saveQuickCommands()
		a.refreshQuickCommands()
	}, a.window)
	d.Resize(fyne.NewSize(420, 200))
	d.Show()
}

func (a *application) showEditQuickCommandDialog(cmd config.QuickCommand) {
	nameEntry := widget.NewEntry()
	nameEntry.SetText(cmd.Name)
	cmdEntry := widget.NewEntry()
	cmdEntry.SetText(cmd.Command)

	items := []*widget.FormItem{
		widget.NewFormItem("命令名称", nameEntry),
		widget.NewFormItem("执行命令", cmdEntry),
	}

	d := dialog.NewForm("编辑常用命令", "保存", "取消", items, func(ok bool) {
		if !ok {
			return
		}
		command := strings.TrimSpace(cmdEntry.Text)
		if command == "" {
			return
		}
		name := strings.TrimSpace(nameEntry.Text)
		if name == "" {
			name = command
		}
		for i := range a.quickCommands {
			if a.quickCommands[i].ID == cmd.ID {
				a.quickCommands[i].Name = name
				a.quickCommands[i].Command = command
				break
			}
		}
		a.saveQuickCommands()
		a.refreshQuickCommands()
	}, a.window)
	d.Resize(fyne.NewSize(420, 200))
	d.Show()
}

func (a *application) deleteQuickCommand(id string) {
	dialog.NewConfirm("删除常用命令", "确定要删除这条常用命令吗？", func(ok bool) {
		if !ok {
			return
		}
		filtered := make([]config.QuickCommand, 0, len(a.quickCommands))
		for _, c := range a.quickCommands {
			if c.ID != id {
				filtered = append(filtered, c)
			}
		}
		a.quickCommands = filtered
		a.saveQuickCommands()
		a.refreshQuickCommands()
	}, a.window).Show()
}

func (a *application) showManageQuickCommandsDialog() {
	var d *dialog.CustomDialog
	content := container.NewStack()

	var rebuild func()
	rebuild = func() {
		listContainer := container.NewVBox()
		if len(a.quickCommands) == 0 {
			listContainer.Add(widget.NewLabel("暂无常用命令，可点击下方按钮添加"))
		} else {
			for i := range a.quickCommands {
				cmd := a.quickCommands[i]
				nameLabel := widget.NewLabelWithStyle(cmd.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
				cmdLabel := widget.NewLabel(cmd.Command)
				cmdInfo := container.NewVBox(nameLabel, cmdLabel)

				editBtn := widget.NewButtonWithIcon("", theme.DocumentCreateIcon(), func() {
					if d != nil {
						d.Hide()
					}
					a.showEditQuickCommandDialog(cmd)
				})
				delBtn := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
					if d != nil {
						d.Hide()
					}
					a.deleteQuickCommand(cmd.ID)
				})
				delBtn.Importance = widget.DangerImportance
				row := container.NewBorder(nil, nil, nil, container.NewHBox(editBtn, delBtn), cmdInfo)
				listContainer.Add(row)
				listContainer.Add(widget.NewSeparator())
			}
		}

		addBtn := widget.NewButtonWithIcon("添加常用命令", theme.ContentAddIcon(), func() {
			if d != nil {
				d.Hide()
			}
			a.showAddQuickCommandDialog()
		})
		addBtn.Importance = widget.HighImportance

		scroll := container.NewVScroll(listContainer)
		content.Objects = []fyne.CanvasObject{container.NewBorder(nil, addBtn, nil, nil, scroll)}
		content.Refresh()
	}

	d = dialog.NewCustom("常用命令管理", "关闭", content, a.window)
	d.Resize(fyne.NewSize(480, 360))
	rebuild()
	d.Show()
}
