// Package rules 把聚合状态映射成渲染意图。
//
// 这一层是 source 和 sink 解耦的另一半：source 说「在忙」，
// 这里决定「在忙」长什么样。用户想把 busy 改成紫色呼吸，只动这里。
package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

// KindBusyClaude 是「在忙的只有 Claude」，只存在于规则层，source 不会发它。
//
// 放在规则层而不是让 source 发一种新事件：「是不是只有 Claude」要看所有来源，
// 单个 source 回答不了；而且这本质上是「在忙长什么样」的选择，正是这一层的事。
const KindBusyClaude core.Kind = "busy_claude"

// claudeSources 是算作 Claude 的来源 id：Claude Code 的 hook 和 Claude 桌面联动。
var claudeSources = []string{"claude-code", "claude"}

// Kinds 是可以配置显示方式的状态，顺序就是界面上的排列顺序。
//
// 不含 idle：空闲永远是不显示。让它可配置只会多出一种
// 「我把空闲配成了常亮，然后以为程序卡在某个状态上」的困惑。
var Kinds = []core.Kind{
	core.KindBusy, KindBusyClaude, core.KindWaiting, core.KindDone, core.KindFailed, core.KindProgress,
}

// Effects 是可选的显示效果，顺序就是界面上的排列顺序。
var Effects = []core.IntentKind{
	core.IntentSpinner, core.IntentClaude, core.IntentAnim, core.IntentBreathe, core.IntentCheck, core.IntentCross,
	core.IntentPattern, core.IntentProgress, core.IntentSolid, core.IntentOff,
}

// maxPeriod 是动画周期的上限。再慢就看不出它在动了，多半是填错了单位。
const maxPeriod = time.Minute

// Set 是一套映射规则。
//
// v1 只做「状态 → 意图」这一层，不做条件表达式、不做可视化编辑器。
// 规则引擎是个无底洞，等真有人提出预设满足不了的需求再说。
type Set struct {
	// ByKind 是状态到意图的映射，缺省的状态按 IntentOff 处理。
	ByKind map[core.Kind]core.Intent
}

// Default 返回开箱预设。
func Default() Set {
	return Set{ByKind: map[core.Kind]core.Intent{
		core.KindIdle: {Kind: core.IntentOff},
		core.KindBusy: {Kind: core.IntentSpinner, Color: colorBusy},
		// 用户看过各个版本后挑的是「书写」这一个：星芒的射线一直在伸缩，最像在干活
		KindBusyClaude:    {Kind: core.IntentAnim, Anim: "spark_writing", Color: colorClaude},
		core.KindWaiting:  {Kind: core.IntentBreathe, Color: colorWaiting},
		core.KindDone:     {Kind: core.IntentCheck, Color: colorDone},
		core.KindFailed:   {Kind: core.IntentCross, Color: colorFailed},
		core.KindProgress: {Kind: core.IntentProgress, Color: colorBusy},
	}}
}

// Intent 算出某个聚合状态该显示什么。
func (s Set) Intent(a core.Aggregate) core.Intent {
	kind := a.Kind
	if kind == core.KindBusy && onlyClaude(a.Events) {
		kind = KindBusyClaude
	}
	in, ok := s.ByKind[kind]
	if !ok {
		return core.Intent{Kind: core.IntentOff}
	}
	// 进度是运行时数据，不在规则里写死
	in.Progress = a.Progress
	in.Blink = a.Unread > 0 && a.Outstanding > 0
	return in
}

// onlyClaude 报告正在干活的是不是全都是 Claude。
//
// 只看 busy 和 progress：主状态是 busy 时不可能有 waiting / failed（它们优先级更高）；
// done 是干完了的，别家刚干完不妨碍「现在只有 Claude 在跑」。
func onlyClaude(events []core.Event) bool {
	any := false
	for _, e := range events {
		if e.Kind != core.KindBusy && e.Kind != core.KindProgress {
			continue
		}
		if !slices.Contains(claudeSources, e.Source) {
			return false
		}
		any = true
	}
	return any
}

// rule 是一条规则落盘和过 HTTP 时的形状。
//
// 单独定义而不是给 core.Intent 加 json tag：颜色写成 #rrggbb、周期写成毫秒，
// 用户会手工改这个文件，{"R":0,"G":140,"B":255} 和一串纳秒整数没人想手写。
type rule struct {
	Effect   string   `json:"effect"`
	Color    string   `json:"color"`
	PeriodMs int64    `json:"period_ms,omitempty"`
	Cells    [][2]int `json:"cells,omitempty"`
	// Anim 只有效果是 anim 时才有，值是动画库里的 ID。
	Anim string `json:"anim,omitempty"`
}

