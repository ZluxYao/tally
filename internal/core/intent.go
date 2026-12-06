package core

import "time"

// IntentKind 是「屏幕上该出现什么」，与具体设备无关。
type IntentKind string

const (
	// IntentOff 什么都不显示。
	IntentOff IntentKind = "off"
	// IntentSpinner 转圈圈，表示有活在跑。
	IntentSpinner IntentKind = "spinner"
	// IntentCheck 对号，表示干完了。
	IntentCheck IntentKind = "check"
	// IntentCross 叉号，表示失败。
	IntentCross IntentKind = "cross"
	// IntentBreathe 呼吸灯，表示在等人回话。
	IntentBreathe IntentKind = "breathe"
	// IntentProgress 进度条，取 Intent.Progress。
	IntentProgress IntentKind = "progress"
	// IntentSolid 整屏单色。
	IntentSolid IntentKind = "solid"
)

// RGB 是一个颜色。
type RGB struct {
	R, G, B uint8
}

// Intent 是规则层的输出、渲染层的输入。
//
// 故意不含任何分辨率信息：6x6 点阵、OLED、单颗 RGB 灯拿到的都是同一个 Intent，
// 各自按自己的能力栅格化。否则第一个接入的设备尺寸会把所有动画锁死。
type Intent struct {
	// Kind 是要呈现的东西。
	Kind IntentKind
	// Color 是主色。设备只能单色或只能亮灭时由渲染层降级处理。
	Color RGB
	// Progress 仅 IntentProgress 有意义，取值 0..1。
	Progress float64
	// Period 是动画周期，为 0 表示用渲染层的默认值。
	Period time.Duration
	// Text 只有支持文字的设备才会用到。
	Text string
}
