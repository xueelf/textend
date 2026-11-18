package main

import (
	"log"

	"github.com/xueelf/textend/internal/app"
)

// main 启动应用，启动失败时记录错误并退出。
func main() {
	if err := app.New().Run(); err != nil {
		log.Fatal(err)
	}
}
