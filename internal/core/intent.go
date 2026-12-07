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
	// IntentPattern 按 Intent.Cells 的顺序一格一格点亮，画完停住。用户自己画的图案走这个。
	IntentPattern IntentKind = "pattern"
	// IntentClaude 是 Claude 的星芒：照 Claude Code「正在工作」那个星号，
	// 在六种星形之间来回切换。只有 Claude 在干活时默认用它。
	IntentClaude IntentKind = "claude"
	// IntentAnim 播放动画库里的一个逐帧动画，是哪一个看 Intent.Anim。
	IntentAnim IntentKind = "anim"
	// IntentFrames 播放 Intent.Frames 里带着的逐帧动画。点阵效果库里的条目都是它（进度条除外）：
	// 上面那些转圈、对号是旧的公式效果，进库时由 Bake 烤成帧，用户才能一格一格改。
	IntentFrames IntentKind = "frames"

	// 下面几种只在逐键背光上有意义，见 ADR 0005。画在点阵上时按不显示处理。

	// IntentSweep 是流光：一道光从左扫到右，循环。
	IntentSweep IntentKind = "sweep"
	// IntentFill 从左往右铺满，铺完之后缓慢呼吸。
	IntentFill IntentKind = "fill"
	// IntentBurst 从中间向两侧炸开，铺完之后缓慢呼吸。
	IntentBurst IntentKind = "burst"
	// IntentWave 是明暗波：整板同一个颜色，亮度像波浪一样横向流动。
	IntentWave IntentKind = "wave"
	// IntentRainbow 是彩虹：色相横向铺开并流动，不用 Intent.Color。
	IntentRainbow IntentKind = "rainbow"
	// IntentFollow 跟随点阵：把点阵那一帧按按键的物理位置铺到键盘上，不用 Intent.Color。
	IntentFollow IntentKind = "follow"
	// IntentPick 自己选键：按 Intent.Steps 一步一步点亮列到的键。背光版的逐帧动画。
	IntentPick IntentKind = "pick"
	// IntentReactive 按下才亮：哪个键按着哪个键亮，松开后在 Period 时间里暗下去（0 用默认值）。
	// 按着哪些键是运行时的事，由上层每一帧填进 Intent.Pressed。
	IntentReactive IntentKind = "react"
)

// PatternGrid 是图案的设计网格边长。
//
// 图案是用户一格一格点出来的，必须落在一个具体的网格上才画得了；
// 取 6 是因为目前唯一的屏就是 6x6，在它上面一格对一格、不失真。
// 别的尺寸的屏由渲染层按比例缩放。
const PatternGrid = 6

// CheckCells 是默认对号，顺序就是「画出来」的笔顺：短边往下两格，拐过来一条斜线挑到右上角。
//
// 以前的版本中间多一竖（拐上来之后先竖着走两格再斜出去），当时是用户在真机上挑的，
// 理由是「像手写」。后来用户看着它觉得不像对号，改成了现在这条干净的斜线。
// 6×6 上能认出来的对号基本只有这一种画法，别再往里加笔画。
var CheckCells = [][2]int{{0, 3}, {1, 4}, {2, 3}, {3, 2}, {4, 1}, {5, 0}}

// CrossCells 是默认叉号：两条对角线从角到角铺满整屏，先画左上到右下，再画右上到左下。
// 臂长拉满之后，中间交叉的那一团就不显眼了；缩在中间的版本看着像一个色块。
var CrossCells = [][2]int{
	{0, 0}, {1, 1}, {2, 2}, {3, 3}, {4, 4}, {5, 5},
	{5, 0}, {4, 1}, {3, 2}, {2, 3}, {1, 4}, {0, 5},
}

