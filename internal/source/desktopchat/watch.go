// Package desktopchat 把桌面聊天窗口的输入区状态转换为短时事件。
package desktopchat

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/source"
)

// Client 标识被观察的桌面应用，也是语义事件的来源名。
type Client string

const (
	// ChatGPT 观察 ChatGPT 桌面版的对话输入区。
	ChatGPT Client = "chatgpt"
	// Claude 观察 Claude 桌面版的对话输入区。
	Claude Client = "claude"
)

// Watch 按窗口里的输入区区分会话，关掉联动时停止访问辅助功能。
type Watch struct {
	client     Client
	mu         sync.Mutex
	enabled    bool
	status     string
	generation uint64
	save       func(bool) error
	wake       chan struct{}
	link       *link
}

// Link 接上同一客户端的 hook 会话，要在 Run 之前调用。
func (w *Watch) Link(h Hooks) { w.link = newLink(h) }

// New 创建观察器；用户设置落盘成功后才启用。
func New(client Client, enabled bool, save func(bool) error) *Watch {
	status := "off"
	if enabled {
		status = "waiting"
	}
	return &Watch{client: client, enabled: enabled, status: status, save: save, wake: make(chan struct{}, 1)}
}

// ID 返回窗口联动产生的事件来源。
func (w *Watch) ID() string { return string(w.client) }

// Status 返回界面要显示的接入状态。
func (w *Watch) Status() string { w.mu.Lock(); defer w.mu.Unlock(); return w.status }

// Inspect 返回客户端窗口的结构诊断和一次采样结果；没开联动或没有授权时只说明原因。
func (w *Watch) Inspect() string {
	w.mu.Lock()
	on := w.enabled
	w.mu.Unlock()
	if !on {
		return "联动未开启\n"
	}
	if !permitted(false) {
		return "没有辅助功能授权\n"
	}
	snap := sample(w.client)
	paired := int64(-1)
	if w.link != nil {
		paired = w.link.pairs.Load()
	}
	return fmt.Sprintf("%ssample tasks=%v viewed=%q focusKnown=%t badges=%v badgeDriven=%v\npaired=%d\n",
		inspect(w.client), snap.tasks, snap.viewed, snap.focusKnown, snap.badges, snap.badgeDriven, paired)
}

// SetEnabled 保存用户的选择，只有用户主动启用时才请求系统权限。
func (w *Watch) SetEnabled(on bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.enabled != on {
		if err := w.save(on); err != nil {
			return err
		}
		w.enabled = on
		w.generation++
	}
	w.status = "off"
	if on {
		w.status = "waiting"
		if !permitted(true) {
			w.status = "permission"
		}
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
	return nil
}

// Run 在同一个输入区从回答中恢复空闲时才报完成，切走或关窗只清除状态。
func (w *Watch) Run(ctx context.Context, emit source.Emit) error {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	state := newActivity()
	var generation uint64
	for {
		w.mu.Lock()
		on, rev := w.enabled, w.generation
		w.mu.Unlock()
		status := "off"
		var snap observation
		sampled := false
		if on {
			status = "permission"
			if permitted(false) {
				snap, sampled = sample(w.client), true
				status = "waiting"
				if len(snap.tasks) > 0 {
					status = "watching"
				}
			}
		}
		w.mu.Lock()
		if rev == w.generation {
			if generation != rev {
				state.reset(w.ID(), emit)
				generation = rev
			}
			if sampled && w.link != nil {
				snap = w.link.step(snap, time.Now())
			}
			state.update(w.ID(), snap, time.Now(), emit)
			w.status = status
		}
		w.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-w.wake:
		case <-t.C:
		}
	}
}

// observation 同时保留后台任务状态和前台窗口中明确选中的一条对话。
type observation struct {
	tasks      map[string]bool
	viewed     string
	focusKnown bool
	// badges 只含成功读取了侧栏标记的行；行消失和标记消失是两回事。
	badges map[string]bool
	// badgeDriven 是 ChatGPT 已读到状态的非当前侧栏行。「最近」也会列出项目中的任务，
	// 它的转圈可能先消失，只有客户端的未读标记能在这条后台行上确认完成提醒。
	badgeDriven map[string]bool
}
type activity struct {
	running      map[string]time.Time
	pendingBadge map[string]time.Time
	unread       map[string]time.Time
	marked       map[string]bool
}

func newActivity() activity {
	return activity{
		running:      make(map[string]time.Time),
		pendingBadge: make(map[string]time.Time),
		unread:       make(map[string]time.Time),
		marked:       make(map[string]bool),
	}
}

func (a *activity) reset(id string, emit source.Emit) {
	for key := range a.unread {
		emit(core.Event{Source: id, Key: key, Kind: core.KindIdle, TTL: 5 * time.Second, At: time.Now()})
	}
	clear(a.unread)
	clear(a.marked)
	clear(a.pendingBadge)
	a.update(id, observation{focusKnown: true}, time.Now(), emit)
}

func (a *activity) update(id string, s observation, now time.Time, emit source.Emit) {
	send := func(key string, kind core.Kind, at time.Time, unread bool) {
		// 续期保留原始状态开始时间，否则每秒采样都会把转圈或闪烁拨回开头。
		emit(core.Event{Source: id, Key: key, Kind: kind, At: at, TTL: now.Sub(at) + 5*time.Second, AwaitView: unread})
	}
	for key, busy := range s.tasks {
		start, running := a.running[key]
		if busy {
			if !running {
				start = now
				a.running[key] = start
			}
			delete(a.unread, key)
			delete(a.marked, key)
			delete(a.pendingBadge, key)
			send(key, core.KindBusy, start, false)
			continue
		}
		if running {
			delete(a.running, key)
			if s.badgeDriven[key] {
				a.pendingBadge[key] = now
				send(key, core.KindIdle, now, false)
			} else {
				a.unread[key] = now
			}
		}
	}
	for key := range a.running {
		if _, exists := s.tasks[key]; !exists {
			delete(a.running, key)
			send(key, core.KindIdle, now, false)
		}
	}
	for key, at := range a.pendingBadge {
		_, present := s.tasks[key]
		switch {
		case !present || (s.focusKnown && s.viewed == key):
			delete(a.pendingBadge, key)
		case s.badges[key]:
			a.unread[key] = at
			delete(a.pendingBadge, key)
		}
	}
	for key, at := range a.unread {
		badge, observed := s.badges[key]
		// 快速切过对话时两次采样都可能错过焦点。只有见过该条未读标记，
		// 再明确读到标记消失，才能用客户端自己的已读状态确认。
		wasRead := observed && !badge && a.marked[key]
		if s.focusKnown && key == s.viewed || wasRead {
			delete(a.unread, key)
			delete(a.marked, key)
			send(key, core.KindIdle, now, false)
			continue
		}
		if badge {
			a.marked[key] = true
		}
		send(key, core.KindDone, at, true)
	}
}
