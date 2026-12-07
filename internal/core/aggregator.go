package core

import (
	"sort"
	"sync"
	"time"
)

// KindIdle 是聚合结果专用的取值，表示当前没有任何值得显示的事件。
//
// source 不会主动发它当状态；但 source 可以用它**清掉**自己某一路的记录
// （例如 agent 的 SessionEnd），见 Aggregator.Put。
const KindIdle Kind = "idle"

// Aggregate 是某一刻的聚合结果。
type Aggregate struct {
	// Unread 是等待用户查看的完成数。
	Unread int
	// Outstanding 是仍在执行、等待输入或需要处理的任务数。
	Outstanding int
	// Kind 是当前要呈现的主状态，没有任何活动时为 KindIdle。
	Kind Kind
	// Since 是当前主状态最早一条事件的时间，用来显示「已经忙了多久」。
	Since time.Time
	// Progress 是主状态为 KindProgress 时的进度，取值 0..1。
	Progress float64
	// Events 是所有未过期的事件，按来源和 Key 排序，给 UI 和诊断用。
	Events []Event
}

// slot 是聚合的最小单位：一个来源里的一路并发单元。
type slot struct {
	source string
	key    string
}

// Aggregator 收集多路事件，并把它们收成一个当前状态。
//
// 它同时承担总线的职责：每个 (Source, Key) 只保留最新一条事件，有变化时通知订阅者。
// 没必要给「总线」和「聚合」各写一个类型——真正需要被查询的只有聚合结果，
// 而历史事件除了诊断没人要。
type Aggregator struct {
	mu     sync.RWMutex
	latest map[slot]Event
	subs   map[int]chan struct{}
	nextID int
}

// NewAggregator 建一个空的聚合器。
func NewAggregator() *Aggregator {
	return &Aggregator{
		latest: make(map[slot]Event),
		subs:   make(map[int]chan struct{}),
	}
}

// Put 收下一条事件。
//
// 同一个 (Source, Key) 后来的事件覆盖先前的，所以一路会话从 busy 变成 done
// 只是覆盖，不需要额外的「完成标记」文件。
//
// Kind 为 KindIdle 表示这一路没什么可报的了，直接删掉它的记录。
func (a *Aggregator) Put(e Event) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	s := slot{source: e.Source, key: e.Key}

	a.mu.Lock()
	if e.Kind == KindIdle {
		delete(a.latest, s)
	} else {
		a.latest[s] = e
	}
	a.mu.Unlock()

	a.notify()
}

// Snapshot 算出 now 这一刻的聚合结果。
func (a *Aggregator) Snapshot(now time.Time) Aggregate {
	a.mu.RLock()
	live := make([]Event, 0, len(a.latest))
	expired := make([]slot, 0)
	for s, e := range a.latest {
		if e.Expired(now) {
			expired = append(expired, s)
			continue
		}
		live = append(live, e)
	}
	a.mu.RUnlock()

	// 过期的顺手清掉。放在读锁外面，免得为了清理去持写锁拖慢渲染循环。
	if len(expired) > 0 {
		a.mu.Lock()
		for _, s := range expired {
			if e, ok := a.latest[s]; ok && e.Expired(now) {
				delete(a.latest, s)
			}
		}
		a.mu.Unlock()
	}

	sort.Slice(live, func(i, j int) bool {
		if live[i].Source != live[j].Source {
			return live[i].Source < live[j].Source
		}
		return live[i].Key < live[j].Key
	})

	out := Aggregate{Kind: KindIdle, Events: live}
	best := 0
	for _, e := range live {
		p := priority(e.Kind)
		if e.Kind == KindDone && e.AwaitView {
			out.Unread++
			p = 60
		}
		if e.Kind != KindDone {
			out.Outstanding++
		}
		if p < best {
			continue
		}
		if p > best {
			best = p
			out.Kind = e.Kind
			out.Since = e.At
			out.Progress = e.Progress
			continue
		}
		// 同优先级取最早的那条：显示的是「这个状态持续了多久」
		if e.At.Before(out.Since) {
			out.Since = e.At
			out.Progress = e.Progress
		}
	}
	return out
}

// Subscribe 订阅状态变化通知，返回通道和取消函数。
//
// 通道容量为 1 且发送不阻塞：订阅者只需要知道「有变化」，不需要拿到每一条事件。
// SSE 那边收到通知后自己去 Snapshot，这样慢的订阅者不会把 Put 卡住。
func (a *Aggregator) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)

	a.mu.Lock()
	id := a.nextID
	a.nextID++
	a.subs[id] = ch
	a.mu.Unlock()

	return ch, func() {
		a.mu.Lock()
		if c, ok := a.subs[id]; ok {
			delete(a.subs, id)
			close(c)
		}
		a.mu.Unlock()
	}
}

func (a *Aggregator) notify() {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, ch := range a.subs {
		select {
		case ch <- struct{}{}:
		default: // 已经有一个待处理的通知了，不用再塞
		}
	}
}

// priority 决定多路事件同时存在时谁上屏。
//
// waiting 排最前，因为那是唯一需要你立刻抬头看一眼的状态；
// done 排最后，它只在没有任何活动时才显示。
func priority(k Kind) int {
	switch k {
	case KindWaiting:
		return 50
	case KindFailed:
		return 40
	case KindBusy:
		return 30
	case KindProgress:
		return 25
	case KindDone:
		return 10
	default:
		return 0
	}
}
