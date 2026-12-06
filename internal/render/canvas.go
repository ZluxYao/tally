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

// Polyline 在归一化坐标系（0..1）里画一条折线，只画前 frac 这一段。
//
// 按弧长走而不是按线段走，这样「一笔一笔画出来」的动画在转折处不会突然加速。
func Polyline(f device.Frame, pts [][2]float64, frac float64, c core.RGB) {
	if len(pts) < 2 || frac <= 0 {
		return
	}
	if frac > 1 {
		frac = 1
	}

	total := 0.0
	for i := 1; i < len(pts); i++ {
		total += dist(pts[i-1], pts[i])
	}
	if total == 0 {
		return
	}
	want := total * frac

	// 采样步长取网格的几分之一，保证相邻采样点落在相邻格子上，不会断线
	step := 1.0 / (4.0 * float64(max(f.W, f.H)))
	walked := 0.0
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		seg := dist(a, b)
		if seg == 0 {
			continue
		}
		for s := 0.0; s <= seg; s += step {
			if walked+s > want {
				return
			}
			t := s / seg
			x := a[0] + (b[0]-a[0])*t
			y := a[1] + (b[1]-a[1])*t
			Set(f, int(math.Round(x*float64(f.W-1))), int(math.Round(y*float64(f.H-1))), c)
		}
		walked += seg
	}
}

func dist(a, b [2]float64) float64 {
	return math.Hypot(b[0]-a[0], b[1]-a[1])
}
