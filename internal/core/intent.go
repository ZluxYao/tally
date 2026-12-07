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
)

// PatternGrid 是图案的设计网格边长。
//
// 图案是用户一格一格点出来的，必须落在一个具体的网格上才画得了；
// 取 6 是因为目前唯一的屏就是 6x6，在它上面一格对一格、不失真。
// 别的尺寸的屏由渲染层按比例缩放。
const PatternGrid = 6

// CheckCells 是默认对号，顺序就是「画出来」的笔顺：短边往下，底部拐上来，
// 竖着往上走两格，再斜着挑到右上角。
//
// 这是用户在真机上挑定的形状，不是算出来的，别换成斜线公式——
// 中间那一竖斜线画不出来，而它正是这个对号看着「像手写」的原因。
var CheckCells = [][2]int{{0, 2}, {1, 3}, {2, 4}, {3, 4}, {3, 3}, {3, 2}, {4, 1}, {5, 0}}

// CrossCells 是默认叉号：两条对角线从角到角铺满整屏，先画左上到右下，再画右上到左下。
// 臂长拉满之后，中间交叉的那一团就不显眼了；缩在中间的版本看着像一个色块。
var CrossCells = [][2]int{
	{0, 0}, {1, 1}, {2, 2}, {3, 3}, {4, 4}, {5, 5},
	{5, 0}, {4, 1}, {3, 2}, {2, 3}, {1, 4}, {0, 5},
}

// ClaudeFrames 是 Claude 星芒的六帧，对应 Claude Code 在 macOS 上转的六个字符
// · ✢ ✳ ✶ ✻ ✽（取自它的 cli.js：先正着播一遍再倒着播一遍，每帧 120 毫秒）。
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

// Intent 是规则层的输出、渲染层的输入。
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
	// Text 只有支持文字的设备才会用到。
	Text string
}
