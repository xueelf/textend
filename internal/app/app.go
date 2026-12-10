// Package app 是 textend 的应用控制器与原生 UI 宿主。
package app

import (
	"os"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/document"
	"github.com/xueelf/textend/internal/settings"
	"github.com/xueelf/textend/internal/theme"
)

// defaultTabSize 是编辑器的缩进列数，与状态栏的 Spaces 显示一致。
const defaultTabSize = 2

// App 持有窗口所需的服务、主题和界面状态。
type App struct {
	documents *document.Service
	settings  *settings.Service
	theme     theme.Variant
	window    *mygo.Window
	dialogs   dialogs

	documentRevision *ui.Signal[uint64]
	focusRevision    *ui.Signal[uint64]

	watchMu          sync.Mutex
	watchers         map[*document.Document]watchEntry
	directoryWatches map[string]*directoryWatch
	watchFile        watchFunc
	readFile         func(string) ([]byte, error)

	windowHasFocus   func() bool
	isFileDialogOpen bool
}

// New 构造应用服务并完成初始配置。窗口由 Run 创建。
func New() *App {
	a := &App{
		dialogs:          nativeDialogs{},
		theme:            theme.ByID(theme.DefaultID),
		documentRevision: ui.NewSignal(uint64(0)),
		focusRevision:    ui.NewSignal(uint64(1)),
		watchers:         make(map[*document.Document]watchEntry),
		directoryWatches: make(map[string]*directoryWatch),
		readFile:         os.ReadFile,
		settings:         settings.New(theme.DefaultID, theme.IDs()),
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
	mygo.App.WhenReady(func() {
		if dataDir, err := mygo.App.Path(mygo.PathUserData); err == nil {
			a.loadSettings(dataDir)
		}
		a.prepareStartup()
		a.createWindow()
	})
	return mygo.App.Run()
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

// prepareStartup 在没有标签时打开一个空白文档。
func (a *App) prepareStartup() {
	if a.documents.Count() == 0 {
		_, _ = a.documents.New()
	}
}
