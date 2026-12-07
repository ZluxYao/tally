package render

import (
	"math"
	"slices"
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
	// wavePeriod 是明暗波流过一个波长的时长；waveLen 是波长，占整板宽度的比例。
	wavePeriod = 2400 * time.Millisecond
	waveLen    = 0.6
	// rainbowPeriod 是彩虹整个色环流过一遍的时长。
	rainbowPeriod = 6 * time.Second
	// followGain 是「跟随点阵」时背光相对点阵的亮度。压一点：点阵只有 36 格，
	// 铺到八十多颗灯上面积大了好几倍，同样的亮度会抢过屏幕本身。
	followGain = 0.7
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
			if in.Reverse {
				x = 1 - x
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

	case core.IntentSweep, core.IntentSpinner, core.IntentClaude, core.IntentAnim:
		// 光头从板子左边外面进、右边外面出，扫完一趟再从左边进来：
		// 头尾都留在板外，光不会在边上突然消失或凭空出现
		p := phase(elapsed, pick(in.Period, sweepPeriod))
		w := width(in, sweepWidth)
		head := -w + p*(1+w+sweepTail)
		set(func(x float64) float64 { return keysBase + (1-keysBase)*chase(x, head, w) })

	case core.IntentWave:
		p := phase(elapsed, pick(in.Period, wavePeriod))
		l := width(in, waveLen)
		set(func(x float64) float64 { return breathe(x/l-p, 0.12) })

	case core.IntentRainbow:
		p := phase(elapsed, pick(in.Period, rainbowPeriod))
		l := width(in, 1)
		for i, x := range u {
			if x < 0 {
				continue
			}
			if in.Reverse {
				x = 1 - x
			}
			f.Pix[i] = hue(x/l - p)
		}

	case core.IntentFill, core.IntentBurst, core.IntentCheck, core.IntentCross, core.IntentPattern:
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
			if in.Kind == core.IntentCross || in.Kind == core.IntentBurst {
				// 叉号从中间向两侧炸开，和对号的「从左写到右」区分开
				d = math.Abs(x-0.5) * 2
				if in.Reverse {
					// set 已经把 x 翻过一次，对称的东西翻了等于没翻；这里的「反过来」是从两边往中间收
					d = 1 - d
				}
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
func chase(x, head, w float64) float64 {
	d := head - x
	switch {
	case d < -w/2:
		return 0 // 光头前面
	case d <= w/2:
		return 1
	case d <= w/2+sweepTail:
		return 1 - (d-w/2)/sweepTail
	}
	return 0
}

// width 在 Intent 指定的宽度和默认宽度之间取一个。
func width(in core.Intent, def float64) float64 {
	if in.Width > 0 {
		return in.Width
	}
	return def
}

// breathe 是呼吸曲线：相位 p 下的亮度，在 low..1 之间。
func breathe(p, low float64) float64 {
	return low + (1-low)*(0.5-0.5*math.Cos(2*math.Pi*p))
}

// hue 把 0..1 的色相（可以超出，自动绕回）变成一个饱和的颜色。
func hue(h float64) core.RGB {
	h = (h - math.Floor(h)) * 6
	// 三个通道是同一条梯形曲线错开 1/3 圈
	ch := func(off float64) uint8 {
		v := math.Abs(math.Mod(h+off, 6)-3) - 1
		return uint8(math.Round(255 * math.Max(0, math.Min(1, v))))
	}
	return core.RGB{R: ch(0), G: ch(4), B: ch(2)}
}

// follow 把点阵的一帧按每颗灯的物理位置铺到键盘上：点阵横向拉满整板，纵向按行对应。
func follow(dot device.Frame, keys []device.KeyPos) device.Frame {
	f := device.Frame{W: len(keys), H: 1, Pix: make([]core.RGB, len(keys))}
	if dot.W == 0 || dot.H == 0 || len(dot.Pix) < dot.W*dot.H {
		return f
	}
	u := spread(keys)
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, k := range keys {
		if !empty(k) {
			c := k.Y + k.H/2
			lo, hi = math.Min(lo, c), math.Max(hi, c)
		}
	}
	for i, k := range keys {
		if u[i] < 0 {
			continue
		}
		v := 0.5
		if hi-lo > 1e-9 {
			v = (k.Y + k.H/2 - lo) / (hi - lo)
		}
		x := min(int(u[i]*float64(dot.W)), dot.W-1)
		y := min(int(v*float64(dot.H)), dot.H-1)
		f.Pix[i] = Scale(dot.Pix[y*dot.W+x], followGain)
	}
	return f
}

// followCaps 是「跟随点阵」在这把键盘没有点阵面时用的画布：图案的设计网格。
var followCaps = device.Caps{Width: core.PatternGrid, Height: core.PatternGrid, Color: device.ColorRGB}

// RenderSurface 按面的种类挑画法：keys 面画 look.Keys，其它面画 look.Matrix。
// 渲染循环和界面预览都走这一个入口，免得两边对「哪种面用哪种画法」各判一遍。
//
// 收整个 Look 而不是一个 Intent，是因为「跟随点阵」的背光要知道点阵在画什么。
func RenderSurface(look core.Look, s device.Surface, elapsed time.Duration) device.Frame {
	if s.Kind == device.SurfaceLighting {
		// 整组灯共享一个颜色。点阵取当前最亮的一格，避免跟随空白的中心点。
		if look.Keys.Kind == core.IntentFollow {
			f := Render(look.Matrix, followCaps, elapsed)
			var brightest core.RGB
			for _, c := range f.Pix {
				if max(c.R, c.G, c.B) > max(brightest.R, brightest.G, brightest.B) {
					brightest = c
				}
			}
			return device.Frame{W: 1, H: 1, Pix: []core.RGB{Scale(brightest, followGain)}}
		}
		in := look.Keys
		if in.Kind == core.IntentPick {
			in.Kind = core.IntentOff
			if len(in.Steps) > 0 && len(in.Steps[int(elapsed/pick(in.FrameDur, core.DefaultFrameDur))%len(in.Steps)]) > 0 {
				in.Kind = core.IntentSolid
			}
		}
		return RenderKeys(in, []device.KeyPos{{W: 1, H: 1}}, elapsed)
	}
	if s.Kind != device.SurfaceKeys {
		return Render(look.Matrix, s.Caps, elapsed)
	}
	if look.Keys.Kind == core.IntentFollow {
		return follow(Render(look.Matrix, followCaps, elapsed), s.Keys)
	}
	if look.Keys.Kind == core.IntentReactive {
		return reactive(look.Keys, s, elapsed)
	}
	if look.Keys.Kind == core.IntentPick {
		return picked(look.Keys, s, elapsed)
	}
	return RenderKeys(look.Keys, s.Keys, elapsed)
}

// picked 画「自己选键」：按时间走到哪一步，那一步列到的键亮，别的灭。
// 这把键盘上没有的键直接略过——同一个效果换一把配列不同的键盘也要能用。
func picked(in core.Intent, s device.Surface, elapsed time.Duration) device.Frame {
	f := device.Frame{W: len(s.Keys), H: 1, Pix: make([]core.RGB, len(s.Keys))}
	if in.Blink && phase(elapsed, time.Second) >= 0.5 {
		return f
	}
	if len(in.Steps) == 0 {
		return f
	}
	lit := in.Steps[int(elapsed/pick(in.FrameDur, core.DefaultFrameDur))%len(in.Steps)]
	for i, name := range s.Names {
		if i < len(f.Pix) && name != "" && slices.Contains(lit, name) {
			f.Pix[i] = in.Color
		}
	}
	return f
}

// Idle 报告这个面在这个 Look 下是不是「没东西要显示」。
//
// 只有逐键背光会是：它可以交还给键盘自己的灯效（见 device.Releaser）。
// 点阵屏永远不算——没东西显示时它就该是黑的。
// 闪烁灭掉的那半秒不算空闲：那是画面的一部分，交还的话键盘的灯效会在里面一闪一闪。
func Idle(look core.Look, s device.Surface) bool {
	if s.Kind != device.SurfaceKeys && s.Kind != device.SurfaceLighting {
		return false
	}
	switch look.Keys.Kind {
	case core.IntentOff, "":
		return true
	case core.IntentFollow:
		return look.Matrix.Kind == core.IntentOff || look.Matrix.Kind == ""
	}
	return false
}

// LookLoop 返回一个 Look 的预览多久重复一遍，静止画面返回 0。
// 两个面周期不同时取长的那个：短的在里面多转几圈，长的不会被截断。
func LookLoop(look core.Look) time.Duration {
	return max(Loop(look.Matrix), keysLoop(look.Keys))
}

func keysLoop(in core.Intent) time.Duration {
	switch in.Kind {
	case core.IntentSweep:
		return pick(in.Period, sweepPeriod)
	case core.IntentWave:
		return pick(in.Period, wavePeriod)
	case core.IntentRainbow:
		return pick(in.Period, rainbowPeriod)
	case core.IntentFill, core.IntentBurst:
		// 铺完之后还要看得到它在呼吸，所以比点阵的「画完停一会」长
		return pick(in.Period, drawPeriod) + breathePeriod
	case core.IntentPick:
		if len(in.Steps) < 2 {
			return 0
		}
		return pick(in.FrameDur, core.DefaultFrameDur) * time.Duration(len(in.Steps))
	case core.IntentReactive:
		return reactDemoLoop // 只有预览用得上：真机上亮什么看手指，没有周期
	case core.IntentFollow:
		return 0 // 跟着点阵走，周期由点阵那一半给
	}
	return Loop(in)
}

// reactFade 是「按下才亮」松开后默认多久暗到底。
const reactFade = 400 * time.Millisecond

// 预览里没有手指可跟，放一段演示：依次敲这几个键。
var reactDemoKeys = []string{"t", "a", "l", "l", "y"}

const (
	reactDemoStep = 280 * time.Millisecond
	reactDemoHold = 120 * time.Millisecond
	reactDemoLoop = 2200 * time.Millisecond
)

// ReactFade 返回这个「按下才亮」效果松开后多久暗到底。
func ReactFade(in core.Intent) time.Duration { return pick(in.Period, reactFade) }

// WithPressed 给「按下才亮」的背光填上此刻按着哪些键；别的效果原样返回。
// 渲染循环和界面上的镜像都从这里过，两边看到的才一样。
// pressed 为 nil（这个进程没有按键监听）时填空表：真机上不能出现预览用的演示。
func WithPressed(look core.Look, pressed func(now time.Time, fade time.Duration) map[string]float64, now time.Time) core.Look {
	if look.Keys.Kind != core.IntentReactive {
		return look
	}
	var m map[string]float64
	if pressed != nil {
		m = pressed(now, ReactFade(look.Keys))
	}
	if m == nil {
		m = map[string]float64{}
	}
	look.Keys.Pressed = m
	return look
}

// reactive 画「按下才亮」：Pressed 里有的键按它的亮度亮，别的灭。
func reactive(in core.Intent, s device.Surface, elapsed time.Duration) device.Frame {
	f := device.Frame{W: len(s.Keys), H: 1, Pix: make([]core.RGB, len(s.Keys))}
	lit := in.Pressed
	if lit == nil {
		lit = reactDemo(elapsed, ReactFade(in))
	}
	for i, name := range s.Names {
		if v := lit[name]; i < len(f.Pix) && name != "" && v > 0 {
			f.Pix[i] = Scale(in.Color, math.Min(v, 1))
		}
	}
	return f
}

// reactDemo 算演示里此刻各个键多亮。
func reactDemo(elapsed, fade time.Duration) map[string]float64 {
	t := elapsed % reactDemoLoop
	out := map[string]float64{}
	for i, k := range reactDemoKeys {
		d := t - time.Duration(i)*reactDemoStep
		if d < 0 {
			continue
		}
		v := 0.0
		if d < reactDemoHold {
			v = 1
		} else if d-reactDemoHold < fade {
			v = 1 - float64(d-reactDemoHold)/float64(fade)
		}
		out[k] = max(out[k], v)
	}
	return out
}
