package render

import (
	"math"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
)

// 各动画的默认周期。Intent.Period 非零时优先用它。
const (
	spinnerPeriod = 1200 * time.Millisecond
	drawPeriod    = 500 * time.Millisecond // 对号 / 叉号「一笔一笔画出来」的时长
	breathePeriod = 2400 * time.Millisecond
)

// spinnerTail 是拖尾长度，含头部那一格。
const spinnerTail = 4

// 对号和叉号用归一化坐标描述，任意尺寸都能画。x 向右、y 向下，和 Frame 的行优先一致。
var (
	checkPath  = [][2]float64{{0.15, 0.50}, {0.40, 0.78}, {0.85, 0.22}}
	crossPathA = [][2]float64{{0.20, 0.20}, {0.80, 0.80}}
	crossPathB = [][2]float64{{0.80, 0.20}, {0.20, 0.80}}
)

// Render 把一个 Intent 在 elapsed 这一刻栅格化成目标设备的一帧。
//
// 用「经过的时间」而不是帧序号，是为了让动画速度和设备刷新率解耦：
// 同一个 Intent 在 15fps 的点阵屏和 60fps 的 OLED 上转得一样快。
// 前身项目传的是帧计数，换个帧率动画就变速。
func Render(in core.Intent, caps device.Caps, elapsed time.Duration) device.Frame {
	// 格子太少，画不出形状：转圈圈退化成呼吸，对号 / 叉号退化成常亮，靠颜色区分。
	// 单颗 RGB 灯这类设备全靠这一段才接得进来。
	if caps.Width*caps.Height < 4 {
		switch in.Kind {
		case core.IntentSpinner, core.IntentProgress:
			in.Kind = core.IntentBreathe
		case core.IntentCheck, core.IntentCross:
			in.Kind = core.IntentSolid
		}
	}

	f := New(caps.Width, caps.Height)

	switch in.Kind {
	case core.IntentOff:
		// 留全黑

	case core.IntentSolid:
		Fill(f, in.Color)

	case core.IntentBreathe:
		p := phase(elapsed, pick(in.Period, breathePeriod))
		// 在 0.15~1.0 之间呼吸，不要完全熄灭——全黑会让人以为程序挂了
		k := 0.15 + 0.85*(0.5-0.5*math.Cos(2*math.Pi*p))
		Fill(f, Scale(in.Color, k))

	case core.IntentSpinner:
		spinner(f, in, elapsed)

	case core.IntentCheck:
		Polyline(f, checkPath, drawFrac(elapsed, pick(in.Period, drawPeriod)), in.Color)

	case core.IntentCross:
		// 两笔分先后画，不然叉号会像突然出现的一团
		frac := drawFrac(elapsed, pick(in.Period, drawPeriod))
		Polyline(f, crossPathA, math.Min(1, frac*2), in.Color)
		if frac > 0.5 {
			Polyline(f, crossPathB, (frac-0.5)*2, in.Color)
		}

	case core.IntentProgress:
		progress(f, in)
	}

	return Fit(f, caps)
}

func spinner(f device.Frame, in core.Intent, elapsed time.Duration) {
	ring := Ring(f.W, f.H)
	if len(ring) == 0 {
		return
	}
	head := int(phase(elapsed, pick(in.Period, spinnerPeriod))*float64(len(ring))) % len(ring)
	for i := 0; i < spinnerTail && i < len(ring); i++ {
		k := 1 - float64(i)/float64(spinnerTail) // 头部最亮，往后依次压暗
		idx := ((head-i)%len(ring) + len(ring)) % len(ring)
		Set(f, ring[idx][0], ring[idx][1], Scale(in.Color, k))
	}
}

// progress 按行优先填格子。
func progress(f device.Frame, in core.Intent) {
	total := f.W * f.H
	n := int(math.Round(in.Progress * float64(total)))
	if n < 0 {
		n = 0
	}
	if n > total {
		n = total
	}
	for i := 0; i < n; i++ {
		f.Pix[i] = in.Color
	}
}

// pick 在 Intent 指定的周期和默认周期之间取一个。
func pick(want, def time.Duration) time.Duration {
	if want > 0 {
		return want
	}
	return def
}

// phase 返回 0..1 的循环相位，用于会一直转下去的动画。
func phase(elapsed, p time.Duration) float64 {
	if p <= 0 {
		return 0
	}
	return math.Mod(elapsed.Seconds(), p.Seconds()) / p.Seconds()
}

// drawFrac 返回 0..1 的一次性进度，画完就停在 1，用于对号这种画完定格的动画。
func drawFrac(elapsed, p time.Duration) float64 {
	if p <= 0 {
		return 1
	}
	if v := elapsed.Seconds() / p.Seconds(); v < 1 {
		return v
	}
	return 1
}
