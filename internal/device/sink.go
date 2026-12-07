// Package device 定义输出设备的抽象：能力描述、帧格式和 Sink 接口。
package device

import (
	"context"

	"github.com/ZluxYao/tally/internal/core"
)

// ColorDepth 描述设备的呈色能力。
type ColorDepth string

const (
	// ColorRGB 全彩。
	ColorRGB ColorDepth = "rgb"
	// ColorMono 单色，只有亮度。
	ColorMono ColorDepth = "mono"
	// ColorNone 只能亮或灭。
	ColorNone ColorDepth = "none"
)

// Caps 是设备能力描述。渲染层据此缩放和降级，
// 所以这里少写一个字段，就等于把某一类设备排除在项目之外。
type Caps struct {
	// Width、Height 是像素网格尺寸。单颗灯就填 1x1。
	Width, Height int
	// Color 是呈色能力。
	Color ColorDepth
	// PerKey 表示是否逐键可寻址。
	PerKey bool
	// Text 表示能否显示文字。
	Text bool
	// MaxFPS 是刷新上限。帧率是设备属性，不要写死在渲染循环里。
	MaxFPS int
	// Wireless 表示无线供电。无线设备要省电：静止画面降频，别无脑猛刷。
	Wireless bool
}

// SurfaceKind 是面的种类，决定渲染层用哪种方式栅格化。
type SurfaceKind string

const (
	// SurfaceMatrix 是 W×H 的像素网格：点阵屏、OLED。
	SurfaceMatrix SurfaceKind = "matrix"
	// SurfaceKeys 是逐键背光：N 颗灯，每颗带物理坐标。
	SurfaceKeys SurfaceKind = "keys"
	// SurfaceLighting 是统一设置颜色的一组灯。驱动只接收一个 RGB 像素。
	SurfaceLighting SurfaceKind = "lighting"
)

// KeyPos 是一颗灯在键盘上的物理位置，单位是一个键宽，沿用 QMK info.json 的写法。
//
// W、H 都为 0 表示「这个下标上没有灯」：键盘文件里的灯下标可能不连续，
// 空出来的位置照样要占一个像素，否则帧里的下标就和设备上的灯对不上了。
type KeyPos struct{ X, Y, W, H float64 }

// Surface 是设备上能发光的一块东西。一台设备可以有好几个面，
// 例如点阵屏加逐键背光，同一个意图由渲染层按面的种类各自栅格化。
type Surface struct {
	// ID 在设备内唯一，例如 "matrix"、"keys"。
	ID   string
	Kind SurfaceKind
	// Caps 是这个面的能力。keys 面：Width = 灯数，Height = 1，PerKey = true。
	Caps Caps
	// Keys 只有 keys 面有，下标就是帧里的像素下标。
	Keys []KeyPos
	// Names 是每颗灯所在的键的 id，和 Keys 一一对应，没有键的下标是空串。
	// 「自己选键」的背光效果靠它把键的 id 对到灯上；不知道时可以为空。
	Names []string
}

// Frame 是按某个设备的能力栅格化之后的一帧。
type Frame struct {
	// W、H 是这一帧的尺寸，和目标设备的 Caps 一致。
	W, H int
	// Pix 是行优先排列的像素，长度为 W*H。
	Pix []core.RGB
}

// Vault 是设备原始配置的保险库。
//
// 为什么需要它：接管设备要改它的配置（模式、亮度），退出时得还原。
// 但进程被强杀（点窗口的 ✕、崩溃、断电）不会走还原流程，设备上留着我们写的值。
// 下次启动如果直接把设备当前配置当成「原始值」，就会把**我们的**亮度记成用户的，
// 用户真正的设置从此永久丢失。前身项目就是这么把用户原本的亮度 14 弄丢的。
//
// 所以原始配置必须落盘，而且**只在第一次接管时写入**。
type Vault interface {
	// Remember 记住某个设备的原始配置。已经记过的设备**不覆盖**，
	// 这是这个接口存在的全部意义。
	Remember(deviceID string, raw []byte) error

	// Recall 取回某个设备的原始配置，第二个返回值表示有没有记录。
	Recall(deviceID string) ([]byte, bool, error)
}

// TakeoverVault 记录临时灯效是否还需要还原，避免把用户自己选的常亮模式当成崩溃残留。
type TakeoverVault interface {
	Vault
	PendingRestore(id string) (bool, error)
	SetPendingRestore(id string, pending bool) error
}

// Sink 是一个输出设备，由若干个面组成。
type Sink interface {
	// ID 返回设备的稳定标识。不要用操作系统的设备路径：
	// Windows 给 `\\?\HID#VID_...`，macOS 给 IOService 路径，格式完全不同，
	// 而且重新插拔就会变。用 厂商/型号/序列号 拼。
	ID() string

	// Surfaces 返回设备上的面。只报**真的驱动得了**的面：
	// 没在真机上验证过的面报出来，界面上会显示「在亮」，键盘上却什么都没有。
	Surfaces() []Surface

	// Open 接管设备。
	//
	// 实现里必须先把设备的原始配置存进保险库（见 internal/config），
	// 这样即使进程被强杀、没走还原流程，下次也能还原成用户自己的设置。
	Open(ctx context.Context) error

	// Show 往某个面上推一帧，帧的尺寸要和这个面的 Caps 一致。
	Show(ctx context.Context, surfaceID string, f Frame) error

	// Verify 核对设备是否还处于被接管的状态，掉出去了就自己抢回来。
	//
	// 这个方法不是可选的点缀。设备可能自己退出外部帧模式（睡醒重载配置、
	// 厂商软件插一手），而此时推帧照样成功、照样回 ACK、日志一片祥和，
	// 屏幕却是黑的。「成功地什么都没发生」是这类设备最难查的故障，
	// 只能靠主动核对发现。
	Verify(ctx context.Context) error

	// Close 释放设备。restore 为真时还原成保险库里的原始配置。
	Close(ctx context.Context, restore bool) error
}
