// Package layout 定义「键盘文件」：一把键盘长什么样、有哪些模块、怎么认出它。
//
// 纯数据包，不 import 任何其它内部包。别人适配一把键盘时，提交的就是这里的一个 JSON 文件。
// 格式和取舍见 docs/decisions/0004-键盘拆成面和控件.md。
package layout

// Kind 区分适配过的具体键盘和通用配列模板。
type Kind string

const (
	// KindDevice 是适配过的具体键盘，按 VID / PID 自动匹配。
	KindDevice Kind = "device"
	// KindTemplate 是通用配列模板（65 / 75 / 87 / 100 / 108），由用户手选。
	KindTemplate Kind = "template"
)

// ModuleType 是键盘上除按键以外的部件种类。
type ModuleType string

const (
	// ModuleMatrix 是点阵屏。
	ModuleMatrix ModuleType = "matrix"
	// ModuleKnob 是旋钮：左转、右转、按下。
	ModuleKnob ModuleType = "knob"
	// ModuleMacro 是一组宏键。
	ModuleMacro ModuleType = "macro"
)

// Match 是一条设备匹配条件，VID / PID 写成四位十六进制字符串，例如 "373b"。
type Match struct {
	VID string `json:"vid"`
	PID string `json:"pid"`
}

// Key 是一个按键。坐标沿用 QMK info.json 的写法，单位是一个键宽。
type Key struct {
	ID    string  `json:"id"`
	Label string  `json:"label"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	// LED 是这个键在逐键背光面里的灯下标；nil 表示这个键没有灯。
	LED *int `json:"led,omitempty"`
}

// Module 是键盘上的一个部件。
type Module struct {
	ID   string     `json:"id"`
	Type ModuleType `json:"type"`
	X    float64    `json:"x"`
	Y    float64    `json:"y"`
	W    float64    `json:"w"`
	H    float64    `json:"h"`
	// Cols、Rows 只有点阵屏用。
	Cols int `json:"cols,omitempty"`
	Rows int `json:"rows,omitempty"`
	// Count 只有宏键用，表示这一组有几个键。
	Count int `json:"count,omitempty"`
}

// Profile 是一份键盘文件。
type Profile struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Kind   Kind    `json:"kind"`
	Match  []Match `json:"match,omitempty"`
	Driver string  `json:"driver,omitempty"`
	// LEDVerified 表示灯下标在真机上核对过。没核对过的照样能预览，但不保证和实物对得上。
	LEDVerified bool     `json:"led_verified"`
	Keys        []Key    `json:"keys"`
	Modules     []Module `json:"modules,omitempty"`
}
