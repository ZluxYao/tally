// Package rules 把聚合状态映射成渲染意图。
//
// 这一层是 source 和 sink 解耦的另一半：source 说「在忙」，
// 这里决定「在忙」长什么样。用户想把 busy 改成紫色呼吸，只动这里。
//
// 模型见 ADR 0005：三个库（点阵效果、背光效果、场景）加一张有序的事件表。
package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ZluxYao/tally/internal/core"
)

// 预设配色。蓝色转圈、绿色对号沿用前身项目，那套配色在真机上看过，辨识度没问题。
var (
	colorBusy    = core.RGB{R: 0x00, G: 0x8c, B: 0xff} // 亮蓝
	colorWaiting = core.RGB{R: 0xff, G: 0xa0, B: 0x00} // 琥珀
	colorDone    = core.RGB{R: 0x00, G: 0xff, B: 0x78} // 绿
	colorFailed  = core.RGB{R: 0xff, G: 0x28, B: 0x28} // 红
	// Claude 的品牌色是 #d97757，偏粉；LED 上淡色会发白，这里取更饱和的同色相
	colorClaude = core.RGB{R: 0xff, G: 0x60, B: 0x30}
)

// kindBusyClaude 是旧规则文件里的「在忙的只有 Claude」。
// 现在它只是事件表里带来源的一条，这个名字只在迁移旧文件时还认。
const kindBusyClaude core.Kind = "busy_claude"

// claudeSources 是算作 Claude 的来源 id：Claude Code 的 hook 和 Claude 桌面联动。
var claudeSources = []string{"claude-code", "claude"}

// Kinds 是事件里可以选的状态，顺序就是界面上的排列顺序。
//
// 不含 idle：空闲永远是不显示。让它可配置只会多出一种
// 「我把空闲配成了常亮，然后以为程序卡在某个状态上」的困惑。
var Kinds = []core.Kind{
	core.KindBusy, core.KindWaiting, core.KindDone, core.KindFailed, core.KindProgress,
}

// MatrixEffects 是点阵效果库里条目的种类：逐帧动画，和进度条。
//
// 进度条是唯一的例外：它画多长取决于运行时的进度，没法预先画成帧。
// 别的以前都是写死的公式效果，用户只能改颜色和速度；现在一律是帧，能一格一格改。
var MatrixEffects = []core.IntentKind{core.IntentFrames, core.IntentProgress}

// matrixInput 是解析点阵效果时认的写法：现在的两种，加上旧文件里的公式效果。
// 旧的读进来就由 core.Bake 烤成帧，之后存下去的只有上面两种。
var matrixInput = []core.IntentKind{
	core.IntentFrames, core.IntentProgress,
	core.IntentSpinner, core.IntentClaude, core.IntentAnim, core.IntentBreathe, core.IntentCheck, core.IntentCross,
	core.IntentPattern, core.IntentSolid, core.IntentOff,
}

// KeysEffects 是背光效果库里可选的效果，顺序就是界面上的排列顺序。
var KeysEffects = []core.IntentKind{
	core.IntentSweep, core.IntentFill, core.IntentBurst, core.IntentBreathe, core.IntentWave, core.IntentRainbow,
	core.IntentFollow, core.IntentPick, core.IntentReactive, core.IntentProgress, core.IntentSolid, core.IntentOff,
}

const (
	// maxPeriod 是动画周期的上限。再慢就看不出它在动了，多半是填错了单位。
	maxPeriod = time.Minute
	// maxItems 是每个库和事件表的条数上限。不是功能限制，是防止一个写坏的文件把界面拖死。
	maxItems = 200
	// maxName 是名字的长度上限（按字符算）。
	maxName = 60
	// maxSources 是一条事件最多列几个来源。
	maxSources = 16
)

// idPattern 是库里每一项的 id：会出现在 JSON 引用和 URL 里，所以只收最保守的字符。
var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// Effect 是库里的一个效果：点阵库和背光库的条目都是它。
type Effect struct {
	// ID 是稳定的引用名，场景靠它指过来。
	ID string
	// Name 是给人看的名字，随便改。
	Name string
	// Intent 是这个效果画什么。Progress 和 Blink 是运行时数据，这里永远是零值。
	Intent core.Intent
}

// Scene 是一个场景：一个点阵效果加一个背光效果，任一个可以为空（那一面不显示）。
type Scene struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Matrix string `json:"matrix"`
	Keys   string `json:"keys"`
}

// Event 是事件表里的一条：来源 + 状态 → 场景。
type Event struct {
	// Sources 为空表示任意来源；否则要求造成这个状态的事件**全部**来自这些来源。
	Sources []string  `json:"sources"`
	Kind    core.Kind `json:"kind"`
	Scene   string    `json:"scene"`
}

// Set 是一整套灯效：三个库加事件表。
//
// 仍然不做条件表达式、不做可视化规则引擎。规则引擎是个无底洞，
// 这一版只比「状态 → 效果」多了「来源」一个维度。
type Set struct {
	Matrix []Effect
	Keys   []Effect
	Scenes []Scene
	// Events 是有序的，从上往下第一条匹配的生效。
	Events []Event
	// Idle 是默认场景的 id：没有一条事件对得上时（最常见的是空闲）显示它，空串表示不显示。
	Idle string
	// Seeded 记着这一套已经补到第几批内置预设了，见 Seed。
	Seeded int
}

