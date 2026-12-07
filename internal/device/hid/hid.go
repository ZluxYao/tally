// Package hid 是 HID 访问层，整个项目**唯一**允许出现 cgo 的地方。
//
// 它故意很薄：只做枚举、打开、读、写。报文内容全部留给各个 driver——
// 不同厂商的命令集毫无共性，强行封装只会得到一个谁都不合适的抽象。
//
// ⚠️ 报文要自带 report id。hidapi 把 Write 的第一个字节当 report id，
// 所以一条 32 字节的 QMK raw HID 报文实际要写 33 字节、首字节为 0。
// 长度算错时 Windows 直接返回参数错误、包根本没发出去，看着像设备不理你。
package hid

import (
	"errors"
	"fmt"
	"sync"
	"time"

	gohid "github.com/sstallion/go-hid"
)

// ErrTimeout 表示等设备应答超时。
var ErrTimeout = errors.New("等设备应答超时")

// Info 描述一个 HID 接口。
type Info struct {
	// Path 是操作系统给的设备路径。Windows 和 macOS 格式完全不同，
	// 而且重新插拔会变，所以**不要持久化它**，每次重新枚举。
	Path         string
	VendorID     uint16
	ProductID    uint16
	UsagePage    uint16
	Usage        uint16
	Product      string
	Manufacturer string
	Serial       string
	// Bus 是设备挂在哪种总线上："usb"、"bluetooth"、"i2c"、"spi"，认不出来是空串。
	// 系统里的虚拟 HID 设备（远程桌面、驱动自己造的键盘）认不出总线，调用方靠它把它们筛掉。
	Bus string
}

var initOnce struct {
	once sync.Once
	err  error
}

var enumMu sync.Mutex

func ensureInit() error {
	initOnce.once.Do(func() { initOnce.err = gohid.Init() })
	return initOnce.err
}

// Enumerate 列出所有 HID 接口。
//
// 按 usage page / usage 过滤是调用方的事，但**千万别按接口序号猜**：
// 一把键盘会暴露多个接口，系统键盘那个（usage page 0x01）用户态不许读写，
// 报错是「拒绝访问」或「参数不正确」，和「设备被别的程序占着」长得一模一样。
func Enumerate() ([]Info, error) {
	if err := ensureInit(); err != nil {
		return nil, fmt.Errorf("初始化 hidapi 失败: %w", err)
	}
	// 找设备的循环和界面的键盘列表会同时来枚举，hidapi 没保证枚举可以并发
	enumMu.Lock()
	defer enumMu.Unlock()

	var out []Info
	// 0, 0 表示不按 VID/PID 过滤，列出全部
	err := gohid.Enumerate(0, 0, func(i *gohid.DeviceInfo) error {
		out = append(out, Info{
			Path:         i.Path,
			VendorID:     i.VendorID,
			ProductID:    i.ProductID,
			UsagePage:    i.UsagePage,
			Usage:        i.Usage,
			Product:      i.ProductStr,
			Manufacturer: i.MfrStr,
			Serial:       i.SerialNbr,
			Bus:          busName(i.BusType),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("枚举 HID 设备失败: %w", err)
	}
	return out, nil
}

func busName(b gohid.BusType) string {
	switch b {
	case gohid.BusUSB:
		return "usb"
	case gohid.BusBluetooth:
		return "bluetooth"
	case gohid.BusI2C:
		return "i2c"
	case gohid.BusSPI:
		return "spi"
	}
	return ""
}

// Device 是一个打开的 HID 接口。
//
// **不是并发安全的。** 一条命令往往是「发请求 + 等应答」两步，
// 只给 Write 和 Read 各加一把锁并不能让这两步成为一个整体，
// 所以串行化由调用方按「一次完整交互」为粒度负责。
type Device struct {
	d *gohid.Device
}

// Open 按路径打开一个 HID 接口。
func Open(path string) (*Device, error) {
	if err := ensureInit(); err != nil {
		return nil, fmt.Errorf("初始化 hidapi 失败: %w", err)
	}
	d, err := gohid.OpenPath(path)
	if err != nil {
		return nil, fmt.Errorf("打开 HID 接口失败: %w", err)
	}
	return &Device{d: d}, nil
}

// Write 发一条报文。p 的第一个字节是 report id。
func (d *Device) Write(p []byte) error {
	n, err := d.d.Write(p)
	if err != nil {
		return fmt.Errorf("写 HID 报文失败: %w", err)
	}
	if n != len(p) {
		return fmt.Errorf("写 HID 报文长度不对: 期望 %d，实际 %d", len(p), n)
	}
	return nil
}

// Read 读一条输入报文，超时返回 ErrTimeout。
func (d *Device) Read(p []byte, timeout time.Duration) (int, error) {
	n, err := d.d.ReadWithTimeout(p, timeout)
	if err != nil {
		if errors.Is(err, gohid.ErrTimeout) {
			return 0, ErrTimeout
		}
		return 0, fmt.Errorf("读 HID 报文失败: %w", err)
	}
	// hidapi 超时也可能是「没出错但读到 0 字节」，两种都归一成 ErrTimeout，
	// 免得调用方要判断两件事
	if n == 0 {
		return 0, ErrTimeout
	}
	return n, nil
}

// Close 关闭接口。
func (d *Device) Close() error {
	if d.d == nil {
		return nil
	}
	if err := d.d.Close(); err != nil {
		return fmt.Errorf("关闭 HID 接口失败: %w", err)
	}
	d.d = nil
	return nil
}
