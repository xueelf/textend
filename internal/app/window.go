package app

import (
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
	a.window.OnFocus(a.checkActiveFile)
	a.checkActiveFile()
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