// builtinLevel 是当前的内置预设批次。第 1 批是旧的六个状态，第 2 批加了问号、声波、扫描。
// 以后再加内置预设就加一批，老用户的库里会自动多出来，他们删掉的不会再回来。
const builtinLevel = 4

// questionCells 是问号，顺序就是笔顺：从左上的钩起笔，绕过顶，斜着收到中间，最后点一点。
var questionCells = [][2]int{{1, 1}, {1, 0}, {2, 0}, {3, 0}, {4, 0}, {4, 1}, {3, 2}, {2, 3}, {2, 5}}

// colorScan 是扫描用的紫色。
var colorScan = core.RGB{R: 0xa0, G: 0x50, B: 0xff}

// colorIdle、colorIdleKeys 是待机用的颜色。背光那个故意很暗：
// 待机是一直亮着的，背光的亮度又不跟亮度滑块走，太亮了晃眼。
var (
	colorIdle     = core.RGB{R: 0x78, G: 0xb4, B: 0xff}
	colorIdleKeys = core.RGB{R: 0x10, G: 0x30, B: 0x50}
)

// idleFrames 是待机的点阵动画：中间四格慢慢地明暗，像一颗待机指示灯。
// 不灭到底也不亮到头：它要的是「还开着」，不是引人注意。
func idleFrames() core.Intent {
	const n = 16
	in := core.Intent{Kind: core.IntentFrames, Color: colorIdle, FrameDur: 150 * time.Millisecond}
	for i := 0; i < n; i++ {
		// 16 档里的第 2 到第 9 档
		v := uint8(math.Round(2+7*(0.5-0.5*math.Cos(2*math.Pi*float64(i)/n)))) * 17
		g := make([]uint8, core.PatternGrid*core.PatternGrid)
		for _, c := range [][2]int{{2, 2}, {3, 2}, {2, 3}, {3, 3}} {
			g[c[1]*core.PatternGrid+c[0]] = v
		}
		in.Frames = append(in.Frames, g)
	}
	return in
}

// Seed 把这一套还没见过的内置预设补进库里。
//
// 为什么不是每次加载都把缺的内置项补回来：那样用户删掉一个内置预设，重启它又回来了。
// 所以按批次记：只补比 Seeded 新的批次，补过就不再管。同 id 已经存在的不动（用户可能改过）。
// 只往三个库里加，不加事件——新预设要不要用、给哪个来源用，是用户的事。
func (s *Set) Seed() {
	if s.Seeded >= builtinLevel {
		return
	}
	type extra struct {
		level      int
		slug, name string
		matrix     core.Intent
		keys       core.Intent
	}
	extras := []extra{
		{2, "question", "问号",
			core.Intent{Kind: core.IntentPattern, Color: colorWaiting, Cells: questionCells},
			core.Intent{Kind: core.IntentBreathe, Color: colorWaiting}},
		{2, "wave", "声波",
			core.Intent{Kind: core.IntentAnim, Anim: "wave_bars", Color: colorDone},
			core.Intent{Kind: core.IntentWave, Color: colorDone}},
		{2, "scan", "扫描",
			core.Intent{Kind: core.IntentAnim, Anim: "scan_line", Color: colorScan},
			core.Intent{Kind: core.IntentSweep, Color: colorScan}},
		// 待机：给「默认场景」用的。只进库，不替用户设成默认——什么都没触发时要不要亮，是用户的事
		{3, "idle", "待机", idleFrames(),
			core.Intent{Kind: core.IntentBreathe, Color: colorIdleKeys, Period: 5 * time.Second}},
		// 按下才亮：点阵那一半留空（熄灭），所以没有 m-press。同样只进库，用不用是用户的事
		{4, "press", "按下才亮", core.Intent{},
			core.Intent{Kind: core.IntentReactive, Color: core.RGB{R: 0xff, G: 0xff, B: 0xff}}},
	}
	for _, e := range extras {
		if e.level <= s.Seeded {
			continue
		}
		m, k, sc := "m-"+e.slug, "k-"+e.slug, "s-"+e.slug
		if e.matrix.Kind == "" {
			m = "" // 这一组没有点阵效果，场景里点阵熄灭
		} else if _, ok := find(s.Matrix, m); !ok {
			s.Matrix = append(s.Matrix, Effect{ID: m, Name: e.name, Intent: core.Bake(e.matrix)})
		}
		if _, ok := find(s.Keys, k); !ok {
			s.Keys = append(s.Keys, Effect{ID: k, Name: e.name, Intent: e.keys})
		}
		if !slices.ContainsFunc(s.Scenes, func(x Scene) bool { return x.ID == sc }) {
			s.Scenes = append(s.Scenes, Scene{ID: sc, Name: e.name, Matrix: m, Keys: k})
		}
	}
	s.Seeded = builtinLevel
}

