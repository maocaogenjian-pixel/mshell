package ui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/mattn/go-runewidth"

	"mshell/internal/config"
	"mshell/internal/localterminal"
	"mshell/internal/sshclient"
)

const (
	applicationName          = "MShell"
	applicationVersion       = "6.0.0"
	nativeApplicationVersion = "V" + applicationVersion
	maxTerminalCharacters    = 30_000
	maxOutputQueueBytes      = 512 * 1024
	terminalOutputFlushDelay = 60 * time.Millisecond
	maxRenderedCharacters    = 12_000
	maxRenderedRows          = 400
)

type application struct {
	window fyne.Window
	store  *config.Store

	sessions         []config.Session
	folders          []string
	sessionRows      []sessionRow
	sessionRowItems  []*sessionListRow
	draggingSession  bool
	collapsedFolders map[string]bool
	selected         int
	client           terminalSession
	sessionKind      string
	connecting       bool

	list                *widget.List
	name                *widget.Entry
	folder              *widget.Select
	host                *widget.Entry
	port                *widget.Entry
	username            *widget.Entry
	auth                *widget.Select
	password            *widget.Entry
	keyPath             *widget.Entry
	passphrase          *widget.Entry
	passwordRow         *fyne.Container
	keyFormRow          *fyne.Container
	passphraseRow       *fyne.Container
	terminal            *interactiveTerminal
	terminalCursor      *canvas.Rectangle
	terminalViewport    *fyne.Container
	quickCommands       []config.QuickCommand
	quickCommandsBox    *fyne.Container
	connTitle           *widget.Label
	status              *widget.Label
	statusDot           *canvas.Circle
	tabCloseBtn         *widget.Button
	newTabBtn           *widget.Button
	connectBtn          *widget.Button
	disconnectBtn       *widget.Button
	settingsForm        fyne.CanvasObject
	settingsDialog      *dialog.CustomDialog
	sessionManager      fyne.CanvasObject
	managerDialog       *widget.PopUp
	managerBtn          *widget.Button
	managerCloseBtn     *widget.Button
	recentPopup         *widget.PopUp
	recentBtn           *widget.Button
	quickCommandsDialog *widget.PopUp
	terminalCard        *widget.Card
	fullScreenBtn       *widget.Button
	downloadDirBtn      *widget.Button
	terminalOnly        bool
	cursorBlinkStop     chan struct{}
	cursorBlinkPulse    chan struct{}
	cursorBlinkClose    sync.Once

	tabs              []*terminalTab
	activeTabID       string
	tabBarBox         *fyne.Container
	terminalContainer *fyne.Container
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
	outputQueueSpare     []byte
	outputFlushScheduled bool

	resizeMu       sync.Mutex
	resizeTimer    *time.Timer
	desiredRows    int
	desiredColumns int
	appliedRows    int
	appliedColumns int

	inputQueue     chan []byte
	inputStop      chan struct{}
	inputCloseOnce sync.Once
	dirty          bool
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

type sessionRow struct {
	folder       bool
	nested       bool
	folderName   string
	sessionIndex int
	label        string
}

type rowActionButton struct {
	widget.Button
	row *sessionListRow
}

func newRowActionButton(icon fyne.Resource, tapped func(), row *sessionListRow) *rowActionButton {
	b := &rowActionButton{row: row}
	b.Icon = icon
	b.OnTapped = tapped
	b.Importance = widget.LowImportance
	b.ExtendBaseWidget(b)
	return b
}

func (b *rowActionButton) MouseIn(e *desktop.MouseEvent) {
	b.Button.MouseIn(e)
	if b.row != nil {
		b.row.setButtonHovered(true)
	}
}

func (b *rowActionButton) MouseOut() {
	b.Button.MouseOut()
	if b.row != nil {
		b.row.setButtonHovered(false)
	}
}

type sessionListRow struct {
	widget.BaseWidget
	icon             *widget.Icon
	label            *widget.Label
	dropBackground   *canvas.Rectangle
	toggleButton     *widget.Button
	connectButton    *rowActionButton
	editButton       *rowActionButton
	copyButton       *rowActionButton
	deleteButton     *rowActionButton
	id               widget.ListItemID
	folder           bool
	nested           bool
	canConnect       bool
	canEdit          bool
	canCopy          bool
	canDelete        bool
	rowHovered       bool
	buttonHovered    bool
	hoverTimer       *time.Timer
	onSelect         func(widget.ListItemID)
	onConnect        func(widget.ListItemID)
	onEdit           func(widget.ListItemID)
	onCopy           func(widget.ListItemID)
	onDelete         func(widget.ListItemID)
	onDrag           func(widget.ListItemID, fyne.Position, bool)
	dragCursorActive func() bool
	dragPosition     fyne.Position
}

func newSessionListRow(onSelect, onConnect, onEdit, onDelete func(widget.ListItemID)) *sessionListRow {
	row := &sessionListRow{
		icon:           widget.NewIcon(theme.ComputerIcon()),
		label:          widget.NewLabelWithStyle("会话名称", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		dropBackground: canvas.NewRectangle(color.NRGBA{R: 32, G: 112, B: 244, A: 42}),
		onSelect:       onSelect,
		onConnect:      onConnect,
		onEdit:         onEdit,
		onDelete:       onDelete,
	}
	row.dropBackground.Hide()
	row.connectButton = newRowActionButton(chainLinkIcon, func() {
		if row.onConnect != nil {
			row.onConnect(row.id)
		}
	}, row)
	row.connectButton.Hide()
	row.toggleButton = widget.NewButtonWithIcon("", theme.MenuDropDownIcon(), func() {
		if row.onSelect != nil {
			row.onSelect(row.id)
		}
	})
	row.toggleButton.Importance = widget.LowImportance
	row.editButton = newRowActionButton(theme.DocumentCreateIcon(), func() {
		if row.onEdit != nil {
			row.onEdit(row.id)
		}
	}, row)
	row.editButton.Hide()
	row.copyButton = newRowActionButton(theme.ContentCopyIcon(), func() {
		if row.onCopy != nil {
			row.onCopy(row.id)
		}
	}, row)
	row.copyButton.Hide()
	row.deleteButton = newRowActionButton(theme.DeleteIcon(), func() {
		if row.onDelete != nil {
			row.onDelete(row.id)
		}
	}, row)
	row.deleteButton.Hide()
	row.ExtendBaseWidget(row)
	return row
}

func (r *sessionListRow) CreateRenderer() fyne.WidgetRenderer {
	return &sessionListRowRenderer{row: r, icon: r.icon, label: r.label, dropBackground: r.dropBackground, toggleButton: r.toggleButton, connectButton: r.connectButton, editButton: r.editButton, copyButton: r.copyButton, deleteButton: r.deleteButton}
}

type sessionListRowRenderer struct {
	row            *sessionListRow
	icon           *widget.Icon
	label          *widget.Label
	dropBackground *canvas.Rectangle
	toggleButton   *widget.Button
	connectButton  *rowActionButton
	editButton     *rowActionButton
	copyButton     *rowActionButton
	deleteButton   *rowActionButton
}

// terminalPanelLayout is a border layout without the standard inter-object
// padding. The tab header must touch the terminal viewport exactly; each tab
// paints its own active/inactive bottom treatment.
type terminalPanelLayout struct {
	top    fyne.CanvasObject
	bottom fyne.CanvasObject
}

func (l *terminalPanelLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	topHeight := l.top.MinSize().Height
	bottomHeight := l.bottom.MinSize().Height
	l.top.Move(fyne.NewPos(0, 0))
	l.top.Resize(fyne.NewSize(size.Width, topHeight))
	l.bottom.Move(fyne.NewPos(0, size.Height-bottomHeight))
	l.bottom.Resize(fyne.NewSize(size.Width, bottomHeight))
	middleHeight := size.Height - topHeight - bottomHeight
	if middleHeight < 0 {
		middleHeight = 0
	}
	for _, object := range objects {
		if object == l.top || object == l.bottom {
			continue
		}
		object.Move(fyne.NewPos(0, topHeight))
		object.Resize(fyne.NewSize(size.Width, middleHeight))
	}
}

func (l *terminalPanelLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	topSize := l.top.MinSize()
	bottomSize := l.bottom.MinSize()
	middleSize := fyne.NewSize(0, 0)
	for _, object := range objects {
		if object != l.top && object != l.bottom {
			middleSize = middleSize.Max(object.MinSize())
		}
	}
	width := fyne.Max(topSize.Width, fyne.Max(bottomSize.Width, middleSize.Width))
	return fyne.NewSize(width, topSize.Height+middleSize.Height+bottomSize.Height)
}

func (r *sessionListRowRenderer) Destroy() {}

func (r *sessionListRowRenderer) Layout(size fyne.Size) {
	const iconSize float32 = 20
	const leftPadding float32 = 8
	const sessionIndent float32 = 20
	const gap float32 = 10
	const actionSize float32 = 30
	const actionGap float32 = 4
	left := leftPadding
	r.dropBackground.Move(fyne.NewPos(0, 0))
	r.dropBackground.Resize(size)
	if !r.row.folder && r.row.nested {
		left += sessionIndent
	}
	r.icon.Resize(fyne.NewSquareSize(iconSize))
	r.icon.Move(fyne.NewPos(left, (size.Height-iconSize)/2))
	actionsWidth := float32(0)
	maxButtons := 0
	if r.row.canDelete {
		maxButtons++
	}
	if r.row.canEdit {
		maxButtons++
	}
	if r.row.canConnect {
		maxButtons++
	}
	if maxButtons > 0 {
		actionsWidth = actionSize*float32(maxButtons) + actionGap*float32(maxButtons-1)
	}
	if r.row.canCopy {
		actionsWidth += actionSize + actionGap
	}
	x := size.Width - 4
	buttons := []fyne.CanvasObject{r.deleteButton, r.editButton, r.copyButton, r.connectButton}
	for _, button := range buttons {
		if !button.Visible() {
			continue
		}
		width := actionSize
		x -= width
		button.Resize(fyne.NewSize(width, actionSize))
		button.Move(fyne.NewPos(x, (size.Height-actionSize)/2))
		x -= actionGap
	}
	labelSize := r.label.MinSize()
	labelLeft := left + iconSize + gap
	labelWidth := size.Width - labelLeft - actionsWidth - 8
	if r.row.folder && r.toggleButton.Visible() {
		labelWidth -= actionSize + actionGap
		if labelWidth > labelSize.Width {
			labelWidth = labelSize.Width
		}
	}
	if labelWidth < 1 {
		labelWidth = 1
	}
	r.label.Resize(fyne.NewSize(labelWidth, labelSize.Height))
	r.label.Move(fyne.NewPos(labelLeft, (size.Height-labelSize.Height)/2))
	if r.toggleButton.Visible() {
		r.toggleButton.Resize(fyne.NewSquareSize(actionSize))
		r.toggleButton.Move(fyne.NewPos(labelLeft+labelWidth+actionGap, (size.Height-actionSize)/2))
	}
}

func (r *sessionListRowRenderer) MinSize() fyne.Size {
	labelSize := r.label.MinSize()
	height := labelSize.Height
	if height < 20 {
		height = 20
	}
	return fyne.NewSize(144+labelSize.Width, height+8)
}

func (r *sessionListRowRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.dropBackground, r.icon, r.label, r.toggleButton, r.connectButton, r.copyButton, r.editButton, r.deleteButton}
}

func (r *sessionListRowRenderer) Refresh() {
	r.dropBackground.Refresh()
	r.icon.Refresh()
	r.label.Refresh()
	r.toggleButton.Refresh()
	r.connectButton.Refresh()
	r.copyButton.Refresh()
	r.editButton.Refresh()
	r.deleteButton.Refresh()
}

func (r *sessionListRow) checkHoverState() {
	isHovered := r.rowHovered || r.buttonHovered
	if isHovered {
		if r.hoverTimer != nil {
			r.hoverTimer.Stop()
			r.hoverTimer = nil
		}
		r.updateActionButtons()
	} else {
		if r.hoverTimer != nil {
			r.hoverTimer.Stop()
		}
		r.hoverTimer = time.AfterFunc(60*time.Millisecond, func() {
			fyne.Do(func() {
				if !r.rowHovered && !r.buttonHovered {
					r.updateActionButtons()
				}
			})
		})
	}
}

func (r *sessionListRow) setButtonHovered(hovered bool) {
	r.buttonHovered = hovered
	r.checkHoverState()
}

func (r *sessionListRow) MouseIn(_ *desktop.MouseEvent) {
	r.rowHovered = true
	r.checkHoverState()
}

func (r *sessionListRow) MouseMoved(_ *desktop.MouseEvent) {
	if !r.rowHovered {
		r.rowHovered = true
		r.checkHoverState()
	}
}

func (r *sessionListRow) MouseOut() {
	r.rowHovered = false
	r.checkHoverState()
}

func (r *sessionListRow) updateActionButtons() {
	isHovered := r.rowHovered || r.buttonHovered
	if isHovered {
		if r.canConnect {
			r.connectButton.Show()
		} else {
			r.connectButton.Hide()
		}
		if r.canCopy {
			r.copyButton.Show()
		} else {
			r.copyButton.Hide()
		}
		if r.canEdit {
			r.editButton.Show()
		} else {
			r.editButton.Hide()
		}
		if r.canDelete {
			r.deleteButton.Show()
		} else {
			r.deleteButton.Hide()
		}
	} else {
		r.connectButton.Hide()
		r.copyButton.Hide()
		r.editButton.Hide()
		r.deleteButton.Hide()
	}
	r.Refresh()
}

func (r *sessionListRow) Tapped(_ *fyne.PointEvent) {
	if r.onSelect != nil {
		r.onSelect(r.id)
	}
}

func (r *sessionListRow) Dragged(event *fyne.DragEvent) {
	if r.folder || r.onDrag == nil {
		return
	}
	r.dragPosition = event.AbsolutePosition
	r.onDrag(r.id, r.dragPosition, false)
}

func (r *sessionListRow) DragEnd() {
	if r.folder || r.onDrag == nil {
		return
	}
	r.onDrag(r.id, r.dragPosition, true)
}

func (r *sessionListRow) Cursor() desktop.Cursor {
	if r.dragCursorActive != nil && r.dragCursorActive() {
		return sessionMoveCursor
	}
	return desktop.DefaultCursor
}

func (r *sessionListRow) setDropTarget(target bool) {
	if target {
		r.dropBackground.Show()
	} else {
		r.dropBackground.Hide()
	}
	r.Refresh()
}

func (r *sessionListRow) DoubleTapped(_ *fyne.PointEvent) {
	if r.onConnect != nil {
		r.onConnect(r.id)
	}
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
	title       string
	active      bool
	dotColor    color.Color
	textSize    fyne.Size
	onSelect    func()
	onClose     func()
	onSecondary func(*fyne.PointEvent)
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

func (t *tabItemWidget) TappedSecondary(event *fyne.PointEvent) {
	if t.onSecondary != nil {
		t.onSecondary(event)
	}
}

func (t *tabItemWidget) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(color.NRGBA{R: 26, G: 29, B: 36, A: 255})
	bg.CornerRadius = 6
	bg.StrokeWidth = 1
	bg.StrokeColor = color.NRGBA{R: 45, G: 50, B: 62, A: 255}

	textColor := color.NRGBA{R: 148, G: 163, B: 184, A: 255}
	if t.active {
		bg.FillColor = terminalBackgroundColor
		bg.StrokeColor = terminalBackgroundColor
		textColor = color.NRGBA{R: 248, G: 250, B: 252, A: 255}
	}

	dot := canvas.NewCircle(t.dotColor)
	dotBox := container.NewGridWrap(fyne.NewSize(8, 8), dot)

	title := canvas.NewText(t.title, textColor)
	title.TextSize = 12
	title.TextStyle = fyne.TextStyle{Bold: t.active}

	closeBtn := newTabCloseBtn(t.onClose)
	closeBox := container.NewGridWrap(fyne.NewSize(16, 16), closeBtn)
	bottomBridge := canvas.NewRectangle(color.Transparent)
	if t.active {
		bottomBridge.FillColor = terminalBackgroundColor
	}

	return &tabItemRenderer{
		tab:          t,
		bg:           bg,
		bottomBridge: bottomBridge,
		dotBox:       dotBox,
		title:        title,
		closeBox:     closeBox,
	}
}

type tabItemRenderer struct {
	tab          *tabItemWidget
	bg           *canvas.Rectangle
	bottomBridge *canvas.Rectangle
	dotBox       *fyne.Container
	title        *canvas.Text
	closeBox     *fyne.Container
}

func (r *tabItemRenderer) Destroy() {}

func (r *tabItemRenderer) Layout(s fyne.Size) {
	joinHeight := theme.Size(theme.SizeNamePadding)
	tabHeight := s.Height - joinHeight
	if tabHeight < 1 {
		tabHeight = s.Height
	}
	backgroundSize := fyne.NewSize(s.Width, tabHeight)
	if r.tab.active {
		backgroundSize.Height = s.Height
	}
	r.bg.Resize(backgroundSize)
	r.bg.Move(fyne.NewPos(0, 0))
	bridgeHeight := theme.Size(theme.SizeNamePadding) * 2
	r.bottomBridge.Resize(fyne.NewSize(s.Width, bridgeHeight))
	r.bottomBridge.Move(fyne.NewPos(0, s.Height-bridgeHeight))

	dotSize := fyne.NewSize(8, 8)
	r.dotBox.Resize(dotSize)
	r.dotBox.Move(fyne.NewPos(10, (tabHeight-dotSize.Height)/2))

	textSize := r.tab.textSize
	r.title.Resize(textSize)
	r.title.Move(fyne.NewPos(24, (tabHeight-textSize.Height)/2))

	closeSize := fyne.NewSize(16, 16)
	r.closeBox.Resize(closeSize)
	r.closeBox.Move(fyne.NewPos(s.Width-closeSize.Width-6, (tabHeight-closeSize.Height)/2))
}

func (r *tabItemRenderer) MinSize() fyne.Size {
	w := 10 + 8 + 6 + r.tab.textSize.Width + 8 + 16 + 8
	return fyne.NewSize(w, 28+theme.Size(theme.SizeNamePadding))
}

func (r *tabItemRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.bottomBridge, r.dotBox, r.title, r.closeBox}
}

