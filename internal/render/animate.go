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
	drawPeriod    = 600 * time.Millisecond // 图案「一格一格画出来」的总时长
	breathePeriod = 2400 * time.Millisecond
	claudePeriod  = 1440 * time.Millisecond // 六帧正播再倒播，每帧 120ms，和 Claude Code 一样
)

// drawHold 是图案画完之后，预览里停多久再从头画。
const drawHold = 1200 * time.Millisecond

// Loop 返回一个 Intent 的动画多久重复一遍，静止画面返回 0。给预览用：
// 真实屏幕上对号画完就一直停着，但预览停住之后就看不出它是「画出来」的了。
func Loop(in core.Intent) time.Duration {
	switch in.Kind {
	case core.IntentSpinner:
		return pick(in.Period, spinnerPeriod)
	case core.IntentBreathe:
		return pick(in.Period, breathePeriod)
	case core.IntentClaude:
		return pick(in.Period, claudePeriod)
	case core.IntentCheck, core.IntentCross, core.IntentPattern:
		return pick(in.Period, drawPeriod) + drawHold
	case core.IntentFrames:
		if len(in.Frames) < 2 {
			return 0
		}
		total := pick(in.FrameDur, core.DefaultFrameDur) * time.Duration(len(in.Frames))
		if in.Once {
			return total + drawHold
		}
		return total
	case core.IntentAnim:
		a, ok := core.FindAnim(in.Anim)
		if !ok {
			return 0
		}
		if a.Once {
			return animPeriod(in, a) + drawHold
		}
		return animPeriod(in, a)
	}
	return 0
}

// Tick 返回逐帧动画每帧停留多久，不是逐帧动画时返回 0。给预览用：
// 预览按固定帧率采样的话，采样间隔和帧长对不上，有的帧会被整个跳过去。
func Tick(in core.Intent) time.Duration {
	if in.Kind == core.IntentFrames && len(in.Frames) > 1 {
		return pick(in.FrameDur, core.DefaultFrameDur)
	}
	if in.Kind != core.IntentAnim {
		return 0
	}
	a, ok := core.FindAnim(in.Anim)
	if !ok || len(a.Frames) == 0 {
		return 0
	}
	return animPeriod(in, a) / time.Duration(len(a.Frames))
}

// spinnerTail 是拖尾长度，含头部那一格。
const spinnerTail = 4

// Render 把一个 Intent 在 elapsed 这一刻栅格化成目标设备的一帧。
//
// 用「经过的时间」而不是帧序号，是为了让动画速度和设备刷新率解耦：
// 同一个 Intent 在 15fps 的点阵屏和 60fps 的 OLED 上转得一样快。
// 前身项目传的是帧计数，换个帧率动画就变速。
func Render(in core.Intent, caps device.Caps, elapsed time.Duration) device.Frame {
	// 格子太少，画不出形状：转圈圈退化成呼吸，图案退化成常亮，靠颜色区分。
	// 单颗 RGB 灯这类设备全靠这一段才接得进来。
	if caps.Width*caps.Height < 4 {
		switch in.Kind {
		case core.IntentSpinner, core.IntentProgress, core.IntentClaude, core.IntentAnim:
			in.Kind = core.IntentBreathe
		case core.IntentCheck, core.IntentCross, core.IntentPattern:
			in.Kind = core.IntentSolid
		}
	}

	f := New(caps.Width, caps.Height)

	// 半秒亮、半秒灭；小屏和单灯也使用同一相位。
	if in.Blink && phase(elapsed, time.Second) >= 0.5 {
		return Fit(f, caps)
	}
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

	case core.IntentClaude:
		claude(f, in, elapsed)

	case core.IntentAnim:
		anim(f, in, elapsed)

	case core.IntentFrames:
		playFrames(f, in, elapsed)

	case core.IntentCheck, core.IntentCross, core.IntentPattern:
		frac := drawFrac(elapsed, pick(in.Period, drawPeriod))
		if in.Blink {
			frac = 1
		}
		Pattern(f, cells(in), frac, in.Color)

	case core.IntentProgress:
		progress(f, in)
	}

	return Fit(f, caps)
}

