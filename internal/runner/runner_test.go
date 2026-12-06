package runner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
)

// deadSink 模拟睡眠唤醒后句柄已失效的设备：每次写都失败。
type deadSink struct{}

func (deadSink) ID() string { return "dead" }
func (deadSink) Caps() device.Caps {
	return device.Caps{Width: 6, Height: 6, Color: device.ColorRGB, MaxFPS: 200}
}
func (deadSink) Open(context.Context) error { return nil }
func (deadSink) Show(context.Context, device.Frame) error {
	return errors.New("Device is disconnected")
}
func (deadSink) Verify(context.Context) error      { return errors.New("Device is disconnected") }
func (deadSink) Close(context.Context, bool) error { return nil }

// 句柄失效时渲染循环必须自己退出，外层才会重新打开设备；以前它会永远原地计数。
func TestRunGivesUpOnDeadDevice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := New(core.NewAggregator(), deadSink{}, Options{}).Run(ctx)
	if !errors.Is(err, ErrDeviceLost) {
		t.Fatalf("期望 ErrDeviceLost，得到 %v", err)
	}
}
