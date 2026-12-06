// Package render 把与设备无关的 Intent 栅格化成某个设备吃得下的 Frame。
//
// 这一层存在的理由：动画只能定义一次。6x6 点阵、128x40 OLED、逐键 RGB、单颗灯，
// 尺寸和呈色能力差到不可能共用一套像素数据，但「转圈圈」这件事是同一件事。
// 所以动画用归一化坐标描述，由这里按 Caps 落到具体网格上。
package render

import (
	"math"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
)

// New 建一张全黑的画布。
func New(w, h int) device.Frame {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return device.Frame{W: w, H: h, Pix: make([]core.RGB, w*h)}
}

// Set 点亮一个格子，越界的坐标直接丢掉。
func Set(f device.Frame, x, y int, c core.RGB) {
	if x < 0 || y < 0 || x >= f.W || y >= f.H {
		return
	}
	f.Pix[y*f.W+x] = c
}

// Fill 把整张画布涂成一个颜色。
func Fill(f device.Frame, c core.RGB) {
	for i := range f.Pix {
		f.Pix[i] = c
	}
}

// Scale 按比例压暗一个颜色，用于拖尾和呼吸。
func Scale(c core.RGB, k float64) core.RGB {
	if k < 0 {
		k = 0
	}
	if k > 1 {
		k = 1
	}
	return core.RGB{
		R: uint8(float64(c.R) * k),
		G: uint8(float64(c.G) * k),
		B: uint8(float64(c.B) * k),
	}
}

// Ring 返回画布外圈一周的格子坐标，从左上角开始顺时针。
//
// 转圈圈沿着它走。做成函数而不是常量表，是为了任意尺寸都能转——
// 前身项目把 6x6 的 20 个格子写成了常量，换个尺寸的屏就得重写。
func Ring(w, h int) [][2]int {
	if w <= 1 || h <= 1 {
		out := make([][2]int, 0, w*h)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				out = append(out, [2]int{x, y})
			}
		}
		return out
	}

	out := make([][2]int, 0, 2*(w+h)-4)
	for x := 0; x < w; x++ { // 上边 →
		out = append(out, [2]int{x, 0})
	}
	for y := 1; y < h; y++ { // 右边 ↓
		out = append(out, [2]int{w - 1, y})
	}
	for x := w - 2; x >= 0; x-- { // 下边 ←
		out = append(out, [2]int{x, h - 1})
	}
	for y := h - 2; y >= 1; y-- { // 左边 ↑
		out = append(out, [2]int{0, y})
	}
	return out
}

// Pattern 按顺序点亮设计网格（core.PatternGrid）上的格子，只点前 frac 这一部分。
//
// 图案是一格一格定义的，而不是用线段算出来的：6x6 这种总共没几格的屏上，
// 斜线公式落格时 x、y 各自舍入，常常多出一格台阶，对号就歪了；
// 而且有些形状（比如对号中间那一竖）本来就不是由直线段组成的。
// 网格和画布尺寸不同时按比例落格，形状不变、只是变粗或变细。
func Pattern(f device.Frame, cells [][2]int, frac float64, c core.RGB) {
	n := min(int(math.Ceil(frac*float64(len(cells)))), len(cells))
	for _, p := range cells[:max(n, 0)] {
		Set(f, toCanvas(p[0], f.W), toCanvas(p[1], f.H), c)
	}
}

// toCanvas 把设计网格上的坐标换算到画布上。
func toCanvas(v, size int) int {
	return int(math.Round(float64(v) * float64(size-1) / float64(core.PatternGrid-1)))
}
