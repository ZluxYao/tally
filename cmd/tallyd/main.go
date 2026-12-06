// Command tallyd 是 tally 的无界面守护进程：开本地 HTTP 入口收事件，把状态画到键盘上。
//
// 桌面版（Wails）以后会复用同一套 internal 包，这个命令一直保留：
// 调试设备、跑在没有图形界面的机器上，都要靠它。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/ZluxYao/tally/internal/api"
	"github.com/ZluxYao/tally/internal/config"
	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device/drivers/atk"
	"github.com/ZluxYao/tally/internal/runner"
)

// version 发版时由 -ldflags "-X main.version=x.y.z" 注入。
var version = "dev"

// retryEvery 是没找到键盘时重新扫描的间隔。
//
// 守护进程不能因为「键盘还没插」就退出：开机自启时 USB 枚举经常比我们慢，
// 2.4G 接收器更是要等键盘醒过来才报到。HTTP 入口先起来，hook 打过来的事件
// 照收不误，键盘一出现就接上。
const retryEvery = 3 * time.Second

func main() {
	if err := run(); err != nil {
		log.Printf("tallyd 退出: %v", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// 先抢端口。端口就是单实例锁，抢不到说明已经有一个在跑，
	// 这时候连设备都不能碰——两个进程同时往一块屏上推帧会互相把对方的配置改掉
	ln, err := config.Acquire(cfg.Port)
	if err != nil {
		return err
	}

	vault, err := config.OpenVault()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	agg := core.NewAggregator()
	dev := &deviceSlot{}

	srv := api.New(api.Options{
		Aggregator: agg,
		Token:      cfg.Token,
		Version:    version,
		Device:     dev,
	})
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	log.Printf("tallyd %s 已启动，入口 http://%s", version, ln.Addr())

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		drive(ctx, agg, vault, cfg, dev)
	}()

	select {
	case <-ctx.Done():
	case err := <-serveErr:
		// HTTP 入口挂了就没有事件来源了，接着跑只会让人以为一切正常
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			stop()
			wg.Wait()
			return fmt.Errorf("HTTP 入口异常退出: %w", err)
		}
	}

	stop()
	shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
	// 必须等设备那边还原完再退出，否则键盘会停在「等外部帧」的模式上，就是一块黑屏
	wg.Wait()
	log.Printf("tallyd 已退出")
	return nil
}

// drive 找键盘、接管、跑渲染循环；键盘掉了就回头重新找，直到 ctx 取消。
func drive(ctx context.Context, agg *core.Aggregator, vault *config.Vault, cfg config.Config, dev *deviceSlot) {
	for ctx.Err() == nil {
		kb, err := atk.OpenFirst(ctx, vault, cfg.Brightness)
		if err != nil {
			dev.setWaiting(err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(retryEvery):
			}
			continue
		}

		log.Printf("已接管键盘 %s", kb.ID())
		r := runner.New(agg, kb, runner.Options{})
		dev.set(r)
		_ = r.Run(ctx)

		// 还原用新的 context：走到这里多半是 ctx 已经取消了，
		// 拿它去发还原命令会立刻失败，键盘就停在黑屏上
		closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := kb.Close(closeCtx, cfg.Restore); err != nil {
			log.Printf("释放键盘时出错: %v", err)
		}
		cancel()
		dev.setWaiting(errors.New("键盘已释放"))
	}
}

// deviceSlot 把「当前接管着的设备」包成一个总是可用的诊断来源。
//
// api.Server 在启动时就要拿到诊断来源，而键盘可能几秒后才出现、中途还会拔掉重插。
// 直接把 *runner.Runner 交给 api 的话，「还没找到键盘」这个最常见的状态就报不出来了。
type deviceSlot struct {
	mu      sync.Mutex
	r       *runner.Runner
	waiting error
}

func (d *deviceSlot) set(r *runner.Runner) {
	d.mu.Lock()
	d.r, d.waiting = r, nil
	d.mu.Unlock()
}

func (d *deviceSlot) setWaiting(err error) {
	d.mu.Lock()
	d.r, d.waiting = nil, err
	d.mu.Unlock()
}

// Diag 实现 api.Diagnosable。
func (d *deviceSlot) Diag() map[string]any {
	d.mu.Lock()
	r, waiting := d.r, d.waiting
	d.mu.Unlock()

	if r != nil {
		return r.Diag()
	}
	out := map[string]any{"connected": false}
	if waiting != nil {
		out["reason"] = waiting.Error()
	}
	return out
}
