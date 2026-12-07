// Package core 定义语义事件、聚合状态和渲染意图——整个项目的中间语言。
//
// core 不 import 任何其它内部包。source 和 device 都只朝它看，彼此不认识对方：
// 加一个软件不该动键盘代码，加一个键盘不该动软件代码。
package core

import "time"

// Kind 是语义事件的类型。source 只负责说「发生了什么」，不决定屏幕上画什么。
type Kind string

const (
	// KindBusy 有活在跑：agent 正在思考、构建正在进行。
	KindBusy Kind = "busy"
	// KindWaiting 在等人回话。这是唯一需要你立刻抬头的状态，所以聚合时优先级最高。
	KindWaiting Kind = "waiting"
	// KindDone 干完了。
	KindDone Kind = "done"
	// KindFailed 失败了，需要你看一眼。
	KindFailed Kind = "failed"
	// KindProgress 有明确进度的任务，取 Event.Progress。
	KindProgress Kind = "progress"
)

// Event 是一次状态变化。
type Event struct {
	// Source 是来源 id，例如 "claude-code"。
	Source string
	// Kind 是事件类型。
	Kind Kind
	// Key 区分同一来源内的并发单元（会话 id、任务 id），聚合层靠它分路。
	// 同一来源可能同时有多个会话在跑，没有 Key 就只能看到一个。
	Key string
	// At 是事件发生时间。
	At time.Time
	// TTL 到期后这条事件自动失效，是来源崩掉、hook 没来得及清理时的兜底。
	TTL time.Duration
	// AwaitView 表示此完成事件需要用户查看对应任务。
	AwaitView bool
	// Progress 仅 KindProgress 有意义，取值 0..1。
	Progress float64
	// Data 是附加信息，给 UI 和规则层用。
	Data map[string]string
}

// Expired 报告这条事件在 now 这一刻是否已经过期。
//
// TTL 挂在事件上而不是做成全局常量：hook 推上来的 busy 可以给一小时，
// CI 轮询给几分钟，两者没有理由共用一个数字。
func (e Event) Expired(now time.Time) bool {
	if e.TTL <= 0 {
		return false
	}
	return now.Sub(e.At) > e.TTL
}
