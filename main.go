package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// app 保存窗口中编辑器的状态。
type app struct {
	editor editor.State
}

// newApp 创建带有空白文档的编辑器。
func newApp() *app {
	return &app{
		editor: editor.State{
			Buffer:      editor.NewBuffer(""),
			LineNumbers: editor.LineNumbersOn,
			NoFolding:   true,
			Label:       "Textend editor",
		},
	}
}

// view 让编辑器占满窗口并在启动时获得焦点。
func (a *app) view() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		editor.View(&a.editor).Style(style.Grow(1), style.Width(style.Fill)).AutoFocus()
	})
}

// main 启动应用，启动失败时记录错误并退出。
func main() {
	a := newApp()
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "Textend",
			Width:     1000,
			Height:    700,
			MinWidth:  600,
			MinHeight: 400,
			StateKey:  "main",
			Content:   ui.View(a.view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