// legacy 是旧模型里的状态，按原来界面上的顺序。迁移和开箱预设都从它出发。
var legacy = []struct {
	kind core.Kind
	slug string
	name string
}{
	{core.KindBusy, "busy", "正在干活"},
	{kindBusyClaude, "busy-claude", "只有 Claude 在干活"},
	{core.KindWaiting, "waiting", "等你回话"},
	{core.KindDone, "done", "干完了"},
	{core.KindFailed, "failed", "出错了"},
	{core.KindProgress, "progress", "进行中"},
}

func legacyDefault() map[core.Kind]core.Intent {
	return map[core.Kind]core.Intent{
		core.KindBusy: {Kind: core.IntentSpinner, Color: colorBusy},
		// 用户看过各个版本后挑的是「书写」这一个：星芒的射线一直在伸缩，最像在干活
		kindBusyClaude:    {Kind: core.IntentAnim, Anim: "spark_writing", Color: colorClaude},
		core.KindWaiting:  {Kind: core.IntentBreathe, Color: colorWaiting},
		core.KindDone:     {Kind: core.IntentCheck, Color: colorDone},
		core.KindFailed:   {Kind: core.IntentCross, Color: colorFailed},
		core.KindProgress: {Kind: core.IntentProgress, Color: colorBusy},
	}
}

// keysFor 给一个点阵效果配上旧版本里它在背光上的画法，迁移之后键盘上看到的和以前一样。
func keysFor(in core.Intent) core.Intent {
	out := core.Intent{Color: in.Color, Period: in.Period}
	switch in.Kind {
	case core.IntentSpinner, core.IntentClaude, core.IntentAnim:
		out.Kind = core.IntentSweep
	case core.IntentCheck, core.IntentPattern:
		out.Kind = core.IntentFill
	case core.IntentCross:
		out.Kind = core.IntentBurst
	case core.IntentBreathe, core.IntentProgress, core.IntentSolid:
		out.Kind = in.Kind
	default:
		out.Kind = core.IntentOff
	}
	return out
}

// migrate 把旧的「状态 → 效果」表变成三个库加事件表。
//
// 「只有 Claude」排在事件表最前：第一条匹配的生效，它比不挑来源的 busy 更具体。
func migrate(old map[core.Kind]core.Intent) Set {
	var s Set
	var first, rest []Event
	for _, l := range legacy {
		in, ok := old[l.kind]
		if !ok || in.Kind == "" {
			in = core.Intent{Kind: core.IntentOff}
		}
		s.Matrix = append(s.Matrix, Effect{ID: "m-" + l.slug, Name: l.name, Intent: core.Bake(in)})
		s.Keys = append(s.Keys, Effect{ID: "k-" + l.slug, Name: l.name, Intent: keysFor(in)})
		s.Scenes = append(s.Scenes, Scene{ID: "s-" + l.slug, Name: l.name, Matrix: "m-" + l.slug, Keys: "k-" + l.slug})
		if l.kind == kindBusyClaude {
			first = append(first, Event{Sources: slices.Clone(claudeSources), Kind: core.KindBusy, Scene: "s-" + l.slug})
		} else {
			rest = append(rest, Event{Sources: []string{}, Kind: l.kind, Scene: "s-" + l.slug})
		}
	}
	s.Events = append(first, rest...)
	s.Seeded = 1
	s.Seed()
	return s
}

// Default 返回开箱预设。它就是旧预设迁移之后的样子，两条路径不会各长各的。
func Default() Set { return migrate(legacyDefault()) }

func find(lib []Effect, id string) (core.Intent, bool) {
	for _, e := range lib {
		if e.ID == id {
			return e.Intent, true
		}
	}
	return core.Intent{Kind: core.IntentOff}, false
}

// MatrixLook 返回只演示一个点阵效果时的样子，id 不存在时 ok 为假。
func (s Set) MatrixLook(id string) (core.Look, bool) {
	in, ok := find(s.Matrix, id)
	return core.Look{Matrix: in, Keys: core.Intent{Kind: core.IntentOff}}, ok
}

// KeysLook 返回只演示一个背光效果时的样子，id 不存在时 ok 为假。
func (s Set) KeysLook(id string) (core.Look, bool) {
	in, ok := find(s.Keys, id)
	return core.Look{Matrix: core.Intent{Kind: core.IntentOff}, Keys: in}, ok
}

// SceneLook 返回一个场景的样子，id 不存在时 ok 为假。
func (s Set) SceneLook(id string) (core.Look, bool) {
	for _, sc := range s.Scenes {
		if sc.ID != id {
			continue
		}
		// 引用为空或者指空了都按不显示处理；校验保证了落盘的不会指空
		m, _ := find(s.Matrix, sc.Matrix)
		k, _ := find(s.Keys, sc.Keys)
		return core.Look{Matrix: m, Keys: k}, true
	}
	return offLook(), false
}

func offLook() core.Look {
	return core.Look{Matrix: core.Intent{Kind: core.IntentOff}, Keys: core.Intent{Kind: core.IntentOff}}
}

