// Command tally 是桌面版：在和 tallyd 同一个核心外面套一个窗口和托盘。
//
// 窗口里显示的就是本地 HTTP 入口上的那套界面（嵌在二进制里），不走 Wails 的绑定。
// 这样浏览器、桌面窗口看到的是同一份界面，Wails 哪天出问题，退回
// 「托盘 + 浏览器」只是换个壳。
package main

import (
	_ "embed"
	"fmt"
	"log"
	"net/http"
	neturl "net/url"
	"os"
	"runtime"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/icons"

	"github.com/ZluxYao/tally/frontend"
	"github.com/ZluxYao/tally/internal/app"
	"github.com/ZluxYao/tally/internal/config"
)

// version 发版时由 -ldflags "-X main.version=x.y.z" 注入。
var version = "dev"

//go:embed icon.png
var icon []byte

func main() {
	var window application.Window

	// 先建 Wails 应用再起后端：单实例检查发生在 New 里，第二个实例会在这里直接退出，
	// 不会走到抢端口那一步去报一个吓人的「端口被占」。
	wails := application.New(application.Options{
		Name:        "tally",
		Description: "把软件的状态画到键盘屏幕上",
		Icon:        icon,
		Assets:      application.AlphaAssets,
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.zluxyao.tally",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if window != nil {
					show(window)
				}
			},
		},
		// 关窗口只是收进托盘：这个程序的本职是在后台管键盘，窗口只是偶尔打开调一下
		Windows: application.WindowsOptions{DisableQuitOnLastWindowClosed: true},
		Mac:     application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
		Linux:   application.LinuxOptions{DisableQuitOnLastWindowClosed: true},
	})

	url, stop, err := backend()
	if err != nil {
		log.Printf("tally 启动失败: %v", err)
		os.Exit(1)
	}
	// 退出时必须等键盘还原完，否则屏幕会停在「等外部帧」的模式上，是一块黑屏
	wails.OnShutdown(stop)

	// 只在打开桌面版时安装，tallyd 用于 CI 时不应改开发者的 Codex 配置。
	cfg, setupErr := config.Load()
	if setupErr == nil {
		var present bool
		present, setupErr = cfg.InstallCodexHooks()
		if present && setupErr == nil {
			url += "#codex=ready"
		}
	}
	if setupErr != nil {
		url += "#codexError=" + neturl.QueryEscape(setupErr.Error())
	}

	window = wails.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "tally",
		Width:            1080,
		Height:           780,
		MinWidth:         420,
		MinHeight:        560,
		URL:              url,
		BackgroundColour: application.NewRGB(0xe4, 0xe7, 0xeb),
	})
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		e.Cancel()
	})

	tray := wails.SystemTray.New()
	if runtime.GOOS == "darwin" {
		// macOS 菜单栏要用模板图标才会跟着深浅色变，彩色图标在那儿很突兀
		tray.SetTemplateIcon(icons.SystrayMacTemplate)
	} else {
		tray.SetIcon(icon)
	}
	tray.SetTooltip("tally")
	tray.OnClick(func() { show(window) })

	menu := wails.NewMenu()
	menu.Add("打开 tally").OnClick(func(*application.Context) { show(window) })
	menu.AddSeparator()
	menu.Add("退出").OnClick(func(*application.Context) { wails.Quit() })
	tray.SetMenu(menu)

	if err := wails.Run(); err != nil {
		log.Printf("tally 异常退出: %v", err)
		os.Exit(1)
	}
}

// backend 起后端，返回界面地址和停止函数。
//
// 端口被占时不直接报错：占着它的多半是一个正在跑的 tallyd。那就只当窗口用，
// 界面连到那个 tallyd 上——首页是它发的，token 也是它写进去的，所以直接能用。
func backend() (url string, stop func(), err error) {
	a, startErr := app.StartDesktop(version, frontend.Dist())
	if startErr == nil {
		return a.URL(), a.Stop, nil
	}

	cfg, err := config.Load()
	if err != nil {
		return "", nil, startErr
	}
	url = fmt.Sprintf("http://127.0.0.1:%d/", cfg.Port)
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(url + "v1/health")
	if err != nil {
		return "", nil, startErr
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// 端口上是别的程序，不是 tally
		return "", nil, startErr
	}
	log.Printf("已有一个 tally 在运行，窗口直接连到它: %s", url)
	return url, func() {}, nil
}

func show(w application.Window) {
	w.Restore()
	w.Show()
	w.Focus()
}
