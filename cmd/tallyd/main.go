// Command tallyd 是 tally 的无窗口版本：开本地 HTTP 入口收事件，把状态画到键盘上。
//
// 界面照样有，用浏览器打开启动时打印的地址即可。调试设备、跑在没有图形界面的
// 机器上，都靠它；桌面版（cmd/tally）只是在同一个核心外面套了窗口和托盘。
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/ZluxYao/tally/frontend"
	"github.com/ZluxYao/tally/internal/app"
)

// version 发版时由 -ldflags "-X main.version=x.y.z" 注入。
var version = "dev"

func main() {
	a, err := app.Start(version, frontend.Dist())
	if err != nil {
		log.Printf("tallyd 启动失败: %v", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	code := 0
	select {
	case <-ctx.Done():
	case err := <-a.Failed():
		log.Printf("%v", err)
		code = 1
	}
	a.Stop()
	os.Exit(code)
}