// Look 算出某个聚合状态该显示什么：事件表从上往下第一条匹配的。
func (s Set) Look(a core.Aggregate) core.Look {
	for _, e := range s.Events {
		if e.Kind != a.Kind || !onlyFrom(e.Sources, a) {
			continue
		}
		look, _ := s.SceneLook(e.Scene)
		return live(look, a)
	}
	// 没有事件对得上：用默认场景，没设就不显示
	if s.Idle != "" {
		if look, ok := s.SceneLook(s.Idle); ok {
			return live(look, a)
		}
	}
	return offLook()
}

// live 把运行时数据填进去：进度和「还有别的没干完」不在库里写死。
func live(l core.Look, a core.Aggregate) core.Look {
	blink := a.Unread > 0 && a.Outstanding > 0
	l.Matrix.Progress, l.Matrix.Blink = a.Progress, blink
	l.Keys.Progress, l.Keys.Blink = a.Progress, blink
	return l
}

// onlyFrom 报告造成当前主状态的事件是不是全都来自 sources。sources 为空表示不挑。
//
// 是「全部来自」而不是「包含」：Claude 和 Codex 同时在跑时该显示通用的那个，
// 而不是事件表里谁排在前面显示谁的。
//
// 主状态是 busy / progress 时两种事件都算「在干活」：别家刚干完（done）
// 不妨碍「现在只有 Claude 在跑」，但别家在跑进度条就妨碍。
func onlyFrom(sources []string, a core.Aggregate) bool {
	if len(sources) == 0 {
		return true
	}
	working := func(k core.Kind) bool { return k == core.KindBusy || k == core.KindProgress }
	any := false
	for _, e := range a.Events {
		if e.Kind != a.Kind && !(working(e.Kind) && working(a.Kind)) {
			continue
		}
		if !slices.Contains(sources, e.Source) {
			return false
		}
		any = true
	}
	return any
}

// item 是一个效果落盘和过 HTTP 时的形状。旧文件里每个状态的值也是它（不带 id 和 name）。
//
// 单独定义而不是给 core.Intent 加 json tag：颜色写成 #rrggbb、周期写成毫秒，
// 用户会手工改这个文件，{"R":0,"G":140,"B":255} 和一串纳秒整数没人想手写。
type item struct {
	ID       string   `json:"id,omitempty"`
	Name     string   `json:"name,omitempty"`
	Effect   string   `json:"effect"`
	Color    string   `json:"color"`
	PeriodMs int64    `json:"period_ms,omitempty"`
	Cells    [][2]int `json:"cells,omitempty"`
	// Anim 只有效果是 anim 时才有，值是动画库里的 ID。
	Anim string `json:"anim,omitempty"`
	// Frames 只有逐帧动画有：每帧六组十六进制数字，一组一行、一位一格，0 是灭、f 是最亮。
	Frames []string `json:"frames,omitempty"`
	// FrameMs 是每帧（逐帧动画）或每步（自己选键）多少毫秒。
	FrameMs int64 `json:"frame_ms,omitempty"`
	Once    bool  `json:"once,omitempty"`
	// Steps 只有背光的「自己选键」有，每步是一批键的 id。
	Steps [][]string `json:"steps,omitempty"`
	// Lit 是 Steps 之前的写法（只有一步），只读不写。
	Lit     []string `json:"lit,omitempty"`
	Reverse bool     `json:"reverse,omitempty"`
	Width   float64  `json:"width,omitempty"`
}

// MarshalJSON 把一个效果写成库里一项的形状。
func (e Effect) MarshalJSON() ([]byte, error) { return json.Marshal(toItem(e)) }

// encodeFrame 把一帧亮度写成六组十六进制数字。
func encodeFrame(g []uint8) string {
	var b strings.Builder
	for i, v := range g {
		if i > 0 && i%core.PatternGrid == 0 {
			b.WriteByte(' ')
		}
		b.WriteByte("0123456789abcdef"[(int(v)+8)/17])
	}
	return b.String()
}

// decodeFrame 是 encodeFrame 的反操作，空格可有可无。
func decodeFrame(s string) ([]uint8, error) {
	g := make([]uint8, 0, core.PatternGrid*core.PatternGrid)
	for _, c := range s {
		switch {
		case c == ' ':
		case c >= '0' && c <= '9':
			g = append(g, uint8(c-'0')*17)
		case c >= 'a' && c <= 'f':
			g = append(g, uint8(c-'a'+10)*17)
		default:
			return nil, fmt.Errorf("帧里有不认识的字符 %q，只能是 0-9 和 a-f", c)
		}
	}
	if len(g) != core.PatternGrid*core.PatternGrid {
		return nil, fmt.Errorf("一帧要正好 %d 格，这一帧有 %d 格", core.PatternGrid*core.PatternGrid, len(g))
	}
	return g, nil
}

// Template 是新建点阵效果时可以拿来当起点的一段动画。
type Template struct {
	Name   string `json:"name"`
	Effect Effect `json:"effect"`
}