func (r *tabItemRenderer) Refresh() {
	if r.tab.active {
		r.bg.FillColor = terminalBackgroundColor
		r.bg.StrokeColor = terminalBackgroundColor
		r.bottomBridge.FillColor = terminalBackgroundColor
		r.title.Color = color.NRGBA{R: 248, G: 250, B: 252, A: 255}
		r.title.TextStyle = fyne.TextStyle{Bold: true}
	} else {
		r.bg.FillColor = color.NRGBA{R: 26, G: 29, B: 36, A: 255}
		r.bg.StrokeColor = color.NRGBA{R: 45, G: 50, B: 62, A: 255}
		r.bottomBridge.FillColor = color.Transparent
		r.title.Color = color.NRGBA{R: 148, G: 163, B: 184, A: 255}
		r.title.TextStyle = fyne.TextStyle{Bold: false}
	}
	r.title.Text = r.tab.title
	r.bg.Refresh()
	r.bottomBridge.Refresh()
	r.title.Refresh()
	r.dotBox.Refresh()
	r.closeBox.Refresh()
}

func startMemoryScavenger() {
	go func() {
		ticker := time.NewTicker(45 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			debug.FreeOSMemory()
		}
	}()
}

func Run() {
	sshclient.PrepareTransferTools()
	debug.SetGCPercent(50)
	startMemoryScavenger()
	store, err := config.DefaultStore()
	if err != nil {
		panic(err)
	}
	app.SetMetadata(fyne.AppMetadata{
		ID:      "com.mshell.client",
		Name:    applicationName,
		Version: applicationVersion,
		Build:   1,
		Release: true,
	})
	setNativeAppMetadata(applicationName, nativeApplicationVersion)
	fyneApp := app.NewWithID("com.mshell.client")
	fyneApp.SetIcon(mshellAppIcon)
	fyneApp.Settings().SetTheme(newAppTheme())
	w := fyneApp.NewWindow("MShell - SSH 客户端")
	w.SetIcon(mshellAppIcon)
	a := &application{
		window: w, store: store, selected: -1,
		cursorBlinkStop: make(chan struct{}), cursorBlinkPulse: make(chan struct{}, 1),
	}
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
	if a.collapsedFolders == nil {
		a.collapsedFolders = make(map[string]bool)
	}
	a.name = widget.NewEntry()
	a.name.SetPlaceHolder("例如：生产服务器")
	a.folder = widget.NewSelect([]string{"未分组"}, nil)
	a.folder.SetSelected("未分组")
	a.host = widget.NewEntry()
	a.host.SetPlaceHolder("IP 地址或域名")
	a.port = widget.NewEntry()
	a.port.SetText("22")
	a.username = widget.NewEntry()
	a.auth = widget.NewSelect([]string{"密码", "私钥"}, a.updateAuthFields)
	a.auth.SetSelected("密码")
	a.password = widget.NewPasswordEntry()
	a.password.SetPlaceHolder("留空则继续使用已保存密码")
	a.keyPath = widget.NewEntry()
	a.keyPath.SetPlaceHolder("OpenSSH 私钥路径")
	chooseKey := widget.NewButtonWithIcon("选择", theme.FolderOpenIcon(), a.choosePrivateKey)
	keyPicker := container.NewBorder(nil, nil, nil, chooseKey, a.keyPath)
	a.passphrase = widget.NewPasswordEntry()
	a.passphrase.SetPlaceHolder("如私钥未加密，请留空")
	a.passwordRow = settingsField("密码", a.password)
	a.keyFormRow = settingsField("私钥文件", keyPicker)
	a.passphraseRow = settingsField("私钥密码", a.passphrase)

	folderField := settingsField("选择分组", borderedInput(a.folder))
	generalFields := container.NewGridWithColumns(2,
		settingsField("会话名称", a.name), settingsField("主机地址", a.host),
		settingsField("端口", a.port), settingsField("用户名", a.username),
	)
	authFields := container.NewGridWithColumns(2, settingsField("认证方式", borderedInput(a.auth)), a.passwordRow)
	form := container.NewVBox(
		folderField,
		generalFields,
		authFields,
		a.keyFormRow,
		a.passphraseRow,
	)
	a.settingsForm = container.NewPadded(form)

	a.list = widget.NewList(
		func() int { return len(a.sessionRows) },
		func() fyne.CanvasObject {
			item := newSessionListRow(
				func(id widget.ListItemID) { a.list.Select(id) },
				a.connectSessionFromList,
				a.editSessionFromList,
				a.deleteSessionFromList,
			)
			item.onCopy = a.copySessionFromList
			item.onDrag = a.dragSessionRow
			item.dragCursorActive = func() bool { return a.draggingSession }
			a.sessionRowItems = append(a.sessionRowItems, item)
			return item
		},
		func(id widget.ListItemID, object fyne.CanvasObject) {
			if id >= 0 && id < len(a.sessionRows) {
				item := object.(*sessionListRow)
				row := a.sessionRows[id]
				item.id = id
				item.folder = row.folder
				item.nested = row.nested
				item.label.SetText(row.label)
				item.rowHovered = false
				item.buttonHovered = false
				if item.hoverTimer != nil {
					item.hoverTimer.Stop()
					item.hoverTimer = nil
				}
				if row.folder {
					item.canConnect = false
					item.canCopy = false
					item.toggleButton.Show()
					if row.folderName == "未分组" {
						item.canEdit = false
						item.canDelete = false
					} else {
						item.canEdit = true
						item.canDelete = true
					}
					if a.collapsedFolders[row.folderName] {
						item.icon.SetResource(theme.FolderIcon())
						item.toggleButton.SetIcon(theme.MenuExpandIcon())
					} else {
						item.icon.SetResource(theme.FolderOpenIcon())
						item.toggleButton.SetIcon(theme.MenuDropDownIcon())
					}
				} else {
					item.toggleButton.Hide()
					item.canConnect = true
					item.canCopy = true
					item.canEdit = true
					item.canDelete = true
					item.icon.SetResource(theme.ComputerIcon())
				}
				item.updateActionButtons()
			}
		},
	)
	a.list.OnSelected = a.selectSessionRow
	newBtn := widget.NewButtonWithIcon("新建会话", theme.ContentAddIcon(), func() {
		a.newSession()
		a.hideSessionManager()
		a.showConnectionSettings()
	})
	newBtn.Importance = widget.HighImportance
	newFolderBtn := widget.NewButtonWithIcon("新建文件夹", theme.FolderNewIcon(), a.createFolder)
	openConfigBtn := widget.NewButtonWithIcon("打开配置目录", theme.FolderOpenIcon(), a.openConfigDirectory)
	a.connectBtn = widget.NewButtonWithIcon("连接", theme.LoginIcon(), a.connect)
	a.connectBtn.Importance = widget.HighImportance
	a.disconnectBtn = widget.NewButtonWithIcon("断开", theme.LogoutIcon(), a.disconnect)
	a.disconnectBtn.Disable()
	sidebarActions := container.NewVBox(
		container.NewGridWithColumns(2, newBtn, newFolderBtn),
		openConfigBtn,
	)
	sidebarContent := container.NewBorder(nil, sidebarActions, nil, nil, a.list)
	managerTitle := widget.NewLabelWithStyle("会话管理", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	a.managerCloseBtn = widget.NewButtonWithIcon("", theme.CancelIcon(), a.hideSessionManager)
	a.managerCloseBtn.Importance = widget.LowImportance
	managerHeader := container.NewBorder(nil, nil, managerTitle, a.managerCloseBtn)
	a.sessionManager = container.NewBorder(managerHeader, nil, nil, nil, widget.NewCard("", "", sidebarContent))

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

	// Keep each control at its natural height and share the bar's vertical
	// centre, including the horizontally scrollable command list.
	centeredCommands := container.New(layout.NewCustomPaddedVBoxLayout(0), layout.NewSpacer(), a.quickCommandsBox, layout.NewSpacer())
	quickCommandsScroll := container.NewHScroll(centeredCommands)
	addQuickCmdBtn := widget.NewButtonWithIcon("添加", theme.ContentAddIcon(), a.showAddQuickCommandDialog)
	manageQuickCmdBtn := widget.NewButtonWithIcon("管理", theme.DocumentCreateIcon(), a.showManageQuickCommandsDialog)
	quickCmdActions := container.NewHBox(addQuickCmdBtn, manageQuickCmdBtn)
	quickCmdLabel := widget.NewLabelWithStyle("常用命令:", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	quickCommandsBar := container.NewBorder(nil, nil, container.NewCenter(quickCmdLabel), container.NewCenter(quickCmdActions), quickCommandsScroll)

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
	a.managerBtn = widget.NewButtonWithIcon("", theme.FolderOpenIcon(), a.showSessionManager)
	a.managerBtn.Importance = widget.LowImportance
	a.recentBtn = widget.NewButtonWithIcon("", quickConnectIcon, a.toggleRecentConnections)
	a.recentBtn.Importance = widget.LowImportance
	a.downloadDirBtn = widget.NewButtonWithIcon("", theme.DownloadIcon(), a.openDownloadDirectory)
	a.downloadDirBtn.Importance = widget.LowImportance

	a.tabBarBox = container.NewHBox()
	tabScroll := container.NewHScroll(a.tabBarBox)
	terminalTools := container.NewHBox(a.managerBtn, a.recentBtn)
	terminalActions := container.NewHBox(a.downloadDirBtn, a.fullScreenBtn)
	terminalHeader := container.NewBorder(nil, nil, container.NewCenter(terminalTools), container.NewCenter(terminalActions), tabScroll)

	a.terminalContainer = container.NewStack()
	quickCommandsPanel := container.NewPadded(quickCommandsBar)
	terminalPanel := container.New(&terminalPanelLayout{top: terminalHeader, bottom: quickCommandsPanel}, terminalHeader, quickCommandsPanel, a.terminalContainer)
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

	a.window.SetContent(container.NewPadded(a.terminalCard))
	a.updateAuthFields(a.auth.Selected)
}

func (a *application) showSessionManager() {
	a.hideRecentConnections()
	if a.managerDialog == nil {
		a.managerDialog = widget.NewModalPopUp(a.sessionManager, a.window.Canvas())
		a.managerDialog.Resize(fyne.NewSize(500, 650))
	}
	a.managerDialog.Show()
}

func (a *application) toggleRecentConnections() {
	if a.recentPopup != nil && a.recentPopup.Visible() {
		a.hideRecentConnections()
		return
	}
	recent := a.recentSessions(8)
	rows := container.NewVBox()
	if len(recent) == 0 {
		rows.Add(widget.NewLabel("暂无最近连接"))
	} else {
		for _, session := range recent {
			s := session
			button := widget.NewButtonWithIcon(s.Name, chainLinkIcon, func() {
				a.hideRecentConnections()
				if a.connecting {
					return
				}
				for index := range a.sessions {
					if a.sessions[index].ID == s.ID {
						a.selected = index
						break
					}
				}
				a.connectSession(s, false)
			})
			button.Alignment = widget.ButtonAlignLeading
			button.Importance = widget.LowImportance
			rows.Add(button)
		}
	}
	content := container.NewPadded(container.NewVBox(
		widget.NewLabelWithStyle("最近连接", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewSeparator(),
		rows,
	))
	fixed := container.NewGridWrap(fyne.NewSize(280, content.MinSize().Height), content)
	a.recentPopup = widget.NewPopUp(fixed, a.window.Canvas())
	a.recentPopup.ShowAtRelativePosition(fyne.NewPos(0, a.recentBtn.Size().Height+4), a.recentBtn)
}

func (a *application) hideRecentConnections() {
	if a.recentPopup != nil {
		a.recentPopup.Hide()
		a.recentPopup = nil
	}
}

func (a *application) recentSessions(limit int) []config.Session {
	recent := make([]config.Session, 0, len(a.sessions))
	for _, session := range a.sessions {
		if session.LastConnectedAt > 0 {
			recent = append(recent, session)
		}
	}
	sort.SliceStable(recent, func(i, j int) bool {
		return recent[i].LastConnectedAt > recent[j].LastConnectedAt
	})
	if limit > 0 && len(recent) > limit {
		recent = recent[:limit]
	}
	return recent
}

func (a *application) markSessionConnected(sessionID string) error {
	if sessionID == "" || a.store == nil {
		return nil
	}
	for index := range a.sessions {
		if a.sessions[index].ID != sessionID {
			continue
		}
		previous := a.sessions[index].LastConnectedAt
		a.sessions[index].LastConnectedAt = time.Now().UnixNano()
		if err := a.store.Save(a.sessions); err != nil {
			a.sessions[index].LastConnectedAt = previous
			return fmt.Errorf("保存最近连接失败：%w", err)
		}
		return nil
	}
	return nil
}

func (a *application) hideSessionManager() {
	if a.managerDialog != nil {
		a.managerDialog.Hide()
	}
}

func (a *application) openConfigDirectory() {
	if a.store == nil {
		a.showError(errors.New("配置目录不可用"))
		return
	}
	directory := filepath.Dir(a.store.Path())
	if err := os.MkdirAll(directory, 0o700); err != nil {
		a.showError(fmt.Errorf("创建配置目录失败：%w", err))
		return
	}
	a.openDirectory(directory, "配置目录")
}

func (a *application) openDownloadDirectory() {
	home, err := os.UserHomeDir()
	if err != nil {
		a.showError(fmt.Errorf("获取下载目录失败：%w", err))
		return
	}
	directory := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		a.showError(fmt.Errorf("创建下载目录失败：%w", err))
		return
	}
	a.openDirectory(directory, "下载目录")
}

func (a *application) openDirectory(directory, label string) {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", directory)
	case "windows":
		command = exec.Command("explorer", directory)
	default:
		command = exec.Command("xdg-open", directory)
	}
	if err := command.Start(); err != nil {
		a.showError(fmt.Errorf("打开%s失败：%w", label, err))
		return
	}
	go func() { _ = command.Wait() }()
}

func (a *application) load() error {
	sessions, err := a.store.Load()
	if err != nil {
		return err
	}
	a.sessions = sessions
	folders, err := a.store.LoadFolders()
	if err != nil {
		return err
	}
	a.folders = folders
	for _, session := range sessions {
		a.ensureFolder(session.Folder)
	}
	a.refreshFolderOptions()
	a.rebuildSessionRows()
	if len(sessions) > 0 {
		a.selectRowForSession(0)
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
	a.folder.SetSelected("未分组")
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
	a.populateSessionForm(s)
}

func (a *application) populateSessionForm(s config.Session) {
	a.name.SetText(s.Name)
	if s.Folder == "" {
		a.folder.SetSelected("未分组")
	} else {
		a.folder.SetSelected(s.Folder)
	}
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

func (a *application) rebuildSessionRows() {
	groups := make(map[string][]int)
	ungrouped := make([]int, 0)
	for _, folder := range a.folders {
		if folder = strings.TrimSpace(folder); folder != "" {
			groups[folder] = nil
		}
	}
	for index, session := range a.sessions {
		folder := strings.TrimSpace(session.Folder)
		if folder == "" {
			ungrouped = append(ungrouped, index)
			continue
		}
		groups[folder] = append(groups[folder], index)
	}
	folders := make([]string, 0, len(groups))
	for folder := range groups {
		folders = append(folders, folder)
	}
	sort.Strings(folders)
	rows := make([]sessionRow, 0, len(a.sessions)+len(folders))
	for _, index := range ungrouped {
		rows = append(rows, sessionRow{sessionIndex: index, label: a.sessions[index].Name})
	}
	for _, folder := range folders {
		rows = append(rows, sessionRow{folder: true, folderName: folder, sessionIndex: -1, label: folder})
		if a.collapsedFolders[folder] {
			continue
		}
		for _, index := range groups[folder] {
			rows = append(rows, sessionRow{nested: true, sessionIndex: index, label: a.sessions[index].Name})
		}
	}
	a.sessionRows = rows
	if a.list != nil {
		a.list.Refresh()
	}
}

func (a *application) ensureFolder(folder string) {
	folder = strings.TrimSpace(folder)
	if folder == "" || folder == "未分组" {
		return
	}
	for _, existing := range a.folders {
		if existing == folder {
			return
		}
	}
	a.folders = append(a.folders, folder)
	sort.Strings(a.folders)
}

func (a *application) refreshFolderOptions() {
	if a.folder == nil {
		return
	}
	current := a.folder.Selected
	options := make([]string, 0, len(a.folders)+1)
	options = append(options, "未分组")
	options = append(options, a.folders...)
	a.folder.SetOptions(options)
	found := false
	for _, option := range options {
		if option == current {
			found = true
			break
		}
	}
	if !found {
		current = "未分组"
	}
	a.folder.SetSelected(current)
}

func (a *application) createFolder() {
	a.showFolderNameDialog("新建文件夹", "", func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || name == "未分组" {
			dialog.ShowInformation("提示", "请输入有效的文件夹名称", a.window)
			return
		}
		before := len(a.folders)
		a.ensureFolder(name)
		if len(a.folders) == before {
			dialog.ShowInformation("提示", "文件夹已存在", a.window)
			return
		}
		if err := a.store.SaveFolders(a.folders); err != nil {
			a.showError(err)
			return
		}
		a.refreshFolderOptions()
		a.rebuildSessionRows()
	})
}

func (a *application) showFolderNameDialog(title, initial string, onSave func(string)) {
	entry := widget.NewEntry()
	entry.SetPlaceHolder("例如：生产环境")
	entry.SetText(initial)
	field := settingsField("文件夹名称", entry)
	content := container.NewGridWrap(fyne.NewSize(380, field.MinSize().Height), field)
	d := dialog.NewCustomConfirm(title, "保存", "取消", content, func(ok bool) {
		if ok && onSave != nil {
			onSave(entry.Text)
		}
	}, a.window)
	d.Resize(fyne.NewSize(460, 210))
	d.Show()
	a.window.Canvas().Focus(entry)
}

func (a *application) selectSessionRow(id widget.ListItemID) {
	if id < 0 || id >= len(a.sessionRows) {
		return
	}
	row := a.sessionRows[id]
	if row.folder {
		a.collapsedFolders[row.folderName] = !a.collapsedFolders[row.folderName]
		a.list.UnselectAll()
		a.rebuildSessionRows()
		return
	}
	a.selected = row.sessionIndex
	session := a.sessions[row.sessionIndex]
	// Let List paint the selection before updating the hidden edit form.
	time.AfterFunc(time.Millisecond, func() {
		fyne.Do(func() {
			if a.selected == row.sessionIndex {
				a.populateSessionForm(session)
			}
		})
	})
}

func (a *application) dragSessionRow(sourceID widget.ListItemID, position fyne.Position, finished bool) {
	a.draggingSession = !finished
	target := a.folderRowAt(position)
	for _, item := range a.sessionRowItems {
		item.setDropTarget(item == target && !finished)
	}
	if !finished || target == nil || sourceID < 0 || sourceID >= len(a.sessionRows) {
		return
	}
	source := a.sessionRows[sourceID]
	if source.folder || source.sessionIndex < 0 || source.sessionIndex >= len(a.sessions) {
		return
	}
	targetRow := a.sessionRows[target.id]
	if err := a.moveSessionToFolder(source.sessionIndex, targetRow.folderName); err != nil {
		a.showError(err)
		return
	}
	a.collapsedFolders[targetRow.folderName] = false
	a.list.UnselectAll()
	a.rebuildSessionRows()
}

func (a *application) folderRowAt(position fyne.Position) *sessionListRow {
	driver := fyne.CurrentApp().Driver()
	for _, item := range a.sessionRowItems {
		if item == nil || !item.Visible() || !item.folder || item.id < 0 || item.id >= len(a.sessionRows) {
			continue
		}
		if driver.CanvasForObject(item) == nil {
			continue
		}
		origin := driver.AbsolutePositionForObject(item)
		size := item.Size()
		if position.X >= origin.X && position.X <= origin.X+size.Width &&
			position.Y >= origin.Y && position.Y <= origin.Y+size.Height {
			return item
		}
	}
	return nil
}

func (a *application) moveSessionToFolder(sessionIndex int, folder string) error {
	if sessionIndex < 0 || sessionIndex >= len(a.sessions) {
		return errors.New("会话不存在")
	}
	folder = strings.TrimSpace(folder)
	if folder == "" || folder == "未分组" {
		return errors.New("目标文件夹无效")
	}
	previous := a.sessions[sessionIndex].Folder
	a.sessions[sessionIndex].Folder = folder
	if a.store != nil {
		if err := a.store.Save(a.sessions); err != nil {
			a.sessions[sessionIndex].Folder = previous
			return err
		}
	}
	a.ensureFolder(folder)
	a.refreshFolderOptions()
	return nil
}

func (a *application) connectSessionFromList(id widget.ListItemID) {
	if id < 0 || id >= len(a.sessionRows) || a.sessionRows[id].folder {
		return
	}
	index := a.sessionRows[id].sessionIndex
	if index < 0 || index >= len(a.sessions) {
		return
	}
	a.selected = index
	a.hideSessionManager()
	a.connectSession(a.sessions[index], false)
}

func (a *application) copySessionFromList(id widget.ListItemID) {
	if id < 0 || id >= len(a.sessionRows) || a.sessionRows[id].folder {
		return
	}
	index, err := a.duplicateSession(a.sessionRows[id].sessionIndex)
	if err != nil {
		a.showError(err)
		return
	}
	a.selected = index
	a.rebuildSessionRows()
	a.selectRowForSession(index)
	a.setStatus("会话已复制")
}

func (a *application) duplicateSession(index int) (int, error) {
	if index < 0 || index >= len(a.sessions) {
		return -1, errors.New("会话不存在")
	}
	duplicate := a.sessions[index]
	baseName := duplicate.Name + "（副本）"
	duplicate.Name = baseName
	names := make(map[string]bool, len(a.sessions))
	for _, session := range a.sessions {
		names[session.Name] = true
	}
	for number := 2; names[duplicate.Name]; number++ {
		duplicate.Name = fmt.Sprintf("%s %d", baseName, number)
	}
	duplicate.ID = ""
	duplicate.LastConnectedAt = 0
	duplicate = config.Normalize(duplicate)
	sessions := make([]config.Session, len(a.sessions)+1)
	copy(sessions, a.sessions[:index+1])
	sessions[index+1] = duplicate
	copy(sessions[index+2:], a.sessions[index+1:])
	if a.store != nil {
		if err := a.store.Save(sessions); err != nil {
			return -1, err
		}
	}
	a.sessions = sessions
	return index + 1, nil
}

func (a *application) editSessionFromList(id widget.ListItemID) {
	if id < 0 || id >= len(a.sessionRows) {
		return
	}
	if a.sessionRows[id].folder {
		a.renameFolder(a.sessionRows[id].folderName)
		return
	}
	index := a.sessionRows[id].sessionIndex
	if index < 0 || index >= len(a.sessions) {
		return
	}
	a.selectSession(index)
	a.hideSessionManager()
	a.showConnectionSettings()
}

func (a *application) deleteSessionFromList(id widget.ListItemID) {
	if id < 0 || id >= len(a.sessionRows) {
		return
	}
	if a.sessionRows[id].folder {
		a.deleteFolder(a.sessionRows[id].folderName)
		return
	}
	index := a.sessionRows[id].sessionIndex
	if index < 0 || index >= len(a.sessions) {
		return
	}
	a.selectSession(index)
	a.deleteCurrent()
}

func (a *application) renameFolder(oldName string) {
	if oldName == "" || oldName == "未分组" {
		return
	}
	a.showFolderNameDialog("编辑文件夹", oldName, func(newName string) {
		newName = strings.TrimSpace(newName)
		if newName == "" || newName == "未分组" || newName == oldName {
			return
		}
		for _, folder := range a.folders {
			if folder == newName {
				dialog.ShowInformation("提示", "文件夹已存在", a.window)
				return
			}
		}
		selectedFolderRenamed := a.folder.Selected == oldName
		for index := range a.folders {
			if a.folders[index] == oldName {
				a.folders[index] = newName
			}
		}
		for index := range a.sessions {
			if a.sessions[index].Folder == oldName {
				a.sessions[index].Folder = newName
			}
		}
		sort.Strings(a.folders)
		if err := a.store.Save(a.sessions); err != nil {
			a.showError(err)
			return
		}
		if err := a.store.SaveFolders(a.folders); err != nil {
			a.showError(err)
			return
		}
		a.refreshFolderOptions()
		if selectedFolderRenamed {
			a.folder.SetSelected(newName)
		}
		delete(a.collapsedFolders, oldName)
		a.rebuildSessionRows()
	})
}

func (a *application) deleteFolder(name string) {
	if name == "" || name == "未分组" {
		return
	}
	if a.folderHasSessions(name) {
		dialog.ShowInformation("无法删除", "文件夹下还有会话，请先移动或删除这些会话。", a.window)
		return
	}
	dialog.ShowConfirm("删除文件夹", fmt.Sprintf("确定删除空文件夹“%s”吗？", name), func(ok bool) {
		if !ok {
			return
		}
		for index, folder := range a.folders {
			if folder == name {
				a.folders = append(a.folders[:index], a.folders[index+1:]...)
				break
			}
		}
		if err := a.store.SaveFolders(a.folders); err != nil {
			a.showError(err)
			return
		}
		a.refreshFolderOptions()
		delete(a.collapsedFolders, name)
		a.rebuildSessionRows()
	}, a.window)
}

func (a *application) folderHasSessions(name string) bool {
	for _, session := range a.sessions {
		if session.Folder == name {
			return true
		}
	}
	return false
}

func (a *application) selectRowForSession(sessionIndex int) {
	for rowIndex, row := range a.sessionRows {
		if !row.folder && row.sessionIndex == sessionIndex {
			a.list.Select(rowIndex)
			return
		}
	}
}

func (a *application) formSession() (config.Session, error) {
	port, err := strconv.Atoi(strings.TrimSpace(a.port.Text))
	if err != nil {
		return config.Session{}, errors.New("端口必须是数字")
	}
	folder := a.folder.Selected
	if folder == "未分组" {
		folder = ""
	}
	s := config.Session{
		Name: a.name.Text, Folder: folder, Host: a.host.Text, Port: port, Username: a.username.Text,
		AuthMethod: "password", Password: a.password.Text, PrivateKeyPath: a.keyPath.Text,
	}
	if a.auth.Selected == "私钥" {
		s.AuthMethod = "key"
	}
	if a.selected >= 0 && a.selected < len(a.sessions) {
		previous := a.sessions[a.selected]
		s.ID = previous.ID
		if s.AuthMethod == "password" && s.Password == "" {
			s.Password = previous.Password
		}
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
	a.ensureFolder(s.Folder)
	if err := a.store.SaveFolders(a.folders); err != nil {
		a.showError(err)
		return false
	}
	a.refreshFolderOptions()
	a.password.SetText("")
	a.rebuildSessionRows()
	a.selectRowForSession(a.selected)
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
		a.rebuildSessionRows()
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
	height := float32(390)
	if a.auth.Selected == "私钥" {
		height = 510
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
		a.window.SetContent(container.NewPadded(a.terminalCard))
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
		inputQueue:     make(chan []byte, 256),
		inputStop:      make(chan struct{}),
	}
	tab.output.MaxCharacters = maxTerminalCharacters
	tab.terminalCursor = canvas.NewRectangle(terminalCursorHidden)
	tab.terminal = newInteractiveTerminalWithCursor(func(data []byte) {
		a.sendTerminalInput(data)
	}, tab.terminalCursor)
	tab.terminal.onResize = func(size fyne.Size) {
		a.scheduleTerminalResize(tab, size)
		a.updateTabTerminalCursorAt(tab, tab.terminal.cursorRow, tab.terminal.cursorColumn)
	}
	tab.terminal.onEscape = func() bool {
		if !a.terminalOnly {
			return false
		}
		a.toggleTerminalOnly(a.fullScreenBtn)
		return true
	}
	tab.terminal.clipboardSource = a.window.Clipboard
	tab.terminal.TabWidth = 8
	styleTerminalGrid(tab.terminal, "", nil)

	bg := canvas.NewRectangle(terminalBackgroundColor)
	tab.terminalViewport = container.NewStack(bg, container.NewPadded(tab.terminal))

	go func(t *terminalTab) {
		for {
			select {
			case <-t.inputStop:
				return
			case data, ok := <-t.inputQueue:
				if !ok {
					return
				}
				if t.client != nil {
					if err := t.client.Write(data); err != nil {
						fyne.Do(func() {
							a.setStatus("终端输入失败")
						})
					}
				}
			}
		}
	}(tab)

	return tab
}

func terminalDimensions(size fyne.Size) (rows, columns int) {
	cell := terminalCellSize()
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
	if tab.dirty && tab.terminal != nil {
		tab.outputMu.Lock()
		chars := tab.output.CharactersSlice()
		styles := tab.output.StylesSlice()
		cursorRow, cursorColumn := tab.output.CursorPosition()
		fullScreen := tab.output.IsAlternateScreen()
		chars, styles, cursorRow, cursorColumn = terminalRenderWindow(chars, styles, cursorRow, cursorColumn, fullScreen)
		tab.outputMu.Unlock()
		updateTerminalGrid(tab.terminal, chars, styles, fullScreen)
		a.updateTabTerminalCursorAt(tab, cursorRow, cursorColumn)
		tab.dirty = false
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
		for {
			select {
			case <-target.inputQueue:
			default:
				goto singleTabDrained
			}
		}
	singleTabDrained:
		target.outputQueueMu.Lock()
		target.outputQueue = nil
		target.outputQueueSpare = nil
		target.outputFlushScheduled = false
		target.outputQueueMu.Unlock()
		target.outputMu.Lock()
		target.output.Reset()
		target.outputMu.Unlock()
		target.terminal.SetText("")
		a.updateTabTerminalCursor(target, "")
		a.sessionKind = ""
		a.setConnectionTitle("未连接")
		if a.statusDot != nil {
			a.statusDot.FillColor = statusIdleColor
			a.statusDot.Refresh()
		}
		a.renderTabBar()
		debug.FreeOSMemory()
		return
	}

	target.inputCloseOnce.Do(func() {
		close(target.inputStop)
	})
	target.outputQueueMu.Lock()
	target.outputQueue = nil
	target.outputQueueSpare = nil
	target.outputFlushScheduled = false
	target.outputQueueMu.Unlock()
	target.outputMu.Lock()
	target.output.Reset()
	target.outputMu.Unlock()
	target.terminal.SetText("")
	target.terminal = nil
	target.terminalViewport = nil
	target.terminalCursor = nil

	copy(a.tabs[idx:], a.tabs[idx+1:])
	a.tabs[len(a.tabs)-1] = nil
	a.tabs = a.tabs[:len(a.tabs)-1]
	if a.activeTabID == tabID {
		newIdx := idx
		if newIdx >= len(a.tabs) {
			newIdx = len(a.tabs) - 1
		}
		a.selectTab(a.tabs[newIdx].id)
	} else {
		a.renderTabBar()
	}
	debug.FreeOSMemory()
}

func (a *application) closeActiveTerminal() {
	if tab := a.activeTab(); tab != nil {
		a.closeTab(tab.id)
	}
}

func (a *application) tabIndex(tabID string) int {
	for index, tab := range a.tabs {
		if tab.id == tabID {
			return index
		}
	}
	return -1
}

func (a *application) closeTabsLeftOf(tabID string) {
	index := a.tabIndex(tabID)
	if index <= 0 {
		return
	}
	ids := make([]string, index)
	for i := range ids {
		ids[i] = a.tabs[i].id
	}
	for i := len(ids) - 1; i >= 0; i-- {
		a.closeTab(ids[i])
	}
}

func (a *application) closeTabsRightOf(tabID string) {
	index := a.tabIndex(tabID)
	if index < 0 || index >= len(a.tabs)-1 {
		return
	}
	ids := make([]string, 0, len(a.tabs)-index-1)
	for i := index + 1; i < len(a.tabs); i++ {
		ids = append(ids, a.tabs[i].id)
	}
	for i := len(ids) - 1; i >= 0; i-- {
		a.closeTab(ids[i])
	}
}

func (a *application) showTabContextMenu(tabID string, event *fyne.PointEvent) {
	if event == nil || a.window == nil {
		return
	}
	index := a.tabIndex(tabID)
	if index < 0 {
		return
	}
	closeCurrent := fyne.NewMenuItem("关闭当前", func() { a.closeTab(tabID) })
	closeLeft := fyne.NewMenuItem("关闭左侧", func() { a.closeTabsLeftOf(tabID) })
	closeRight := fyne.NewMenuItem("关闭右侧", func() { a.closeTabsRightOf(tabID) })
	closeLeft.Disabled = index == 0
	closeRight.Disabled = index == len(a.tabs)-1
	menu := fyne.NewMenu("", closeCurrent, fyne.NewMenuItemSeparator(), closeLeft, closeRight)
	widget.ShowPopUpMenuAtPosition(menu, a.window.Canvas(), event.AbsolutePosition)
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
		item.onSecondary = func(event *fyne.PointEvent) {
			a.showTabContextMenu(tab.id, event)
		}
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
			if a.getTab(tab.id) != tab {
				if client != nil {
					_ = client.Close()
				}
				return
			}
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
	a.hideSessionManager()
	a.connectSession(s, false)
}

func (a *application) connectSession(s config.Session, hostApproved bool) {
	if a.connecting {
		return
	}
	tab := a.prepareConnectionTab(s)
	a.connectSessionInTab(tab, s, hostApproved)
}

// Replace the focused terminal in place. A fresh tab object isolates pending
// output and disconnect callbacks from the previous session.
func (a *application) prepareConnectionTab(s config.Session) *terminalTab {
	connName := s.Name
	if connName == "" {
		connName = netLabel(s)
	}

	tab := a.createTab(connName, "ssh", s)
	tab.statusDotColor = statusConnectingColor
	previous := a.activeTab()
	index := len(a.tabs)
	for i, candidate := range a.tabs {
		if candidate == previous {
			index = i
			break
		}
	}
	a.tabs = append(a.tabs, nil)
	copy(a.tabs[index+1:], a.tabs[index:])
	a.tabs[index] = tab
	a.selectTab(tab.id)
	if previous != nil {
		a.closeTab(previous.id)
	}
	return tab
}

func (a *application) reconnectTab(tab *terminalTab) {
	if tab == nil || tab.kind != "ssh" || tab.client != nil || a.connecting {
		return
	}
	a.connectSessionInTab(tab, tab.session, false)
}

func (a *application) connectSessionInTab(tab *terminalTab, s config.Session, hostApproved bool) {
	if tab == nil || a.connecting {
		return
	}
	a.connecting = true
	a.connectBtn.Disable()
	tab.statusDotColor = statusConnectingColor
	a.renderTabBar()

	a.appendTabOutput(tab, "\n--- 正在连接 "+netLabel(s)+" ---\n")
	if hostApproved && a.selected >= 0 && a.selected < len(a.sessions) {
		s.HostKeyFingerprint = a.sessions[a.selected].HostKeyFingerprint
	}
	tab.session = s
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
		options.Password = s.Password
	}
	go func() {
		client, err := sshclient.Connect(context.Background(), options, tabOutputWriter{app: a, tab: tab})
		fyne.Do(func() {
			a.connecting = false
			if a.getTab(tab.id) != tab {
				if client != nil {
					_ = client.Close()
				}
				return
			}
			if err != nil {
				if a.activeTab() == tab {
					a.connectBtn.Enable()
				}
				var unknown *sshclient.UnknownHostKeyError
				if errors.As(err, &unknown) {
					a.confirmHostKey(tab, s, unknown)
					return
				}
				tab.statusDotColor = statusErrorColor
				a.appendTabOutput(tab, "连接失败："+err.Error()+"\n按回车重新连接\n")
				a.renderTabBar()
				a.showError(err)
				return
			}
			tab.client = client
			if err := a.markSessionConnected(s.ID); err != nil {
				a.showError(err)
			}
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

func (a *application) confirmHostKey(tab *terminalTab, s config.Session, unknown *sshclient.UnknownHostKeyError) {
	message := fmt.Sprintf("这是首次连接到 %s。\n\n服务器指纹：\n%s\n\n确认信任并保存此指纹吗？", unknown.Address, unknown.Fingerprint)
	dialog.ShowConfirm("确认服务器身份", message, func(ok bool) {
		if !ok {
			a.setStatus("已取消连接")
			a.closeTab(tab.id)
			return
		}
		if a.getTab(tab.id) != tab {
			return
		}
		s.HostKeyFingerprint = unknown.Fingerprint
		if a.selected >= 0 && a.selected < len(a.sessions) {
			a.sessions[a.selected].HostKeyFingerprint = unknown.Fingerprint
		} else {
			a.sessions = append(a.sessions, s)
			a.selected = len(a.sessions) - 1
			a.rebuildSessionRows()
			a.selectRowForSession(a.selected)
		}
		if err := a.store.Save(a.sessions); err != nil {
			a.showError(err)
			return
		}
		a.ensureFolder(s.Folder)
		if err := a.store.SaveFolders(a.folders); err != nil {
			a.showError(err)
			return
		}
		a.refreshFolderOptions()
		a.connectSessionInTab(tab, s, true)
	}, a.window)
}

func (a *application) waitForTabDisconnect(tab *terminalTab, client terminalSession, kind string) {
	err := client.Wait()
	fyne.Do(func() { a.finishTabDisconnect(tab, client, kind, err) })
}

func (a *application) finishTabDisconnect(tab *terminalTab, client terminalSession, kind string, err error) {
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
		a.window.Canvas().Focus(tab.terminal)
	}
	if kind == "local" {
		a.appendTabOutput(tab, "\n--- 本机终端已退出 ---\n")
	} else {
		if err != nil && !strings.Contains(err.Error(), "closed") && !strings.Contains(err.Error(), "signal: killed") {
			a.appendTabOutput(tab, "\n--- 远程会话结束："+err.Error()+" ---\n按回车重新连接\n")
		} else {
			a.appendTabOutput(tab, "\n--- 连接已断开，按回车重新连接 ---\n")
		}
	}
	a.renderTabBar()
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
	if err := tab.client.Close(); err != nil {
		a.showError(err)
	}
	a.window.Canvas().Focus(tab.terminal)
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
	if tab == nil || len(data) == 0 {
		return
	}
	if tab.kind == "ssh" && tab.client == nil {
		if len(data) == 1 && (data[0] == '\r' || data[0] == '\n') {
			a.reconnectTab(tab)
		}
		return
	}
	buf := make([]byte, len(data))
	copy(buf, data)
	select {
	case tab.inputQueue <- buf:
	default:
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
	tab.outputQueueSpare = nil
	tab.outputFlushScheduled = false
	tab.outputQueueMu.Unlock()
	tab.outputMu.Lock()
	tab.output.Reset()
	tab.outputMu.Unlock()
	tab.terminal.SetText("")
	a.updateTabTerminalCursor(tab, "")
	debug.FreeOSMemory()
}

var (
	defaultTerminalGridStyle = &widget.CustomTextGridStyle{
		TextStyle: fyne.TextStyle{Monospace: true},
		FGColor:   terminalForegroundColor,
		BGColor:   color.Transparent,
	}
	terminalGridStyleCache = make(map[sshclient.TerminalStyle]*widget.CustomTextGridStyle)
	terminalGridStyleMu    sync.Mutex
)

func getTerminalGridStyle(s sshclient.TerminalStyle) *widget.CustomTextGridStyle {
	terminalGridStyleMu.Lock()
	defer terminalGridStyleMu.Unlock()
	if cached := terminalGridStyleCache[s]; cached != nil {
		return cached
	}
	var foreground color.Color = terminalForegroundColor
	var background color.Color = color.Transparent
	if s.ForegroundTrueColor {
		foreground = terminalRGBColor(s.ForegroundRGB)
	} else if s.Foreground > 0 {
		foreground = terminalANSIColor(s.Foreground)
	}
	// Display common directory blues in the user's chosen cyan, including
	// the saturated xterm/RGB blue emitted by remote LS_COLORS configurations.
	if !s.ForegroundTrueColor {
		switch s.Foreground {
		case 5, 13, 22, 28, 34:
			foreground = terminalDirectoryColor
		}
	} else {
		switch s.ForegroundRGB {
		case 0x0000ff, 0x005fff, 0x0060ff, 0x0061ff, 0x0087ff:
			foreground = terminalDirectoryColor
		}
	}
	if s.BackgroundTrueColor {
		background = terminalRGBColor(s.BackgroundRGB)
	} else if s.Background > 0 {
		background = terminalANSIColor(s.Background)
	}
	if s.Reverse {
		if s.Background == 0 && !s.BackgroundTrueColor {
			background = terminalBackgroundColor
		}
		foreground, background = background, foreground
	} else if s.Foreground == 0 && !s.ForegroundTrueColor && (s.Background > 0 || s.BackgroundTrueColor) {
		// Vim can set only the search background, leaving the terminal's light
		// default text on bright yellow. Use dark text on light backgrounds.
		r, g, b, _ := background.RGBA()
		if (299*uint64(r)+587*uint64(g)+114*uint64(b))/1000 >= 160*257 {
			foreground = terminalANSIColor(1)
		}
	}
	style := &widget.CustomTextGridStyle{TextStyle: fyne.TextStyle{Monospace: true, Bold: s.Bold}, FGColor: foreground, BGColor: background}
	// Bound the cache even for output containing many distinct RGB values.
	if len(terminalGridStyleCache) >= 4096 {
		clear(terminalGridStyleCache)
	}
	terminalGridStyleCache[s] = style
	return style
}

// A long line must not keep its large cell array after it becomes short again.
func compactTerminalCells(cells []widget.TextGridCell) []widget.TextGridCell {
	if cap(cells) > 256 && cap(cells) > 4*len(cells) {
		if len(cells) == 0 {
			return nil
		}
		compact := make([]widget.TextGridCell, len(cells), len(cells)+64)
		copy(compact, cells)
		return compact
	}
	// Drop style references in unused cells so evicted RGB styles can be collected.
	clear(cells[len(cells):cap(cells)])
	return cells
}

func updateTerminalGrid(term *interactiveTerminal, chars []rune, styles []sshclient.TerminalStyle, fullScreen bool) {
	if term == nil {
		return
	}
	// The alternate screen has its own origin, independent of shell scrollback.
	// Returning from it should reveal the restored shell prompt.
	followOutput := term.renderFullScreen || term.followingOutput()
	if term.renderFullScreen != fullScreen {
		term.clearSelection()
	}
	selected := term.selectedText()
	// Keep the logical output intact so changing the viewport can reflow it.
	term.renderCharacters = append(term.renderCharacters[:0], chars...)
	term.renderStyles = append(term.renderStyles[:0], styles...)
	term.renderFullScreen = fullScreen
	columns := 0
	if !fullScreen {
		columns = terminalWrapColumns(term.Size())
	}
	chars, styles, term.displayRowStarts = wrapTerminalOutput(term.renderCharacters, term.renderStyles, columns)
	var previousRows []uint64
	var previousOffset fyne.Position
	var rowHeight float32
	if !fullScreen && !followOutput && term.scrollViewport != nil {
		term.previousRowSignatures = term.rowSignatures(term.previousRowSignatures)
		previousRows = term.previousRowSignatures
		previousOffset = term.scrollViewport.Offset
		rowHeight = term.PositionForCursorLocation(1, 0).Y - term.PositionForCursorLocation(0, 0).Y
	}
	term.restoreSelectionStyles()
	defer func() {
		if selected != "" {
			if term.selectedText() == selected {
				term.highlightSelection()
			} else {
				term.clearSelection()
			}
		}
		term.Refresh()
		if fullScreen && term.scrollViewport != nil {
			term.scrollViewport.ScrollToOffset(fyne.Position{})
		}
		term.refreshVisibleRows()
	}()
	if len(chars) == 0 {
		for row := range term.Rows {
			term.Rows[row].Cells = nil
		}
		term.Rows = []widget.TextGridRow{{Cells: nil, Style: defaultTerminalGridStyle}}
		term.Refresh()
		return
	}
	rowCount := 1
	for _, c := range chars {
		if c == '\n' {
			rowCount++
		}
	}
	// Reuse the previous grid storage. Reallocating tens of thousands of cells on
	// every output flush causes large GC spikes and makes a session slower over
	// time even though TerminalBuffer itself is bounded.
	oldRowCount := len(term.Rows)
	if cap(term.Rows) < rowCount {
		rows := make([]widget.TextGridRow, rowCount)
		copy(rows, term.Rows)
		term.Rows = rows
	} else {
		term.Rows = term.Rows[:rowCount]
	}
	for row := rowCount; row < oldRowCount; row++ {
		// Drop cell arrays belonging to rows that disappeared after scrollback
		// trimming or a screen clear, so their memory can be reclaimed.
		term.Rows[:oldRowCount][row].Cells = nil
	}

	row := 0
	cells := term.Rows[row].Cells[:0]

	for index, character := range chars {
		if character == '\n' {
			term.Rows[row] = widget.TextGridRow{Cells: compactTerminalCells(cells), Style: defaultTerminalGridStyle}
			row++
			cells = term.Rows[row].Cells[:0]
			continue
		}

		var style widget.TextGridStyle
		if index < len(styles) && styles[index] != (sshclient.TerminalStyle{}) {
			style = getTerminalGridStyle(styles[index])
		}

		width := runewidth.RuneWidth(character)
		if width < 1 {
			width = 1
		}
		cells = append(cells, widget.TextGridCell{Rune: character, Style: style})
		for offset := 1; offset < width; offset++ {
			cells = append(cells, widget.TextGridCell{Rune: ' ', Style: style})
		}
	}
	term.Rows[row] = widget.TextGridRow{Cells: compactTerminalCells(cells), Style: defaultTerminalGridStyle}

	if len(previousRows) > 0 {
		// The render window drops older rows when history reaches its limit.
		// Compensate for those removed rows to keep the same output in view.
		term.currentRowSignatures = term.rowSignatures(term.currentRowSignatures)
		removed := removedTerminalRows(previousRows, term.currentRowSignatures)
		previousOffset.Y = fyne.Max(0, previousOffset.Y-float32(removed)*rowHeight)
		term.scrollViewport.ScrollToOffset(previousOffset)
	}
	if !fullScreen && followOutput {
		term.Refresh()
		safeScrollToBottom(term)
	} else {
		term.Refresh()
	}
}

// terminalRenderWindow separates scrollback storage from the live TextGrid.
// Fyne recalculates grid layout from every supplied row on each refresh, so
// feeding it the complete history makes continuous output progressively more
// expensive. Keep a useful recent window in the widget while TerminalBuffer
// remains responsible for the larger bounded history.
func terminalRenderWindow(chars []rune, styles []sshclient.TerminalStyle, cursorRow, cursorColumn int, fullScreen bool) ([]rune, []sshclient.TerminalStyle, int, int) {
	if fullScreen || (len(chars) <= maxRenderedCharacters && cursorRow < maxRenderedRows) {
		return chars, styles, cursorRow, cursorColumn
	}

	start := 0
	if len(chars) > maxRenderedCharacters {
		start = len(chars) - maxRenderedCharacters
		// Prefer beginning on a complete line, but never discard the whole
		// window just because a long log record ends with a newline. Retain its
		// tail in that case so continuous output does not flash an empty screen.
		for i := start; i < len(chars); i++ {
			if chars[i] == '\n' {
				if i+1 < len(chars) {
					start = i + 1
				}
				break
			}
		}
	}

	rowsSeen := 0
	rowStart := 0
	for i := len(chars) - 1; i >= 0; i-- {
		if chars[i] != '\n' {
			continue
		}
		rowsSeen++
		if rowsSeen == maxRenderedRows {
			rowStart = i + 1
			break
		}
	}
	if rowStart > start {
		start = rowStart
	}
	if start == 0 {
		return chars, styles, cursorRow, cursorColumn
	}

	removedRows := 0
	for _, character := range chars[:start] {
		if character == '\n' {
			removedRows++
		}
	}
	// Cursor-addressed output outside the recent window must remain intact.
	if cursorRow < removedRows {
		return chars, styles, cursorRow, cursorColumn
	}
	if chars[start-1] != '\n' && cursorRow == removedRows {
		removedColumns := 0
		lineStart := start - 1
		for lineStart >= 0 && chars[lineStart] != '\n' {
			lineStart--
		}
		for _, character := range chars[lineStart+1 : start] {
			width := runewidth.RuneWidth(character)
			if width < 1 {
				width = 1
			}
			removedColumns += width
		}
		cursorColumn -= removedColumns
		if cursorColumn < 0 {
			cursorColumn = 0
		}
	}
	if start < len(styles) {
		styles = styles[start:]
	} else {
		styles = nil
	}
	return chars[start:], styles, cursorRow - removedRows, cursorColumn
}

func styleTerminalGridRunes(term *interactiveTerminal, chars []rune, styles []sshclient.TerminalStyle) {
	updateTerminalGrid(term, chars, styles, false)
}

func styleTerminalGrid(term *interactiveTerminal, text string, styles []sshclient.TerminalStyle) {
	if term == nil {
		return
	}
	updateTerminalGrid(term, []rune(text), styles, false)
}

func (a *application) appendTabOutput(tab *terminalTab, text string) {
	if tab == nil || text == "" {
		return
	}
	a.appendTabOutputBytes(tab, []byte(text))
}

func (a *application) appendTabOutputBytes(tab *terminalTab, data []byte) {
	if tab == nil || tab.terminal == nil || len(data) == 0 {
		return
	}
	tab.outputMu.Lock()
	tab.resizeMu.Lock()
	rows := tab.appliedRows
	tab.resizeMu.Unlock()
	tab.output.SetRows(rows)
	tab.output.Process(data)
	chars := tab.output.CharactersSlice()
	styles := tab.output.StylesSlice()
	cursorRow, cursorColumn := tab.output.CursorPosition()
	fullScreen := tab.output.IsAlternateScreen()
	chars, styles, cursorRow, cursorColumn = terminalRenderWindow(chars, styles, cursorRow, cursorColumn, fullScreen)
	tab.outputMu.Unlock()

	if a.activeTab() != tab {
		tab.dirty = true
		return
	}
	tab.dirty = false

	updateTerminalGrid(tab.terminal, chars, styles, fullScreen)
	a.updateTabTerminalCursorAt(tab, cursorRow, cursorColumn)
}

func (a *application) updateTabTerminalCursor(tab *terminalTab, value string) {
	lines := strings.Split(value, "\n")
	row := len(lines) - 1
	column := runewidth.StringWidth(lines[row])
	a.updateTabTerminalCursorAt(tab, row, column)
}

func (a *application) updateTabTerminalCursorAt(tab *terminalTab, row, column int) {
	if tab == nil || tab.terminalCursor == nil || tab.terminalViewport == nil {
		return
	}
	tab.terminal.cursorRow, tab.terminal.cursorColumn = row, column
	row, column = tab.terminal.displayCursor(row, column)
	textSize := fyne.MeasureText("M", theme.Size(theme.SizeNameText), fyne.TextStyle{Monospace: true})
	position, cellSize, ok := terminalCellPosition(tab.terminal, row, column)
	if !ok {
		position = fyne.NewPos(float32(column)*textSize.Width, float32(row)*textSize.Height)
		cellSize = textSize
	} else if scroll := tab.terminal.scrollViewport; scroll != nil {
		// TextGrid reports viewport coordinates; the caret now lives in content.
		position = position.Add(scroll.Offset)
	}
	x := position.X - cellSize.Width*0.18
	if x < 0 {
		x = 0
	}
	tab.terminalCursor.Resize(fyne.NewSize(cellSize.Width*0.35, cellSize.Height))
	tab.terminalCursor.Move(fyne.NewPos(x, position.Y))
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
	if terminal == nil {
		return
	}
	if scroll := terminal.scrollViewport; scroll != nil && scroll.Content != nil {
		contentSize := scroll.Content.MinSize()
		scroll.Content.Resize(fyne.NewSize(fyne.Max(contentSize.Width, scroll.Size().Width), fyne.Max(contentSize.Height, scroll.Size().Height)))
		offset := scroll.Offset
		offset.Y = fyne.Max(0, contentSize.Height-scroll.Size().Height)
		scroll.ScrollToOffset(offset)
	}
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
	tab.outputQueue = appendBounded(tab.outputQueue, data, maxOutputQueueBytes)
	if tab.outputFlushScheduled {
		tab.outputQueueMu.Unlock()
		return
	}
	tab.outputFlushScheduled = true
	tab.outputQueueMu.Unlock()
	time.AfterFunc(terminalOutputFlushDelay, func() {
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
	if len(tab.outputQueue) == 0 {
		tab.outputFlushScheduled = false
		tab.outputQueueMu.Unlock()
		return
	}
	data := tab.outputQueue
	tab.outputQueue = tab.outputQueueSpare[:0]
	tab.outputQueueSpare = nil
	tab.outputQueueMu.Unlock()

	a.appendTabOutputBytes(tab, data)

	tab.outputQueueMu.Lock()
	// Reuse ordinary batches; discard unusually large bursts after processing.
	if cap(data) <= 64*1024 && tab.terminal != nil {
		tab.outputQueueSpare = data[:0]
	}
	if len(tab.outputQueue) > 0 {
		tab.outputQueueMu.Unlock()
		time.AfterFunc(terminalOutputFlushDelay, func() {
			fyne.Do(func() {
				a.flushTabOutputQueue(tab)
			})
		})
		return
	}
	tab.outputFlushScheduled = false
	tab.outputQueueMu.Unlock()
}

// appendBounded keeps the newest output when a remote command produces data
// faster than the UI can paint it. SSH still sees a successful write, while the
// application has a firm upper bound on queued memory instead of growing until
// the process becomes unresponsive.
func appendBounded(queue, data []byte, limit int) []byte {
	if limit <= 0 {
		return nil
	}
	if len(data) >= limit {
		queue = queue[:0]
		return append(queue, data[len(data)-limit:]...)
	}
	overflow := len(queue) + len(data) - limit
	if overflow > 0 {
		if overflow >= len(queue) {
			queue = queue[:0]
		} else {
			copy(queue, queue[overflow:])
			queue = queue[:len(queue)-overflow]
		}
	}
	return append(queue, data...)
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
	if a.quickCommandsDialog != nil {
		a.quickCommandsDialog.Hide()
		a.quickCommandsDialog = nil
	}

	rows := container.NewVBox()
	if len(a.quickCommands) == 0 {
		empty := widget.NewLabelWithStyle("暂无常用命令", fyne.TextAlignCenter, fyne.TextStyle{})
		rows.Add(container.NewPadded(empty))
	} else {
		for i := range a.quickCommands {
			cmd := a.quickCommands[i]
			nameLabel := widget.NewLabelWithStyle(cmd.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			commandLabel := widget.NewLabel(cmd.Command)
			commandLabel.Truncation = fyne.TextTruncateEllipsis
			info := container.NewVBox(nameLabel, commandLabel)

			editBtn := widget.NewButtonWithIcon("", theme.DocumentCreateIcon(), func() {
				a.hideQuickCommandsDialog()
				a.showEditQuickCommandDialog(cmd)
			})
			editBtn.Importance = widget.LowImportance
			deleteBtn := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
				a.hideQuickCommandsDialog()
				a.deleteQuickCommand(cmd.ID)
			})
			deleteBtn.Importance = widget.DangerImportance

			actions := container.NewHBox(
				container.NewGridWrap(fyne.NewSize(38, 38), editBtn),
				container.NewGridWrap(fyne.NewSize(38, 38), deleteBtn),
			)
			row := container.NewPadded(container.NewBorder(nil, nil, nil, container.NewCenter(actions), info))
			rows.Add(row)
			if i < len(a.quickCommands)-1 {
				rows.Add(widget.NewSeparator())
			}
		}
	}

	addBtn := widget.NewButtonWithIcon("添加常用命令", theme.ContentAddIcon(), func() {
		a.hideQuickCommandsDialog()
		a.showAddQuickCommandDialog()
	})
	addBtn.Importance = widget.HighImportance
	closeBtn := widget.NewButtonWithIcon("", theme.CancelIcon(), a.hideQuickCommandsDialog)
	closeBtn.Importance = widget.LowImportance
	title := widget.NewLabelWithStyle("常用命令管理", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	header := container.NewBorder(nil, nil, title, closeBtn)
	footer := container.NewVBox(widget.NewSeparator(), addBtn)
	list := container.NewVScroll(rows)
	panel := widget.NewCard("", "", container.NewBorder(header, footer, nil, nil, list))
	content := container.NewPadded(panel)

	a.quickCommandsDialog = widget.NewModalPopUp(content, a.window.Canvas())
	a.quickCommandsDialog.Resize(fyne.NewSize(520, 440))
	a.quickCommandsDialog.Show()
}

func (a *application) hideQuickCommandsDialog() {
	if a.quickCommandsDialog == nil {
		return
	}
	a.quickCommandsDialog.Hide()
	a.quickCommandsDialog = nil
}
