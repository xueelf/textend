package app

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// createWindow 创建窗口并挂上关闭监听；红叉后 Dock 重开也走这里。
func (a *App) createWindow() {
	mygo.Theme.SetSource(a.theme.Appearance)
	mygo.App.SetMenu(a.menu())
	a.window = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Textend",
		Width:     1000,
		Height:    700,
		MinWidth:  600,
		MinHeight: 400,
		StateKey:  "main",
		Content:   ui.View(a.View),
	})
	a.updateTitle()
	a.window.OnClose(func(e *mygo.CloseEvent) {
		a.onWindowClose(e, runtime.GOOS != "darwin")
	})
	a.window.OnClosed(a.onWindowClosed)
	a.window.OnFocus(a.checkActiveFile)
	a.checkActiveFile()
}

// onActivate 在 macOS 点击 Dock 且没有可见窗口时重建窗口；窗口只是
// 最小化时恢复它，不创建第二个。
func (a *App) onActivate(hasVisibleWindows bool) {
	if a.window == nil {
		a.createWindow()
		return
	}
	if !hasVisibleWindows {
		if a.window.IsMinimized() {
			a.window.Restore()
		}
		a.window.Show()
	}
}

// onWindowClosed 清除已关闭的窗口。继续运行时准备从 Dock 重开。
func (a *App) onWindowClosed() {
	a.window = nil
	if a.isQuitting {
		return
	}
	a.closeOverlay()
	a.isSessionHandled = false
	if a.canHotExitOnWindowClose() && a.documents.Count() > 0 {
		return
	}
	a.resetDocuments()
	a.prepareStartup()
}

// updateTitle 将窗口标题更新为当前活动文件的完整路径；无路径 Untitled
// 文档显示 Textend。
func (a *App) updateTitle() {
	if a.window == nil {
		return
	}
	title := "Textend"
	if doc := a.documents.Active(); doc != nil && doc.Path != "" {
		title = doc.Path
	}
	a.window.SetTitle(title)
}
