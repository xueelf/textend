// Package app 是 textend 的应用控制器与原生 UI 宿主。
package app

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/document"
	"github.com/xueelf/textend/internal/session"
	"github.com/xueelf/textend/internal/settings"
	"github.com/xueelf/textend/internal/theme"
)

// defaultTabSize 是编辑器的缩进列数，与状态栏的 Spaces 显示一致。
const defaultTabSize = 2

// overlayKind 表示当前打开的窗口级浮层。
type overlayKind uint8

const (
	overlayNone overlayKind = iota
	overlayPalette
	overlayEOL
	overlayEncoding
)

// App 持有窗口所需的服务、主题和界面状态。
type App struct {
	documents *document.Service
	settings  *settings.Service
	theme     theme.Variant
	window    *mygo.Window
	dialogs   dialogs

	sessionStore     *session.Store
	isSessionHandled bool
	isQuitting       bool

	isCheckingUpdates bool
	updateWindow      *mygo.Window

	documentRevision *ui.Signal[uint64]
	overlaySignal    *ui.Signal[overlayKind]

	watchers          map[*document.Document]*watchEntry
	directoryWatches  map[string]*directoryWatch
	watchFile         watchFunc
	readFile          func(string) ([]byte, error)
	addRecentDocument func(string) error

	windowHasFocus   func() bool
	isFileDialogOpen bool
}

// New 构造应用服务并完成初始配置。窗口由 Run 创建。
func New() *App {
	a := &App{
		dialogs:           nativeDialogs{},
		addRecentDocument: mygo.App.AddRecentDocument,
		theme:             theme.ByID(theme.DefaultID),
		documentRevision:  ui.NewSignal(uint64(0)),
		overlaySignal:     ui.NewSignal(overlayNone),
		watchers:          make(map[*document.Document]*watchEntry),
		directoryWatches:  make(map[string]*directoryWatch),
		readFile:          os.ReadFile,
		settings:          settings.New(theme.DefaultID, theme.IDs()),
	}
	a.windowHasFocus = func() bool { return a.window != nil && a.window.IsFocused() }

	a.documents = document.New(a.newEditor)
	a.documents.OnDidChange(func() {
		a.updateTitle()
		a.invalidateWindow()
		a.updateSaveMenu()
		a.checkActiveFile()
	})
	a.settings.OnDidChange(a.onSettingChanged)
	return a
}

// Run 创建窗口并运行应用。
func (a *App) Run() error {
	// 先取得单实例锁，避免两个进程同时恢复和覆盖同一份会话。
	// MyGo 无法创建私有目录或打开锁文件时仍会启动。等上游公开失败状态后再区分处理。
	// https://github.com/egoist/mygo/blob/beea32641a893b65b0b4091575ce8a3039fbfae2/single_instance.go#L103-L134
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	if runtime.GOOS == "darwin" {
		// 关闭最后一个窗口后保留进程，便于从 Dock 重新打开。
		mygo.App.OnWindowAllClosed(func() {})
		// Finder 可能在启动完成前送达文件，等会话恢复后再打开。
		mygo.App.OnOpenFile(func(path string) {
			mygo.App.WhenReady(func() {
				a.focusWindow()
				a.openFiles("", path)
			})
		})
	}
	// 先在 OnReady 中建好窗口，再接收启动期间通过 WhenReady 排队的文件。
	mygo.App.OnReady(a.onReady)
	return mygo.App.Run()
}

// onReady 恢复设置和会话，再处理启动时传入的文件。
func (a *App) onReady() {
	dataDir, settingsErr := mygo.App.Path(mygo.PathUserData)
	if settingsErr != nil {
		settingsErr = fmt.Errorf("settings: locate settings.json: %w", settingsErr)
	} else {
		a.settings.SetPath(filepath.Join(dataDir, "settings.json"))
		settingsErr = a.settings.Load()
	}
	if settingsErr != nil && !a.restoreStartupSettings(settingsErr) {
		mygo.App.Quit()
		return
	}

	mygo.App.OnBeforeQuit(a.onBeforeQuit)
	mygo.App.OnQuitCanceled(func() {
		a.isSessionHandled = false
		a.isQuitting = false
	})
	a.sessionStore = session.NewStore(filepath.Join(dataDir, "session"))
	restored, restoreErr := a.restoreSession()
	if restoreErr != nil {
		log.Printf("textend: %v", restoreErr)
		a.resetDocuments()
	}
	if !restored {
		a.prepareStartup()
	}
	a.createWindow()
	if restoreErr != nil {
		_ = a.showError(a.window, "Could not Restore Session",
			fmt.Errorf("%w\n\nThe previous session was kept. Save any new changes before quitting.", restoreErr))
	}
	if runtime.GOOS == "darwin" {
		mygo.App.OnSecondInstance(func([]string, string) { a.focusWindow() })
		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows || a.window == nil {
				a.focusWindow()
			}
		})
		return
	}
	a.listenForFileOpens()
}

// listenForFileOpens 在 Windows 和 Linux 上区分最近文件菜单和启动参数。
// MyGo 会把启动参数中已关联的文件再发给 OnOpenFile。按原参数顺序只打开一次，
// 避免混合打开 .txt 和无扩展名文件时改变活动标签。
func (a *App) listenForFileOpens() {
	isOpeningArgs := false
	openArgs := func(args []string, workingDir string) {
		if len(args) == 0 {
			return
		}
		isOpeningArgs = true
		mygo.App.WhenReady(func() {
			isOpeningArgs = false
			a.openFiles(workingDir, args...)
		})
	}
	mygo.App.OnOpenFile(func(path string) {
		if !isOpeningArgs {
			a.openFiles("", path)
		}
	})
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		a.focusWindow()
		openArgs(args, workingDir)
	})
	// 首次启动的文件事件在 OnReady 返回后入队。
	mygo.App.WhenReady(func() { openArgs(os.Args[1:], "") })
}

// newEditor 创建编辑器状态，文档服务负责关联缓冲区。
func (a *App) newEditor() *editor.State {
	state := &editor.State{
		NoIndentGuides: true,
		NoFolding:      true,
		// 光标可以贴边，末尾回车时不额外留白。是否允许继续滚动由设置决定。
		ScrollMargin: -1,
		TabSize:      defaultTabSize,
		Label:        "Textend editor",
	}
	a.configureEditor(state, a.settings.Current().Editor)
	return state
}

// resetDocuments 结束现有文件监听，再清空标签。
func (a *App) resetDocuments() {
	a.unwatchAllDocuments()
	a.documents.Reset()
}

// prepareStartup 在没有标签时打开一个空白文档。
func (a *App) prepareStartup() {
	if a.documents.Count() == 0 {
		_, _ = a.documents.New()
	}
}