// MatrixTemplates 返回新建点阵效果时的模板：以前那些写死的效果和动画库里的动画，
// 都烤成了帧。它们不占用户的库，挑一个新建出来就是自己的，随便改。
func MatrixTemplates() []Template {
	one := func(name string, in core.Intent) Template {
		return Template{Name: name, Effect: Effect{Name: name, Intent: core.Bake(in)}}
	}
	out := []Template{
		one("转圈", core.Intent{Kind: core.IntentSpinner, Color: colorBusy}),
		one("呼吸", core.Intent{Kind: core.IntentBreathe, Color: colorWaiting}),
		one("对号", core.Intent{Kind: core.IntentCheck, Color: colorDone}),
		one("叉号", core.Intent{Kind: core.IntentCross, Color: colorFailed}),
		one("问号", core.Intent{Kind: core.IntentPattern, Color: colorWaiting, Cells: questionCells}),
		one("星号", core.Intent{Kind: core.IntentClaude, Color: colorClaude}),
		one("常亮", core.Intent{Kind: core.IntentSolid, Color: colorBusy}),
	}
	for _, a := range core.Anims {
		out = append(out, one(a.Name, core.Intent{Kind: core.IntentAnim, Anim: a.ID, Color: colorClaude}))
	}
	return append(out, Template{Name: "进度条", Effect: Effect{Name: "进度条", Intent: core.Intent{Kind: core.IntentProgress, Color: colorBusy}}})
}

// MatrixPresets 返回内置点阵效果出厂时的样子，键是 id。改坏了靠它恢复。
func MatrixPresets() map[string]Effect {
	out := map[string]Effect{}
	for _, e := range Default().Matrix {
		out[e.ID] = e
	}
	return out
}

// doc 是新格式的文件。
type doc struct {
	Version int     `json:"version"`
	Matrix  []item  `json:"matrix"`
	Keys    []item  `json:"keys"`
	Scenes  []Scene `json:"scenes"`
	Events  []Event `json:"events"`
	Idle    string  `json:"idle"`
	// Builtins 是 Set.Seeded。旧文件里没有，按第 1 批算。
	Builtins int `json:"builtins,omitempty"`
}

func toItem(e Effect) item {
	in := e.Intent
	if in.Kind == "" {
		in.Kind = core.IntentOff
	}
	out := item{
		ID: e.ID, Name: e.Name,
		Effect:   string(in.Kind),
		Color:    fmt.Sprintf("#%02x%02x%02x", in.Color.R, in.Color.G, in.Color.B),
		PeriodMs: in.Period.Milliseconds(),
		Cells:    in.Cells,
		Anim:     in.Anim,
		Once:     in.Once,
		Steps:    in.Steps,
		Reverse:  in.Reverse,
		Width:    in.Width,
	}
	for _, g := range in.Frames {
		out.Frames = append(out.Frames, encodeFrame(g))
	}
	if in.Kind == core.IntentFrames || in.Kind == core.IntentPick {
		out.FrameMs = in.FrameDur.Milliseconds()
	}
	return out
}

// MarshalJSON 写成 ADR 0005 里的新格式。
func (s Set) MarshalJSON() ([]byte, error) {
	d := doc{Version: 2, Matrix: []item{}, Keys: []item{}, Scenes: []Scene{}, Events: []Event{}, Idle: s.Idle, Builtins: s.Seeded}
	for _, e := range s.Matrix {
		d.Matrix = append(d.Matrix, toItem(e))
	}
	for _, e := range s.Keys {
		d.Keys = append(d.Keys, toItem(e))
	}
	d.Scenes = append(d.Scenes, s.Scenes...)
	for _, e := range s.Events {
		if e.Sources == nil {
			e.Sources = []string{}
		}
		d.Events = append(d.Events, e)
	}
	return json.Marshal(d)
}

// UnmarshalJSON 解析灯效。认两种格式：新格式，和旧的 {"busy": {...}} 表（自动迁移）。
func (s *Set) UnmarshalJSON(data []byte) error {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return fmt.Errorf("灯效不是合法的 JSON: %w", err)
	}
	isNew := false
	for _, k := range []string{"version", "matrix", "keys", "scenes", "events"} {
		if _, ok := top[k]; ok {
			isNew = true
		}
	}
	if !isNew {
		return s.unmarshalLegacy(top)
	}

	var d doc
	if err := json.Unmarshal(data, &d); err != nil {
		return fmt.Errorf("灯效的格式不对: %w", err)
	}
	var out Set
	var err error
	if out.Matrix, err = parseLib(d.Matrix, matrixInput, "点阵效果", core.Bake); err != nil {
		return err
	}
	if out.Keys, err = parseLib(d.Keys, KeysEffects, "背光效果", nil); err != nil {
		return err
	}
	out.Scenes, out.Events, out.Idle = d.Scenes, d.Events, d.Idle
	// 这里只记批次，不补内置预设：界面每次保存也走这里，在这儿补的话删掉的又会回来。
	// 补是加载配置文件时的事，见 config.LoadRules
	out.Seeded = max(d.Builtins, 1)
	if err := out.check(); err != nil {
		return err
	}
	*s = out
	return nil
}