// MarshalJSON 把规则写成 {"busy": {"effect": "spinner", "color": "#008cff"}, ...}。
func (s Set) MarshalJSON() ([]byte, error) {
	out := make(map[string]rule, len(Kinds))
	for _, k := range Kinds {
		in := s.ByKind[k]
		if in.Kind == "" {
			in.Kind = core.IntentOff
		}
		out[string(k)] = rule{
			Effect:   string(in.Kind),
			Color:    fmt.Sprintf("#%02x%02x%02x", in.Color.R, in.Color.G, in.Color.B),
			PeriodMs: in.Period.Milliseconds(),
			Cells:    in.Cells,
			Anim:     in.Anim,
		}
	}
	return json.Marshal(out)
}

// UnmarshalJSON 解析规则。JSON 里没出现的状态保持预设值。
//
// 从预设开始往上盖，而不是从空表开始：以后新增一种状态时，
// 老的规则文件里没有它，不能因此让这个状态什么都不显示。
func (s *Set) UnmarshalJSON(data []byte) error {
	var in map[string]rule
	if err := json.Unmarshal(data, &in); err != nil {
		return fmt.Errorf("规则不是合法的 JSON: %w", err)
	}

	out := Default()
	for name, r := range in {
		kind := core.Kind(name)
		if !slices.Contains(Kinds, kind) {
			return fmt.Errorf("不认识的状态 %q，可配置的状态是 %v", name, Kinds)
		}
		effect := core.IntentKind(r.Effect)
		if !slices.Contains(Effects, effect) {
			return fmt.Errorf("状态 %s 的效果 %q 不存在，可选的效果是 %v", name, r.Effect, Effects)
		}
		color, err := parseColor(r.Color)
		if err != nil {
			return fmt.Errorf("状态 %s 的颜色不对: %w", name, err)
		}
		period := time.Duration(r.PeriodMs) * time.Millisecond
		if period < 0 || period > maxPeriod {
			return fmt.Errorf("状态 %s 的动画周期 %d 毫秒超出范围，要在 0 到 %d 之间（0 表示用默认速度）",
				name, r.PeriodMs, maxPeriod.Milliseconds())
		}
		cells, err := checkCells(effect, r.Cells)
		if err != nil {
			return fmt.Errorf("状态 %s 的图案不对: %w", name, err)
		}
		// 别的效果带了 anim 就丢掉，理由和 cells 一样：界面切换效果时可能顺手带过来
		anim := ""
		if effect == core.IntentAnim {
			if _, ok := core.FindAnim(r.Anim); !ok {
				return fmt.Errorf("状态 %s 选的动画 %q 不在动画库里，可选的是 %v", name, r.Anim, animIDs())
			}
			anim = r.Anim
		}
		out.ByKind[kind] = core.Intent{Kind: effect, Color: color, Period: period, Cells: cells, Anim: anim}
	}
	*s = out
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

// Store 是运行中的那一套规则：渲染循环从这里读，界面往这里写。
type Store struct {
	// save 把规则落盘，为 nil 时只改内存（测试、无配置目录的场合）。
	save func(Set) error

	mu   sync.RWMutex
	set  Set
	demo demo
}

// demo 是一次「在键盘上试一下」。
type demo struct {
	kind  core.Kind
	from  time.Time
	until time.Time
}

// NewStore 建一个规则仓库。
func NewStore(initial Set, save func(Set) error) *Store {
	if initial.ByKind == nil {
		initial = Default()
	}
	return &Store{set: initial, save: save}
}

// Get 返回当前规则的快照。
func (st *Store) Get() Set {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.set.clone()
}

// Put 换上一套新规则。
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

// Demo 让屏幕在接下来的 d 这段时间里按 kind 的规则显示，不管真实状态是什么。
//
// 为什么不直接塞一条假事件进聚合器：聚合有优先级，agent 正在干活时
// 塞一条 done 进去根本上不了屏，「试一下」就成了「没反应」。
func (st *Store) Demo(kind core.Kind, d time.Duration, now time.Time) {
	st.mu.Lock()
	st.demo = demo{kind: kind, from: now, until: now.Add(d)}
	st.mu.Unlock()
}

// demoProgress 是试进度条时显示的进度。取一个一眼能看出「填了一部分」的值。
const demoProgress = 0.6

// Resolve 算出 now 这一刻屏幕该显示什么，以及这个画面是从什么时候开始的。
//
// 第二个返回值给动画当起点：状态一变，对号就从头一笔笔画，而不是上来就是半截。
func (st *Store) Resolve(a core.Aggregate, now time.Time) (core.Intent, time.Time) {
	st.mu.RLock()
	defer st.mu.RUnlock()

	if d := st.demo; now.Before(d.until) {
		return st.set.Intent(core.Aggregate{Kind: d.kind, Progress: demoProgress}), d.from
	}
	return st.set.Intent(a), a.Since
}

func (s Set) clone() Set {
	out := Set{ByKind: make(map[core.Kind]core.Intent, len(s.ByKind))}
	for k, v := range s.ByKind {
		out.ByKind[k] = v
	}
	return out
}