// cells 返回要画的图案：自己画的用自己的，对号和叉号用预设。
func cells(in core.Intent) [][2]int {
	if len(in.Cells) > 0 {
		return in.Cells
	}
	switch in.Kind {
	case core.IntentCheck:
		return core.CheckCells
	case core.IntentCross:
		return core.CrossCells
	}
	return nil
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

// claude 播放星芒：六帧正着一遍再倒着一遍（两头各停两拍），
// 来回播比单向循环看着更像在呼吸，不会每轮末尾跳一下。
func claude(f device.Frame, in core.Intent, elapsed time.Duration) {
	n := len(core.ClaudeFrames)
	i := int(phase(elapsed, pick(in.Period, claudePeriod))*float64(2*n)) % (2 * n)
	if i >= n {
		i = 2*n - 1 - i
	}
	Pattern(f, core.ClaudeFrames[i], 1, in.Color)
}

// animPeriod 是动画库里一个动画播一遍的时长。
func animPeriod(in core.Intent, a core.Anim) time.Duration {
	return pick(in.Period, a.Frame*time.Duration(len(a.Frames)))
}

// anim 播放动画库里的逐帧动画：按时间挑一帧，把它的亮度乘到主色上。
func anim(f device.Frame, in core.Intent, elapsed time.Duration) {
	a, ok := core.FindAnim(in.Anim)
	n := len(a.Frames)
	if !ok || n == 0 {
		return
	}
	var i int
	switch {
	case a.Once && in.Blink:
		// 和对号一样：闪的时候直接给画完的样子，不然每次亮起来都在重播
		i = n - 1
	case a.Once:
		i = min(int(drawFrac(elapsed, animPeriod(in, a))*float64(n)), n-1)
	default:
		i = int(phase(elapsed, animPeriod(in, a))*float64(n)) % n
	}
	// 帧是 6x6 的，别的尺寸取最近的那一格：亮度图没法像图案那样只挪几个点
	g := a.Frames[i]
	for y := 0; y < f.H; y++ {
		for x := 0; x < f.W; x++ {
			v := g[(y*core.PatternGrid/f.H)*core.PatternGrid+x*core.PatternGrid/f.W]
			if v > 0 {
				Set(f, x, y, Scale(in.Color, float64(v)/255))
			}
		}
	}
}

// playFrames 播放 Intent 自己带着的逐帧动画：按时间挑一帧，把它的亮度乘到主色上。
func playFrames(f device.Frame, in core.Intent, elapsed time.Duration) {
	n := len(in.Frames)
	if n == 0 {
		return
	}
	d := pick(in.FrameDur, core.DefaultFrameDur)
	var i int
	switch {
	case in.Once && in.Blink:
		// 闪的时候直接给播完的样子，不然每次亮起来都在重播
		i = n - 1
	case in.Once:
		i = min(int(elapsed/d), n-1)
	default:
		i = int(elapsed/d) % n
	}
	g := in.Frames[i]
	if len(g) < core.PatternGrid*core.PatternGrid {
		return
	}
	// 格子太少画不出形状（单颗灯）：整块按这一帧最亮的那格亮，呼吸照样是呼吸
	if f.W*f.H < 4 {
		var top uint8
		for _, v := range g {
			top = max(top, v)
		}
		Fill(f, Scale(in.Color, float64(top)/255))
		return
	}
	// 帧是 6x6 的，别的尺寸取最近的那一格
	for y := 0; y < f.H; y++ {
		for x := 0; x < f.W; x++ {
			v := g[(y*core.PatternGrid/f.H)*core.PatternGrid+x*core.PatternGrid/f.W]
			if v > 0 {
				Set(f, x, y, Scale(in.Color, float64(v)/255))
			}
		}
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