// unmarshalLegacy 读旧格式。JSON 里没出现的状态保持预设值：
// 老文件里可能缺后来才加的状态，不能因此让它什么都不显示。
func (s *Set) unmarshalLegacy(top map[string]json.RawMessage) error {
	old := legacyDefault()
	for name, raw := range top {
		kind := core.Kind(name)
		if _, ok := old[kind]; !ok {
			return fmt.Errorf("不认识的状态 %q", name)
		}
		var it item
		if err := json.Unmarshal(raw, &it); err != nil {
			return fmt.Errorf("状态 %s 的格式不对: %w", name, err)
		}
		in, err := parseIntent(it, matrixInput)
		if err != nil {
			return fmt.Errorf("状态 %s：%w", name, err)
		}
		old[kind] = in
	}
	*s = migrate(old)
	return nil
}

func parseLib(items []item, allowed []core.IntentKind, what string, fix func(core.Intent) core.Intent) ([]Effect, error) {
	if len(items) > maxItems {
		return nil, fmt.Errorf("%s太多了，最多 %d 个", what, maxItems)
	}
	out := make([]Effect, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		name, err := checkIDName(it.ID, it.Name, what)
		if err != nil {
			return nil, err
		}
		if seen[it.ID] {
			return nil, fmt.Errorf("%s里 id %q 出现了两次", what, it.ID)
		}
		seen[it.ID] = true
		in, err := parseIntent(it, allowed)
		if err != nil {
			return nil, fmt.Errorf("%s「%s」：%w", what, name, err)
		}
		if fix != nil {
			in = fix(in)
		}
		out = append(out, Effect{ID: it.ID, Name: name, Intent: in})
	}
	return out, nil
}

func checkIDName(id, name, what string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", fmt.Errorf("%s的 id %q 不对，只能用小写字母、数字和连字符，最长 40 个字符", what, id)
	}
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > maxName {
		return "", fmt.Errorf("%s %s 的名字要在 1 到 %d 个字之间", what, id, maxName)
	}
	return name, nil
}

// ParseMatrix 解析并校验一个点阵效果（不看 id 和 name），给预览用。
func ParseMatrix(raw []byte) (core.Intent, error) {
	in, err := parseRaw(raw, matrixInput)
	return core.Bake(in), err
}

// ParseKeys 解析并校验一个背光效果（不看 id 和 name），给预览用。
func ParseKeys(raw []byte) (core.Intent, error) { return parseRaw(raw, KeysEffects) }

func parseRaw(raw []byte, allowed []core.IntentKind) (core.Intent, error) {
	var it item
	if err := json.Unmarshal(raw, &it); err != nil {
		return core.Intent{}, fmt.Errorf("效果不是合法的 JSON: %w", err)
	}
	return parseIntent(it, allowed)
}

func parseIntent(it item, allowed []core.IntentKind) (core.Intent, error) {
	effect := core.IntentKind(it.Effect)
	if !slices.Contains(allowed, effect) {
		return core.Intent{}, fmt.Errorf("效果 %q 不存在，可选的是 %v", it.Effect, allowed)
	}
	// 彩虹、跟随点阵这些效果不用颜色，界面可能干脆不带；空的按黑色收下
	var color core.RGB
	if it.Color != "" {
		var err error
		if color, err = parseColor(it.Color); err != nil {
			return core.Intent{}, fmt.Errorf("颜色不对: %w", err)
		}
	}
	period := time.Duration(it.PeriodMs) * time.Millisecond
	if period < 0 || period > maxPeriod {
		return core.Intent{}, fmt.Errorf("动画周期 %d 毫秒超出范围，要在 0 到 %d 之间（0 表示用默认速度）",
			it.PeriodMs, maxPeriod.Milliseconds())
	}
	cells, err := checkCells(effect, it.Cells)
	if err != nil {
		return core.Intent{}, fmt.Errorf("图案不对: %w", err)
	}
	out := core.Intent{Kind: effect, Color: color, Period: period, Cells: cells}
	// 别的效果带了 anim、frames、steps 就丢掉，理由和 cells 一样：界面切换效果时可能顺手带过来
	dur := time.Duration(it.FrameMs) * time.Millisecond
	if dur != 0 && (dur < core.MinFrameDur || dur > core.MaxFrameDur) {
		return core.Intent{}, fmt.Errorf("每帧 %d 毫秒超出范围，要在 %d 到 %d 之间",
			it.FrameMs, core.MinFrameDur.Milliseconds(), core.MaxFrameDur.Milliseconds())
	}
	if dur == 0 {
		dur = core.DefaultFrameDur
	}
	switch effect {
	case core.IntentAnim:
		if _, ok := core.FindAnim(it.Anim); !ok {
			return core.Intent{}, fmt.Errorf("选的动画 %q 不在动画库里，可选的是 %v", it.Anim, animIDs())
		}
		out.Anim = it.Anim

	case core.IntentFrames:
		if len(it.Frames) == 0 || len(it.Frames) > core.MaxFrames {
			return core.Intent{}, fmt.Errorf("逐帧动画要有 1 到 %d 帧", core.MaxFrames)
		}
		for i, s := range it.Frames {
			g, err := decodeFrame(s)
			if err != nil {
				return core.Intent{}, fmt.Errorf("第 %d 帧不对: %w", i+1, err)
			}
			out.Frames = append(out.Frames, g)
		}
		out.FrameDur, out.Once, out.Period = dur, it.Once, 0

	case core.IntentPick:
		steps := it.Steps
		if len(steps) == 0 && len(it.Lit) > 0 {
			steps = [][]string{it.Lit}
		}
		if len(steps) == 0 || len(steps) > core.MaxFrames {
			return core.Intent{}, fmt.Errorf("「自己选键」要有 1 到 %d 步", core.MaxFrames)
		}
		total := 0
		for i, step := range steps {
			if len(step) > maxLit {
				return core.Intent{}, fmt.Errorf("第 %d 步选的键太多了，最多 %d 个", i+1, maxLit)
			}
			seen := map[string]bool{}
			for _, id := range step {
				if !keyIDPattern.MatchString(id) || seen[id] {
					return core.Intent{}, fmt.Errorf("第 %d 步选的键 %q 不对：要是键盘文件里键的 id，而且不能重复", i+1, id)
				}
				seen[id] = true
			}
			total += len(step)
		}
		// 某一步可以一个键都不亮（用来做闪烁），但不能每一步都空着
		if total == 0 {
			return core.Intent{}, errors.New("「自己选键」至少要选一个键")
		}
		out.Steps, out.FrameDur, out.Period = steps, dur, 0

	case core.IntentSweep, core.IntentFill, core.IntentBurst, core.IntentWave, core.IntentRainbow:
		if it.Width < 0 || it.Width > 1 {
			return core.Intent{}, fmt.Errorf("宽度 %g 超出范围，要在 0 到 1 之间（0 表示用默认宽度）", it.Width)
		}
		out.Reverse, out.Width = it.Reverse, it.Width
	}
	return out, nil
}

