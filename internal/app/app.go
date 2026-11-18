// Package app 是 textend 的应用控制器与原生 UI 宿主。
package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xueelf/textend/internal/document"
)

// defaultTabSize 是编辑器的缩进列数，与状态栏的 Spaces 显示一致。
const defaultTabSize = 2

// App 持有窗口所需的服务、主题和界面状态。
type App struct {
	documents *document.Service
	window    *mygo.Window
	dialogs   dialogs

	documentRevision *ui.Signal[uint64]
	focusRevision    *ui.Signal[uint64]
}

// New 构造应用服务并完成初始配置。窗口由 Run 创建。
func New() *App {
	a := &App{
		dialogs:          nativeDialogs{},
		documentRevision: ui.NewSignal(uint64(0)),
		focusRevision:    ui.NewSignal(uint64(1)),
	}

	a.documents = document.New(a.newEditor)
	a.documents.OnDidChange(func() {
		a.updateTitle()
		a.invalidateWindow()
		a.updateSaveMenu()
	})
	return a
}

// Run 创建窗口并运行应用。
func (a *App) Run() error {
	mygo.App.WhenReady(func() {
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
	state.LineNumbers = editor.LineNumbersOn
	return state
}

// prepareStartup 在没有标签时打开一个空白文档。
func (a *App) prepareStartup() {
	if a.documents.Count() == 0 {
		_, _ = a.documents.New()
	}
}

// invalidateWindow 通知界面读取最新的文档和设置。
func (a *App) invalidateWindow() {
	a.documentRevision.Update(func(revision uint64) uint64 { return revision + 1 })
}
