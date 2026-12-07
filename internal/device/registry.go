package device

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Opener 找到并接管这个驱动认得的第一台可用设备。
//
// 「找」和「开」放在一个函数里：有的设备同时暴露好几个看着一样的接口
// （ATK 的有线口和 2.4G 接收器），只有握手一下才知道哪个真的收命令，
// 分成两步的话发现阶段就得先把设备打开一遍。
// 没找到设备时返回错误，错误信息要能直接给用户看。
type Opener func(ctx context.Context, vault Vault, brightness uint8, accept USBFilter) (Sink, error)

// USBFilter 决定这次允许打开哪些设备。先过滤再握手，切键盘时才能保留当前输出。
type USBFilter func(vid, pid uint16) bool

// Driver 是注册表里的一个驱动。
type Driver struct {
	// Name 和键盘文件里的 driver 字段对得上，例如 "atk"。
	Name string
	Open Opener
}

// Registry 是驱动注册表。
//
// 它不 import 任何驱动（驱动 import device，反过来就成环了），
// 由 internal/app 在启动时把驱动注册进来。这样加一种设备不用改启动逻辑里的打开流程。
type Registry struct {
	mu      sync.Mutex
	drivers []Driver
}

// Register 注册一个驱动。同名的后注册的覆盖先注册的，顺序保持第一次注册时的位置。
func (r *Registry) Register(name string, open Opener) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, d := range r.drivers {
		if d.Name == name {
			r.drivers[i].Open = open
			return
		}
	}
	r.drivers = append(r.drivers, Driver{Name: name, Open: open})
}

// Drivers 返回已注册的驱动，按注册顺序。
func (r *Registry) Drivers() []Driver {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Driver(nil), r.drivers...)
}

// OpenFirst 按注册顺序逐个驱动试，返回第一台接管成功的设备和它的驱动名。
// 全都失败时把每个驱动的原因合在一起返回。
func (r *Registry) OpenFirst(ctx context.Context, vault Vault, brightness uint8, accept USBFilter) (Sink, string, error) {
	drivers := r.Drivers()
	if len(drivers) == 0 {
		return nil, "", errors.New("没有注册任何设备驱动")
	}
	var errs []error
	for _, d := range drivers {
		s, err := d.Open(ctx, vault, brightness, accept)
		if err == nil {
			return s, d.Name, nil
		}
		// 只有一个驱动时不加前缀：用户看到的就是驱动自己那句话
		if len(drivers) == 1 {
			return nil, "", err
		}
		errs = append(errs, fmt.Errorf("%s: %w", d.Name, err))
	}
	return nil, "", errors.Join(errs...)
}

// Dimmable 是能调亮度的设备，可选实现。
type Dimmable interface {
	// SetBrightness 改亮度并立刻写进设备，取值 1..100。
	SetBrightness(b uint8) error
}

// Releaser 是能把某个面交还给设备自己的设备，可选实现。
//
// 逐键背光是典型：键盘本来就有自己的灯效，没东西要显示时应该让它回来，
// 而不是推一帧全黑把用户的背光关掉。没实现的设备，空闲时照常收到全黑帧。
type Releaser interface {
	// Release 停止接管这个面，之后再 Show 就是重新接管。可以重复调用。
	Release(ctx context.Context, surfaceID string) error
}

// USBDevice 是能报出 USB VID / PID 的设备，可选实现。
// 键盘文件按它自动匹配，没实现的设备只能靠用户手选键盘文件。
type USBDevice interface {
	USBID() (vid, pid uint16)
}