// maxLit 是「自己选键」一步最多选几个键，比任何键盘的键数都多。
const maxLit = 300

// keyIDPattern 是键的 id 的写法，和键盘文件里的校验一致。
var keyIDPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// check 校验场景和事件，以及它们的引用。整份一起查，才抓得到
// 「删了一个还被场景用着的效果」这种悬空引用。
func (s *Set) check() error {
	if len(s.Scenes) > maxItems || len(s.Events) > maxItems {
		return fmt.Errorf("场景和事件各自最多 %d 条", maxItems)
	}
	has := func(lib []Effect, id string) bool {
		_, ok := find(lib, id)
		return ok
	}
	scenes := map[string]string{}
	for i := range s.Scenes {
		sc := &s.Scenes[i]
		name, err := checkIDName(sc.ID, sc.Name, "场景")
		if err != nil {
			return err
		}
		sc.Name = name
		if _, dup := scenes[sc.ID]; dup {
			return fmt.Errorf("场景里 id %q 出现了两次", sc.ID)
		}
		scenes[sc.ID] = name
		if sc.Matrix != "" && !has(s.Matrix, sc.Matrix) {
			return fmt.Errorf("场景「%s」用的点阵效果 %q 不存在（可能刚被删掉）", name, sc.Matrix)
		}
		if sc.Keys != "" && !has(s.Keys, sc.Keys) {
			return fmt.Errorf("场景「%s」用的背光效果 %q 不存在（可能刚被删掉）", name, sc.Keys)
		}
	}
	if _, ok := scenes[s.Idle]; s.Idle != "" && !ok {
		return fmt.Errorf("默认场景 %q 不存在（可能刚被删掉）", s.Idle)
	}
	for i := range s.Events {
		e := &s.Events[i]
		if !slices.Contains(Kinds, e.Kind) {
			return fmt.Errorf("第 %d 条事件的状态 %q 不存在，可选的是 %v", i+1, e.Kind, Kinds)
		}
		if _, ok := scenes[e.Scene]; !ok {
			return fmt.Errorf("第 %d 条事件用的场景 %q 不存在（可能刚被删掉）", i+1, e.Scene)
		}
		if len(e.Sources) > maxSources {
			return fmt.Errorf("第 %d 条事件的来源太多了，最多 %d 个", i+1, maxSources)
		}
		if e.Sources == nil {
			e.Sources = []string{}
		}
		for _, src := range e.Sources {
			if src == "" || len(src) > 64 || strings.TrimSpace(src) != src {
				return fmt.Errorf("第 %d 条事件的来源 %q 不对，要是 1 到 64 个字符的来源 id", i+1, src)
			}
		}
	}
	return nil
}