// ClaudeFrames 是星芒的六帧，在 6×6 上手点，每帧一种星形
// （先正着播一遍再倒着播一遍，每帧 120 毫秒）。
//
// 每帧是换一种形状，不是越长越大：第一版做成了「从一点长到撑满」，
// 用户看了说那是光往外射，不是官方那个动画。
// 6x6 上中心是 2x2 的一团，射线都成对加粗，否则左右不对称。
var ClaudeFrames = [][][2]int{
	// · 中心一团
	{{2, 2}, {3, 2}, {2, 3}, {3, 3}},
	// ✢ 短十字
	{{2, 2}, {3, 2}, {2, 3}, {3, 3},
		{2, 1}, {3, 1}, {2, 4}, {3, 4}, {1, 2}, {1, 3}, {4, 2}, {4, 3}},
	// ✳ 八根细辐条：斜向连到角，正向是边上断开的短头
	{{2, 2}, {3, 2}, {2, 3}, {3, 3},
		{1, 1}, {0, 0}, {4, 1}, {5, 0}, {1, 4}, {0, 5}, {4, 4}, {5, 5},
		{2, 0}, {3, 0}, {2, 5}, {3, 5}, {0, 2}, {0, 3}, {5, 2}, {5, 3}},
	// ✶ 六角星：上下两个尖，左右各斜出两个尖
	{{2, 2}, {3, 2}, {2, 3}, {3, 3},
		{2, 1}, {3, 1}, {2, 0}, {3, 0}, {2, 4}, {3, 4}, {2, 5}, {3, 5},
		{1, 2}, {0, 1}, {4, 2}, {5, 1}, {1, 3}, {0, 4}, {4, 3}, {5, 4}},
	// ✻ 八瓣、中心空心：四片粗花瓣加四个角
	{{2, 0}, {3, 0}, {2, 1}, {3, 1}, {2, 4}, {3, 4}, {2, 5}, {3, 5},
		{0, 2}, {0, 3}, {1, 2}, {1, 3}, {4, 2}, {4, 3}, {5, 2}, {5, 3},
		{0, 0}, {5, 0}, {0, 5}, {5, 5}},
	// ✽ 最粗的八瓣：实心十字加两条对角线
	{{2, 2}, {3, 2}, {2, 3}, {3, 3},
		{2, 1}, {3, 1}, {2, 4}, {3, 4}, {1, 2}, {1, 3}, {4, 2}, {4, 3},
		{1, 1}, {4, 1}, {1, 4}, {4, 4},
		{2, 0}, {3, 0}, {2, 5}, {3, 5}, {0, 2}, {0, 3}, {5, 2}, {5, 3},
		{0, 0}, {5, 0}, {0, 5}, {5, 5}},
}

// RGB 是一个颜色。
type RGB struct {
	R, G, B uint8
}

// Look 是一把键盘此刻的样子：点阵屏上画什么、按键背光上画什么。
//
// 规则层输出它，渲染层按面的种类各取一个。两个面分开给而不是共用一个 Intent，
// 是为了让「点阵转圈、背光彩虹」这种组合成立；想要两边协调就给同一个颜色，
// 或者让背光用 IntentFollow。
type Look struct {
	Matrix Intent
	Keys   Intent
}

// Intent 是一个面上要画的东西，规则层的输出、渲染层的输入。
//
// 故意不含任何分辨率信息：6x6 点阵、OLED、单颗 RGB 灯拿到的都是同一个 Intent，
// 各自按自己的能力栅格化。否则第一个接入的设备尺寸会把所有动画锁死。
type Intent struct {
	// Blink 表示有其它任务尚待完成，周期性闪烁当前图案。
	Blink bool
	// Kind 是要呈现的东西。
	Kind IntentKind
	// Color 是主色。设备只能单色或只能亮灭时由渲染层降级处理。
	Color RGB
	// Progress 仅 IntentProgress 有意义，取值 0..1。
	Progress float64
	// Period 是动画周期，为 0 表示用渲染层的默认值。
	Period time.Duration
	// Cells 是图案在 PatternGrid 网格上的格子 {x, y}，顺序就是点亮的顺序。
	// 只有 IntentPattern 用它。和别的 Intent 共享底层数组，谁都不许就地改。
	Cells [][2]int
	// Anim 是动画库里的动画 ID，只有 IntentAnim 用它。
	Anim string
	// Frames 是逐帧动画的各帧，只有 IntentFrames 用它：每帧是 PatternGrid 网格上的亮度，
	// 行优先，0 是灭、255 是最亮，乘到 Color 上。共享底层数组，谁都不许就地改。
	Frames [][]uint8
	// FrameDur 是每帧（IntentFrames）或每一步（IntentPick）停留多久，0 表示用默认值。
	FrameDur time.Duration
	// Once 表示逐帧动画只播一遍、停在最后一帧，否则循环。
	Once bool
	// Steps 是「自己选键」的各步，每步是要点亮的键的 id（键盘文件里的 id，例如 "esc"、"w"）。
	// 只有一步就是常亮。用键的 id 而不是灯号：灯号是某一把键盘的走线顺序，
	// 换一把键盘就不是同一个键了。共享底层数组，谁都不许就地改。
	Steps [][]string
	// Reverse 把按位置算的背光效果反过来：流光从右往左，炸开变成从两边往中间收。
	Reverse bool
	// Width 是按位置算的背光效果的宽度，占整板宽度的比例：流光是光头多宽，
	// 明暗波和彩虹是一个波长多宽。0 表示用默认值。
	Width float64
	// Pressed 是此刻各个键该多亮（键的 id → 0..1），只有 IntentReactive 用它。
	// 和 Progress 一样是运行时数据，不在规则里：渲染循环每一帧现填。
	// nil 表示没人填（界面上的预览），渲染层这时放一段演示；真的没键按着要填空表而不是 nil。
	Pressed map[string]float64
	// Text 只有支持文字的设备才会用到。
	Text string
}
