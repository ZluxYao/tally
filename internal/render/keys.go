package render

import (
	"math"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
)

// 逐键背光的动画参数。
const (
	// sweepPeriod 是追光从最左扫到最右一趟的时长。比点阵屏的转圈慢：
	// 一把全尺寸键盘横向十几个键宽，1.2 秒扫一趟看着像在闪，不像在「跑」。
	sweepPeriod = 1600 * time.Millisecond
	// sweepWidth 是追光光头的宽度，占整板宽度的比例。
	sweepWidth = 0.18
	// sweepTail 是光头后面拖尾的长度，同样按整板宽度算。
	sweepTail = 0.35
	// keysBase 是追光的暗底亮度。不全灭：整板黑着只有一道光扫过，
	// 光走到边上那一瞬间键盘全黑，看着像程序卡了一下。
	keysBase = 0.08
	// settleLow 是图案入场扫完之后呼吸的最低亮度。比纯呼吸高：
	// 对号叉号是「结果」，要一直看得出是什么颜色，不能暗到像在等人回话。
	settleLow = 0.45
)

// RenderKeys 把一个 Intent 在 elapsed 这一刻栅格化成逐键背光的一帧。
//
// keys 是每颗灯的物理坐标，下标就是帧里的像素下标；返回的帧 W = len(keys)、H = 1。
// 动画按物理坐标而不是灯下标算：灯下标是走线顺序，常常一行左到右、下一行右到左，
// 按下标扫出来的「追光」在键盘上是蛇形乱跳的。
//
// 和 Render 是同一个意图的另一种画法，所以 Blink、周期这些语义跟着 Render 走。
func RenderKeys(in core.Intent, keys []device.KeyPos, elapsed time.Duration) device.Frame {
	f := device.Frame{W: len(keys), H: 1, Pix: make([]core.RGB, len(keys))}
	if len(keys) == 0 {
		return f
	}
	// 半秒亮、半秒灭，和 Render 同一相位，点阵屏和背光一起闪
	if in.Blink && phase(elapsed, time.Second) >= 0.5 {
		return f
	}

	u := spread(keys)
	set := func(k func(u float64) float64) {
		for i, x := range u {
			if x < 0 {
				continue // 这个下标上没有灯
			}
			if v := k(x); v > 0 {
				f.Pix[i] = Scale(in.Color, math.Min(v, 1))
			}
		}
	}

	switch in.Kind {
	case core.IntentOff:
		// 留全黑

	case core.IntentSolid:
		set(func(float64) float64 { return 1 })

	case core.IntentBreathe:
		k := breathe(phase(elapsed, pick(in.Period, breathePeriod)), 0.15)
		set(func(float64) float64 { return k })

	case core.IntentSpinner, core.IntentClaude, core.IntentAnim:
		// 光头从板子左边外面进、右边外面出，扫完一趟再从左边进来：
		// 头尾都留在板外，光不会在边上突然消失或凭空出现
		p := phase(elapsed, pick(in.Period, sweepPeriod))
		head := -sweepWidth + p*(1+sweepWidth+sweepTail)
		set(func(x float64) float64 { return keysBase + (1-keysBase)*chase(x, head) })

	case core.IntentCheck, core.IntentCross, core.IntentPattern:
		draw := pick(in.Period, drawPeriod)
		frac := drawFrac(elapsed, draw)
		k := 1.0
		if in.Blink {
			// 和 Render 一样：闪的时候直接给扫完的样子，不然每次亮起来都在重扫
			frac = 1
		} else if frac >= 1 {
			k = breathe(phase(elapsed-draw, breathePeriod), settleLow)
		}
		set(func(x float64) float64 {
			d := x
			if in.Kind == core.IntentCross {
				// 叉号从中间向两侧炸开，和对号的「从左写到右」区分开
				d = math.Abs(x-0.5) * 2
			}
			if d <= frac {
				return k
			}
			return 0
		})

	case core.IntentProgress:
		set(func(x float64) float64 {
			if in.Progress > 0 && (x < in.Progress || in.Progress >= 1) {
				return 1
			}
			return 0
		})
	}
	return f
}

// spread 把每颗灯的横向中心归一化到 0..1，没有灯的下标给 -1。
// 只有一颗灯（或所有灯在同一列）时都放在 0.5。
func spread(keys []device.KeyPos) []float64 {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, k := range keys {
		if empty(k) {
			continue
		}
		c := k.X + k.W/2
		lo, hi = math.Min(lo, c), math.Max(hi, c)
	}
	out := make([]float64, len(keys))
	for i, k := range keys {
		switch {
		case empty(k):
			out[i] = -1
		case hi-lo < 1e-9:
			out[i] = 0.5
		default:
			out[i] = (k.X + k.W/2 - lo) / (hi - lo)
		}
	}
	return out
}

// empty 判断某个下标上是不是没有灯，约定见 device.KeyPos。
func empty(k device.KeyPos) bool { return k.W == 0 && k.H == 0 }

// chase 是追光在 x 处的亮度 0..1：光头处最亮，前沿陡、后面拖一条渐暗的尾巴。
func chase(x, head float64) float64 {
	d := head - x
	switch {
	case d < -sweepWidth/2:
		return 0 // 光头前面
	case d <= sweepWidth/2:
		return 1
	case d <= sweepWidth/2+sweepTail:
		return 1 - (d-sweepWidth/2)/sweepTail
	}
	return 0
}

// breathe 是呼吸曲线：相位 p 下的亮度，在 low..1 之间。
func breathe(p, low float64) float64 {
	return low + (1-low)*(0.5-0.5*math.Cos(2*math.Pi*p))
}

// RenderSurface 按面的种类挑画法：keys 面走 RenderKeys，其它走 Render。
// 渲染循环和界面预览都走这一个入口，免得两边对「哪种面用哪种画法」各判一遍。
func RenderSurface(in core.Intent, s device.Surface, elapsed time.Duration) device.Frame {
	if s.Kind == device.SurfaceKeys {
		return RenderKeys(in, s.Keys, elapsed)
	}
	return Render(in, s.Caps, elapsed)
}
