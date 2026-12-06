package render

import (
	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
)

// monoThreshold 是单色设备上「亮」与「灭」的分界。
//
// 刻意取得比中点低很多：拖尾和呼吸的暗部如果被判成灭，
// 连续的动画会变成一格一格地闪，看着像接触不良。
const monoThreshold = 40

// Fit 按设备的呈色能力把一帧降级。
//
// 尺寸不在这里处理——Render 一开始就按 Caps 的尺寸建画布，
// 所以这里只管颜色。
func Fit(f device.Frame, caps device.Caps) device.Frame {
	switch caps.Color {
	case device.ColorMono:
		for i, c := range f.Pix {
			l := luma(c)
			f.Pix[i] = core.RGB{R: l, G: l, B: l}
		}
	case device.ColorNone:
		for i, c := range f.Pix {
			if luma(c) >= monoThreshold {
				f.Pix[i] = core.RGB{R: 255, G: 255, B: 255}
			} else {
				f.Pix[i] = core.RGB{}
			}
		}
	}
	return f
}

// luma 是感知亮度，系数取 Rec.601。
//
// 不能直接拿 R、G、B 的算术平均：纯绿和纯蓝的算术平均一样，
// 但人眼看到的亮度差好几倍，单色屏上会变成「绿的对号很亮、蓝的转圈几乎看不见」。
func luma(c core.RGB) uint8 {
	v := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
	if v > 255 {
		v = 255
	}
	return uint8(v)
}
