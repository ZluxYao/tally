// Package desktopchat 把桌面聊天窗口的输入区状态转换为短时事件。
package desktopchat

import (
	"context"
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
}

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
		if on {
			status = "permission"
			if permitted(false) {
				snap = sample(w.client)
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
}
type activity struct {
	running map[string]bool
	unread  map[string]time.Time
	viewed  string
}

func newActivity() activity { return activity{unread: make(map[string]time.Time)} }

func (a *activity) reset(id string, emit source.Emit) {
	for key := range a.unread {
		emit(core.Event{Source: id, Key: key, Kind: core.KindIdle, TTL: 5 * time.Second, At: time.Now()})
	}
	clear(a.unread)
	a.update(id, observation{focusKnown: true}, time.Now(), emit)
}

func (a *activity) update(id string, s observation, now time.Time, emit source.Emit) {
	send := func(key string, kind core.Kind, at time.Time, unread bool) {
		// 未读由来源续期，保留完成时间让闪烁相位连续；来源停止后仍有 TTL 兜底。
		emit(core.Event{Source: id, Key: key, Kind: kind, At: at, TTL: now.Sub(at) + 5*time.Second, AwaitView: unread})
	}
	for key, busy := range s.tasks {
		if busy {
			delete(a.unread, key)
			send(key, core.KindBusy, now, false)
		} else if a.running[key] {
			a.unread[key] = now
		}
	}
	for key, busy := range a.running {
		if _, exists := s.tasks[key]; busy && !exists {
			send(key, core.KindIdle, now, false)
		}
	}
	if key := s.viewed; s.focusKnown && key != "" && key != a.viewed {
		if _, unread := a.unread[key]; unread {
			delete(a.unread, key)
			send(key, core.KindIdle, now, false)
		}
	}
	for key, at := range a.unread {
		send(key, core.KindDone, at, true)
	}
	a.running = s.tasks
	if s.focusKnown {
		a.viewed = s.viewed
	}
}
