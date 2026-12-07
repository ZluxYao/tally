package core

import (
	"math"
	"time"
)

// 逐帧动画的边界。
const (
	// DefaultFrameDur 是没写每帧时长时的默认值。
	DefaultFrameDur = 100 * time.Millisecond
	// MinFrameDur、MaxFrameDur 是每帧时长的范围。再快屏幕刷不过来，再慢多半是填错了单位。
	MinFrameDur = 20 * time.Millisecond
	MaxFrameDur = 10 * time.Second
	// MaxFrames 是一段动画最多多少帧。不是功能限制，是防止一个写坏的文件把界面拖死。
	MaxFrames = 64
)

// level 把 0..1 的亮度落到帧里存的 16 档上（0、17、34 … 255）。
// 落盘时每格只写一位十六进制，这里先落好，内存里的和读回来的才是同一份。
func level(k float64) uint8 {
	return uint8(math.Round(math.Max(0, math.Min(1, k))*15)) * 17
}

// ring 是 6×6 最外一圈的格子，从左上角顺时针走。
func ring() [][2]int {
	n := PatternGrid
	var out [][2]int
	for x := 0; x < n; x++ {
		out = append(out, [2]int{x, 0})
	}
	for y := 1; y < n; y++ {
		out = append(out, [2]int{n - 1, y})
	}
	for x := n - 2; x >= 0; x-- {
		out = append(out, [2]int{x, n - 1})
	}
	for y := n - 2; y >= 1; y-- {
		out = append(out, [2]int{0, y})
	}
	return out
}

// Bake 把旧的「公式效果」变成一段逐帧动画，样子和原来一样。
//
// 点阵效果库里现在只有逐帧动画（和进度条）：转圈、呼吸、对号这些以前是写死在渲染层里的
// 公式，用户只能改颜色和速度，改不了形状。烤成帧之后它们就是普通的条目，打开就能一格一格改。
// 旧规则文件和开箱预设都从这里过一遍。已经是逐帧动画、进度条，或者只属于背光的效果原样返回。
func Bake(in Intent) Intent {
	out := Intent{Kind: IntentFrames, Color: in.Color, Blink: in.Blink, Progress: in.Progress}
	cells := PatternGrid * PatternGrid
	blank := func() []uint8 { return make([]uint8, cells) }
	// per 把旧的「一圈多久」摊到每一帧上
	per := func(def time.Duration, n int) time.Duration {
		p := in.Period
		if p <= 0 {
			p = def
		}
		return min(max(p/time.Duration(n), MinFrameDur), MaxFrameDur)
	}

	switch in.Kind {
	case IntentSpinner:
		r := ring()
		const tail = 4
		for head := range r {
			g := blank()
			for i := 0; i < tail; i++ {
				c := r[(head-i+len(r))%len(r)]
				g[c[1]*PatternGrid+c[0]] = level(1 - float64(i)/tail)
			}
			out.Frames = append(out.Frames, g)
		}
		out.FrameDur = per(1200*time.Millisecond, len(r))

	case IntentBreathe:
		const n = 24
		for i := 0; i < n; i++ {
			// 在 0.15~1 之间呼吸，不完全熄灭：全黑会让人以为程序挂了
			v := level(0.15 + 0.85*(0.5-0.5*math.Cos(2*math.Pi*float64(i)/n)))
			g := blank()
			for j := range g {
				g[j] = v
			}
			out.Frames = append(out.Frames, g)
		}
		out.FrameDur = per(2400*time.Millisecond, n)

	case IntentClaude:
		// 六帧正着一遍再倒着一遍，来回播比单向循环更像在呼吸
		n := len(ClaudeFrames)
		for i := 0; i < 2*n; i++ {
			k := i
			if k >= n {
				k = 2*n - 1 - k
			}
			g := blank()
			for _, c := range ClaudeFrames[k] {
				g[c[1]*PatternGrid+c[0]] = 255
			}
			out.Frames = append(out.Frames, g)
		}
		out.FrameDur = per(1440*time.Millisecond, 2*n)

	case IntentAnim:
		a, ok := FindAnim(in.Anim)
		if !ok || len(a.Frames) == 0 {
			out.Frames = [][]uint8{blank()}
			break
		}
		for _, f := range a.Frames {
			out.Frames = append(out.Frames, append([]uint8(nil), f...))
		}
		out.Once = a.Once
		out.FrameDur = per(a.Frame*time.Duration(len(a.Frames)), len(a.Frames))

	case IntentCheck, IntentCross, IntentPattern:
		cs := in.Cells
		if len(cs) == 0 && in.Kind == IntentCheck {
			cs = CheckCells
		}
		if len(cs) == 0 && in.Kind == IntentCross {
			cs = CrossCells
		}
		if len(cs) == 0 {
			out.Frames = [][]uint8{blank()}
			break
		}
		// 一格一格画出来：第 i 帧比上一帧多一格，画完停住
		g := blank()
		for _, c := range cs {
			g[c[1]*PatternGrid+c[0]] = 255
			out.Frames = append(out.Frames, append([]uint8(nil), g...))
		}
		out.Once = true
		out.FrameDur = per(600*time.Millisecond, len(cs))

	case IntentSolid:
		g := blank()
		for j := range g {
			g[j] = 255
		}
		out.Frames = [][]uint8{g}

	case IntentOff, "":
		out.Frames = [][]uint8{blank()}

	default:
		return in
	}
	return out
}
