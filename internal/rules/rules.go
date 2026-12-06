// Package rules 把聚合状态映射成渲染意图。
//
// 这一层是 source 和 sink 解耦的另一半：source 说「在忙」，
// 这里决定「在忙」长什么样。用户想把 busy 改成紫色呼吸，只动这里。
package rules

import "github.com/ZluxYao/tally/internal/core"

// 预设配色。蓝色转圈、绿色对号沿用前身项目，那套配色在真机上看过，辨识度没问题。
var (
	colorBusy    = core.RGB{R: 0x00, G: 0x8c, B: 0xff} // 亮蓝
	colorWaiting = core.RGB{R: 0xff, G: 0xa0, B: 0x00} // 琥珀
	colorDone    = core.RGB{R: 0x00, G: 0xff, B: 0x78} // 绿
	colorFailed  = core.RGB{R: 0xff, G: 0x28, B: 0x28} // 红
)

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
		core.KindIdle:     {Kind: core.IntentOff},
		core.KindBusy:     {Kind: core.IntentSpinner, Color: colorBusy},
		core.KindWaiting:  {Kind: core.IntentBreathe, Color: colorWaiting},
		core.KindDone:     {Kind: core.IntentCheck, Color: colorDone},
		core.KindFailed:   {Kind: core.IntentCross, Color: colorFailed},
		core.KindProgress: {Kind: core.IntentProgress, Color: colorBusy},
	}}
}

// Intent 算出某个聚合状态该显示什么。
func (s Set) Intent(a core.Aggregate) core.Intent {
	in, ok := s.ByKind[a.Kind]
	if !ok {
		return core.Intent{Kind: core.IntentOff}
	}
	// 进度是运行时数据，不在规则里写死
	in.Progress = a.Progress
	return in
}
