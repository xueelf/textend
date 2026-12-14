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
		Content: ui.View(func() {
			a.View()
			if runtime.GOOS == "darwin" {
				a.watchDockTabs()
			}
		}),
	})
	a.updateTitle()
	a.window.OnClose(func(e *mygo.CloseEvent) {
		a.onWindowClose(e, runtime.GOOS != "darwin")
	})
	a.window.OnClosed(a.onWindowClosed)
	a.window.OnFocus(a.checkActiveFile)
	a.checkActiveFile()
}

// focusWindow 在重复启动或点击 Dock 时聚焦原窗口。仅在窗口已关闭时重建。
func (a *App) focusWindow() {
	if a.window == nil {
		a.createWindow()
	} else {
		a.window.Restore()
	}
	a.window.Focus()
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
