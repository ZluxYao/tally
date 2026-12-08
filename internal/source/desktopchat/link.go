package desktopchat

import (
	"strings"
	"sync/atomic"
	"time"

	"github.com/ZluxYao/tally/internal/core"
)

// pairWindow 是「侧栏某一行」和「hook 的某路会话」同时开始或同时结束的容差。
// 新对话的侧栏行要过几秒才出现，窗口又是每秒采样一次，所以给得比较宽。
const pairWindow = 8 * time.Second

// Session 是 hook 上报的一路对话此刻的状态。
type Session struct {
	Key  string
	Kind core.Kind
}

// Hooks 把同一个客户端经 hook 上报的对话交给窗口联动。
//
// Claude 桌面版的 Code 对话会触发 Claude Code 的 hook。hook 知道干完了，却不知道
// 用户看没看；窗口知道用户在看哪一行，却认不出这一行是哪路会话。两边要对上，
// 完成提醒才能在切回对话时清掉。
type Hooks struct {
	// Sessions 返回此刻 hook 报告的各路对话。
	Sessions func(now time.Time) []Session
	// Viewed 在用户切回某路已完成的对话时调用。
	Viewed func(key string)
}

// link 靠时间上的巧合给侧栏行和 hook 会话配对：客户端不暴露会话 id，
// 能用的证据只有「这一行和这路会话在同一刻开始（或结束）干活」。
// 同一时间窗里两边都恰好只有一个变化才配，宁可不配也不配错。
type link struct {
	hooks    Hooks
	primed   bool
	rows     map[string]bool
	sessions map[string]core.Kind
	// 下标 0 是刚开始干活，1 是刚干完。
	rowEdge  [2]map[string]time.Time
	sessEdge [2]map[string]time.Time
	session  map[string]string
	pairs    atomic.Int64
}

func newLink(h Hooks) *link {
	l := &link{hooks: h, session: map[string]string{}}
	for i := range l.rowEdge {
		l.rowEdge[i], l.sessEdge[i] = map[string]time.Time{}, map[string]time.Time{}
	}
	return l
}

func working(k core.Kind) bool {
	return k == core.KindBusy || k == core.KindWaiting || k == core.KindProgress
}

// step 更新配对，清掉正在查看的那路完成提醒，并把已配对的行从观察结果里拿掉：
// 这些对话的状态以 hook 为准，窗口这边再报一遍只会出现两个对号。
func (l *link) step(s observation, now time.Time) observation {
	cur := map[string]core.Kind{}
	for _, x := range l.hooks.Sessions(now) {
		cur[x.Key] = x.Kind
		prev, seen := l.sessions[x.Key]
		// 启动后的第一次采样不算变化：早就在跑的会话和早就在转的行碰到一起是巧合。
		if !l.primed {
			continue
		}
		if working(x.Kind) && !(seen && working(prev)) {
			l.sessEdge[0][x.Key] = now
		}
		if x.Kind == core.KindDone && seen && working(prev) {
			l.sessEdge[1][x.Key] = now
		}
	}
	rows := make(map[string]bool, len(s.tasks))
	for key, busy := range s.tasks {
		rows[key] = busy
		// 还没有侧栏行的新对话先用输入框当 key，过几秒就换掉，配上也没用。
		if !l.primed || !strings.Contains(key, "-row-") {
			continue
		}
		prev, seen := l.rows[key]
		if busy && !prev {
			l.rowEdge[0][key] = now
		}
		if !busy && seen && prev {
			l.rowEdge[1][key] = now
		}
	}
	l.sessions, l.rows, l.primed = cur, rows, true

	for i := range l.rowEdge {
		for _, edges := range []map[string]time.Time{l.rowEdge[i], l.sessEdge[i]} {
			for key, at := range edges {
				if now.Sub(at) > pairWindow {
					delete(edges, key)
				}
			}
		}
		if len(l.rowEdge[i]) != 1 || len(l.sessEdge[i]) != 1 {
			continue
		}
		for row := range l.rowEdge[i] {
			for sess := range l.sessEdge[i] {
				// /clear 之后同一行会换一路会话，所以新的配对覆盖旧的。
				for old, s := range l.session {
					if s == sess {
						delete(l.session, old)
					}
				}
				l.session[row] = sess
				l.pairs.Add(1)
			}
		}
		clear(l.rowEdge[i])
		clear(l.sessEdge[i])
	}

	if sess, ok := l.session[s.viewed]; ok && s.focusKnown && cur[sess] == core.KindDone {
		l.hooks.Viewed(sess)
	}
	for row, sess := range l.session {
		// hook 那边已经没有这路会话（结束或过期）时，交还给窗口自己判断。
		if _, live := cur[sess]; live {
			delete(s.tasks, row)
			delete(s.badges, row)
			delete(s.badgeDriven, row)
		}
	}
	return s
}