// checkCells 校验自己画的图案。
//
// 对号和叉号也收图案：用户在编辑器里改过的对号存的就是它，没改过的不带 cells、用预设。
// 别的效果带了 cells 就丢掉——留着不报错是因为界面切换效果时可能顺手带过来，
// 这不是用户的错。
func checkCells(effect core.IntentKind, cells [][2]int) ([][2]int, error) {
	switch effect {
	case core.IntentPattern, core.IntentCheck, core.IntentCross:
	default:
		return nil, nil
	}
	if effect == core.IntentPattern && len(cells) == 0 {
		return nil, errors.New("「自己画」至少要点亮一格")
	}
	seen := make(map[[2]int]bool, len(cells))
	for _, c := range cells {
		if c[0] < 0 || c[1] < 0 || c[0] >= core.PatternGrid || c[1] >= core.PatternGrid {
			return nil, fmt.Errorf("格子 (%d,%d) 超出了 %dx%d 的画板", c[0], c[1], core.PatternGrid, core.PatternGrid)
		}
		// 重复的格子会让「一格一格画出来」在那一格上停顿一拍，看着像卡了
		if seen[c] {
			return nil, fmt.Errorf("格子 (%d,%d) 出现了两次", c[0], c[1])
		}
		seen[c] = true
	}
	return cells, nil
}

// animIDs 列出动画库里所有动画的 ID，给报错用。
func animIDs() []string {
	out := make([]string, 0, len(core.Anims))
	for _, a := range core.Anims {
		out = append(out, a.ID)
	}
	return out
}

// parseColor 解析 #rrggbb。
func parseColor(s string) (core.RGB, error) {
	var c core.RGB
	if len(s) != 7 || s[0] != '#' {
		return c, fmt.Errorf("%q 不是 #rrggbb 格式，例如 #008cff", s)
	}
	if _, err := fmt.Sscanf(s[1:], "%02x%02x%02x", &c.R, &c.G, &c.B); err != nil {
		return c, fmt.Errorf("%q 不是 #rrggbb 格式，例如 #008cff", s)
	}
	return c, nil
}

// Store 是运行中的那一套灯效：渲染循环从这里读，界面往这里写。
type Store struct {
	// save 把灯效落盘，为 nil 时只改内存（测试、无配置目录的场合）。
	save func(Set) error

	mu   sync.RWMutex
	set  Set
	demo demo
	// born 是仓库建起来的时刻。空闲没有「从什么时候开始」，默认场景的动画拿它当起点，
	// 否则相位永远是 0，呼吸和流光都定在第一帧上不动。
	born time.Time
}

// demo 是一次「在键盘上试一下」。
type demo struct {
	look  core.Look
	from  time.Time
	until time.Time
}

// NewStore 建一个灯效仓库。initial 是零值时用开箱预设。
func NewStore(initial Set, save func(Set) error) *Store {
	if initial.Matrix == nil && initial.Keys == nil && initial.Scenes == nil && initial.Events == nil {
		initial = Default()
	}
	return &Store{set: initial, save: save, born: time.Now()}
}

// Get 返回当前灯效的快照。
func (st *Store) Get() Set {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.set.clone()
}

// Put 换上一套新灯效。
//
// 先落盘再生效：盘没写成功就不能让屏幕先变，否则用户看着改好了，
// 重启之后又变回去，而且当时没有任何报错。
func (st *Store) Put(s Set) error {
	s = s.clone()
	if st.save != nil {
		if err := st.save(s); err != nil {
			return err
		}
	}
	st.mu.Lock()
	st.set = s
	st.mu.Unlock()
	return nil
}

// demoProgress 是试进度条时显示的进度。取一个一眼能看出「填了一部分」的值。
const demoProgress = 0.6

// Demo 让键盘在接下来的 d 这段时间里显示 look，不管真实状态是什么。
//
// 为什么不直接塞一条假事件进聚合器：聚合有优先级，agent 正在干活时
// 塞一条 done 进去根本上不了屏，「试一下」就成了「没反应」。
func (st *Store) Demo(look core.Look, d time.Duration, now time.Time) {
	look.Matrix.Progress, look.Keys.Progress = demoProgress, demoProgress
	look.Matrix.Blink, look.Keys.Blink = false, false
	st.mu.Lock()
	st.demo = demo{look: look, from: now, until: now.Add(d)}
	st.mu.Unlock()
}

// Resolve 算出 now 这一刻键盘该显示什么，以及这个画面是从什么时候开始的。
//
// 第二个返回值给动画当起点：状态一变，对号就从头一笔笔画，而不是上来就是半截。
func (st *Store) Resolve(a core.Aggregate, now time.Time) (core.Look, time.Time) {
	st.mu.RLock()
	defer st.mu.RUnlock()

	if d := st.demo; now.Before(d.until) {
		return d.look, d.from
	}
	since := a.Since
	if since.IsZero() {
		since = st.born
	}
	return st.set.Look(a), since
}

func (s Set) clone() Set {
	out := Set{
		Matrix: slices.Clone(s.Matrix),
		Keys:   slices.Clone(s.Keys),
		Scenes: slices.Clone(s.Scenes),
		Events: slices.Clone(s.Events),
		Idle:   s.Idle,
		Seeded: s.Seeded,
	}
	for i := range out.Events {
		out.Events[i].Sources = slices.Clone(out.Events[i].Sources)
	}
	return out
}
