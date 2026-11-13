package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// main 启动应用，启动失败时记录错误并退出。
func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "Textend",
			Width:     1000,
			Height:    700,
			MinWidth:  600,
			MinHeight: 400,
			StateKey:  "main",
			Content:   ui.View(func(c *ui.Context) { ui.Column(c).Fill() }),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
