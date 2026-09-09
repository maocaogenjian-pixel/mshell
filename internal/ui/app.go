package ui

import (
	"context"
	"errors"
	"fmt"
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
	command          *widget.Entry
	commandPrompt    *widget.Label
	status           *widget.Label
	statusDot        *canvas.Circle
	connectBtn       *widget.Button
	disconnectBtn    *widget.Button
	settingsForm     fyne.CanvasObject
	settingsDialog   *dialog.CustomDialog
	mainSplit        *container.Split
	terminalCard     *widget.Card
	terminalOnly     bool
	cursorBlinkStop  chan struct{}
	cursorBlinkPulse chan struct{}
	cursorBlinkClose sync.Once

	outputMu             sync.Mutex
	output               sshclient.TerminalBuffer
	outputQueueMu        sync.Mutex
	outputQueue          []byte
	outputFlushScheduled bool
}

type terminalSession interface {
	Write([]byte) error
	Wait() error
	Close() error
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
	sidebarActions := container.NewVBox(newBtn, container.NewGridWithColumns(2, editBtn, deleteBtn))
	sidebarContent := container.NewBorder(sidebarHeader, sidebarActions, nil, nil, a.list)
	left := widget.NewCard("", "", sidebarContent)

	a.terminal = newInteractiveTerminal(a.sendTerminalInput)
	a.terminal.TabWidth = 8
	a.styleTerminal("", nil)
	a.command = widget.NewEntry()
	a.command.SetPlaceHolder("输入命令，按 Enter 发送")
	a.command.OnSubmitted = a.sendCommand
	a.command.Disable()
	a.commandPrompt = widget.NewLabelWithStyle(localPrompt(), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	a.status = widget.NewLabel("未连接")
	a.statusDot = canvas.NewCircle(statusIdleColor)
	statusDotBox := container.NewGridWrap(fyne.NewSize(10, 10), a.statusDot)
	a.connectBtn = widget.NewButtonWithIcon("连接", theme.LoginIcon(), a.connect)
	a.connectBtn.Importance = widget.HighImportance
	a.disconnectBtn = widget.NewButtonWithIcon("断开", theme.LogoutIcon(), a.disconnect)
	a.disconnectBtn.Disable()
	statusBox := container.NewHBox(statusDotBox, a.status)

	clearBtn := widget.NewButtonWithIcon("清空", theme.ContentClearIcon(), a.clearTerminal)
	settingsBtn := widget.NewButtonWithIcon("连接设置", theme.SettingsIcon(), a.showConnectionSettings)
	fullScreenBtn := widget.NewButtonWithIcon("全屏终端", theme.ViewFullScreenIcon(), nil)
	fullScreenBtn.OnTapped = func() { a.toggleTerminalOnly(fullScreenBtn) }
	terminalHeader := container.NewBorder(nil, nil,
		container.NewHBox(themeIcon(theme.ComputerIcon()), widget.NewLabelWithStyle("终端", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), statusBox),
		container.NewHBox(settingsBtn, clearBtn, fullScreenBtn, a.disconnectBtn, a.connectBtn), nil)
	terminalBackground := canvas.NewRectangle(terminalBackgroundColor)
	a.terminalCursor = canvas.NewRectangle(terminalCursorHidden)
	cursorLayer := container.NewWithoutLayout(a.terminalCursor)
	a.terminalViewport = container.NewStack(terminalBackground, container.NewPadded(a.terminal), cursorLayer)
	commandBar := container.NewBorder(nil, nil, a.commandPrompt,
		widget.NewButtonWithIcon("发送", theme.NavigateNextIcon(), func() { a.sendCommand(a.command.Text) }), a.command)
	terminalPanel := container.NewBorder(terminalHeader, container.NewPadded(commandBar), nil, nil, a.terminalViewport)
	a.terminalCard = widget.NewCard("", "", terminalPanel)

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
		button.SetText("全屏终端")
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

func (a *application) connect() {
	if a.connecting || (a.client != nil && a.sessionKind == "ssh") {
		return
	}
	s, err := a.formSession()
	if err != nil {
		a.showError(err)
		return
	}
	if a.client != nil {
		local := a.client
		a.client = nil
		a.sessionKind = ""
		_ = local.Close()
	}
	a.command.Disable()
	a.connectSession(s, false)
}

func (a *application) connectSession(s config.Session, hostApproved bool) {
	a.connecting = true
	a.connectBtn.Disable()
	a.setStatus("正在连接 " + netLabel(s) + " …")
	a.appendOutput("\n--- 正在连接 " + netLabel(s) + " ---\n")
	if hostApproved && a.selected >= 0 && a.selected < len(a.sessions) {
		s.HostKeyFingerprint = a.sessions[a.selected].HostKeyFingerprint
	}
	options := sshclient.Options{
		Host: s.Host, Port: s.Port, Username: s.Username,
		HostKeyFingerprint: s.HostKeyFingerprint, Rows: 30, Columns: 100,
		Timeout: 12 * time.Second,
	}
	if s.AuthMethod == "key" {
		options.PrivateKeyPath = s.PrivateKeyPath
		options.PrivateKeyPassword = a.passphrase.Text
	} else {
		options.Password = a.password.Text
	}
	go func() {
		client, err := sshclient.Connect(context.Background(), options, outputWriter{app: a})
		fyne.Do(func() {
			a.connecting = false
			if err != nil {
				a.connectBtn.Enable()
				var unknown *sshclient.UnknownHostKeyError
				if errors.As(err, &unknown) {
					a.confirmHostKey(s, unknown)
					return
				}
				a.setStatus("连接失败")
				a.appendOutput("连接失败：" + err.Error() + "\n")
				a.showError(err)
				a.startLocalShell()
				return
			}
			a.client = client
			a.sessionKind = "ssh"
			a.commandPrompt.SetText(shellPrompt(s.Username, s.Host))
			a.connectBtn.Disable()
			a.disconnectBtn.Enable()
			a.command.Enable()
			a.window.Canvas().Focus(a.terminal)
			a.setStatus("已连接 " + netLabel(s))
			go a.waitForDisconnect(client, "ssh")
		})
	}()
}

func (a *application) confirmHostKey(s config.Session, unknown *sshclient.UnknownHostKeyError) {
	message := fmt.Sprintf("这是首次连接到 %s。\n\n服务器指纹：\n%s\n\n确认信任并保存此指纹吗？", unknown.Address, unknown.Fingerprint)
	dialog.ShowConfirm("确认服务器身份", message, func(ok bool) {
		if !ok {
			a.setStatus("已取消连接")
			a.startLocalShell()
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

func (a *application) waitForDisconnect(client terminalSession, kind string) {
	err := client.Wait()
	fyne.Do(func() {
		if a.client != client {
			return
		}
		a.client = nil
		a.sessionKind = ""
		a.command.Disable()
		a.disconnectBtn.Disable()
		a.connectBtn.Enable()
		if kind == "local" {
			a.setStatus("本机终端已退出")
			a.setTerminalCursorVisible(false)
			return
		}
		a.setStatus("已断开")
		if err != nil && !strings.Contains(err.Error(), "closed") && !strings.Contains(err.Error(), "signal: killed") {
			a.appendOutput("\n--- 远程会话结束：" + err.Error() + " ---\n")
		} else {
			a.appendOutput("\n--- 连接已断开 ---\n")
		}
		a.startLocalShell()
	})
}

func (a *application) sendCommand(command string) {
	command = strings.TrimRight(command, "\r\n")
	if a.client == nil || command == "" {
		return
	}
	if err := a.client.Write([]byte(command + "\n")); err != nil {
		a.showError(err)
		return
	}
	a.command.SetText("")
}

func (a *application) disconnect() {
	if a.client == nil || a.sessionKind != "ssh" {
		return
	}
	client := a.client
	a.client = nil
	a.sessionKind = ""
	_ = client.Close()
	a.command.Disable()
	a.disconnectBtn.Disable()
	a.connectBtn.Enable()
	a.setStatus("已断开")
	a.startLocalShell()
}

func (a *application) startLocalShell() {
	if a.client != nil || a.connecting {
		return
	}
	client, err := localterminal.Start(outputWriter{app: a}, 30, 100)
	if err != nil {
		a.setStatus("本机终端启动失败")
		a.appendOutput("本机终端启动失败：" + err.Error() + "\n")
		a.showError(err)
		return
	}
	a.client = client
	a.sessionKind = "local"
	a.commandPrompt.SetText(localPrompt())
	a.command.Enable()
	a.disconnectBtn.Disable()
	a.connectBtn.Enable()
	a.setStatus("本机终端 · " + client.Name())
	a.setTerminalCursorVisible(true)
	a.outputMu.Lock()
	cursorRow, cursorColumn := a.output.CursorPosition()
	a.outputMu.Unlock()
	a.updateTerminalCursorAt(cursorRow, cursorColumn)
	a.window.Canvas().Focus(a.terminal)
	go a.waitForDisconnect(client, "local")
}

func (a *application) sendTerminalInput(data []byte) {
	if a.client == nil || len(data) == 0 {
		return
	}
	if err := a.client.Write(data); err != nil {
		a.setStatus("终端输入失败")
	}
}

func (a *application) closeSession() {
	if a.client == nil {
		return
	}
	client := a.client
	a.client = nil
	a.sessionKind = ""
	_ = client.Close()
}

func (a *application) setStatus(message string) {
	a.status.SetText(message)
	colour := statusIdleColor
	switch {
	case strings.HasPrefix(message, "已连接"):
		colour = statusConnectedColor
	case strings.Contains(message, "正在连接"):
		colour = statusConnectingColor
	case strings.Contains(message, "失败"):
		colour = statusErrorColor
	}
	a.statusDot.FillColor = colour
	a.statusDot.Refresh()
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
	a.outputQueueMu.Lock()
	a.outputQueue = nil
	a.outputQueueMu.Unlock()
	a.outputMu.Lock()
	a.output.Reset()
	a.outputMu.Unlock()
	a.terminal.SetText("")
	a.updateTerminalCursor("")
}

func (a *application) styleTerminal(text string, styles []sshclient.TerminalStyle) {
	defaultStyle := &widget.CustomTextGridStyle{
		TextStyle: fyne.TextStyle{Monospace: true},
		FGColor:   terminalForegroundColor,
		BGColor:   terminalBackgroundColor,
	}
	for row := range a.terminal.Rows {
		a.terminal.Rows[row].Style = defaultStyle
	}
	styleCache := make(map[sshclient.TerminalStyle]*widget.CustomTextGridStyle)
	row, column := 0, 0
	for index, character := range []rune(text) {
		if character == '\n' {
			row++
			column = 0
			continue
		}
		if index < len(styles) && styles[index] != (sshclient.TerminalStyle{}) && row < len(a.terminal.Rows) && column < len(a.terminal.Rows[row].Cells) {
			terminalStyle := styles[index]
			gridStyle := styleCache[terminalStyle]
			if gridStyle == nil {
				foreground := terminalANSIColor(terminalStyle.Foreground)
				gridStyle = &widget.CustomTextGridStyle{
					TextStyle: fyne.TextStyle{Monospace: true, Bold: terminalStyle.Bold},
					FGColor:   foreground, BGColor: terminalBackgroundColor,
				}
				styleCache[terminalStyle] = gridStyle
			}
			a.terminal.Rows[row].Cells[column].Style = gridStyle
		}
		column++
	}
	a.terminal.Refresh()
}

func (a *application) appendOutput(text string) {
	if text == "" {
		return
	}
	a.outputMu.Lock()
	value := a.output.Feed([]byte(text))
	styles := a.output.StylesCopy()
	cursorRow, cursorColumn := a.output.CursorPosition()
	a.outputMu.Unlock()
	displayValue := terminalDisplayText(value)
	a.terminal.SetText(displayValue)
	a.styleTerminal(displayValue, styles)
	safeScrollToBottom(a.terminal)
	a.updateTerminalCursorAt(cursorRow, cursorColumn)
}

// Fyne can clip the ASCII underscore glyph at some non-integer DPI scales.
// Substitute a one-cell low macron only for rendering; the terminal buffer and
// commands retain the original underscore rune.
func terminalDisplayText(value string) string {
	return strings.Map(func(character rune) rune {
		if character == '_' {
			return 'ˍ'
		}
		return character
	}, value)
}

func (a *application) updateTerminalCursor(value string) {
	lines := strings.Split(value, "\n")
	row := len(lines) - 1
	column := len([]rune(lines[row]))
	a.updateTerminalCursorAt(row, column)
}

func (a *application) updateTerminalCursorAt(row, column int) {
	if a.terminalCursor == nil || a.terminalViewport == nil {
		return
	}
	textSize := fyne.MeasureText("M", theme.Size(theme.SizeNameText), fyne.TextStyle{Monospace: true})
	padding := theme.Size(theme.SizeNamePadding)
	availableHeight := a.terminalViewport.Size().Height - padding*2
	visibleRows := int(availableHeight / textSize.Height)
	position, cellSize, ok := terminalCellPosition(a.terminal, row, column)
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
	a.terminalCursor.Resize(fyne.NewSize(cellSize.Width*0.35, cellSize.Height))
	a.terminalCursor.Move(fyne.NewPos(x, padding+position.Y))
	if a.client != nil {
		a.setTerminalCursorVisible(true)
		select {
		case a.cursorBlinkPulse <- struct{}{}:
		default:
		}
	}
	a.terminalCursor.Refresh()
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

func (a *application) setTerminalCursorVisible(visible bool) {
	if a.terminalCursor == nil {
		return
	}
	a.terminalCursor.FillColor = terminalCursorHidden
	if visible {
		a.terminalCursor.FillColor = terminalCursorColor
	}
	a.terminalCursor.Refresh()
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
					if a.terminalCursor != nil && a.client != nil {
						a.setTerminalCursorVisible(true)
					}
				})
			case <-ticker.C:
				visible = !visible
				fyne.Do(func() {
					if a.terminalCursor == nil {
						return
					}
					a.setTerminalCursorVisible(a.client != nil && visible)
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

func (a *application) queueOutput(data []byte) {
	if len(data) == 0 {
		return
	}
	a.outputQueueMu.Lock()
	a.outputQueue = append(a.outputQueue, data...)
	if a.outputFlushScheduled {
		a.outputQueueMu.Unlock()
		return
	}
	a.outputFlushScheduled = true
	a.outputQueueMu.Unlock()
	time.AfterFunc(16*time.Millisecond, func() { fyne.Do(a.flushOutputQueue) })
}

func (a *application) flushOutputQueue() {
	a.outputQueueMu.Lock()
	data := append([]byte(nil), a.outputQueue...)
	a.outputQueue = a.outputQueue[:0]
	a.outputFlushScheduled = false
	a.outputQueueMu.Unlock()
	if len(data) > 0 {
		a.appendOutput(string(data))
	}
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
