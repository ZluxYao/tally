package desktopchat

import (
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
)

func TestLinkClearsHookDoneWhenViewed(t *testing.T) {
	now := time.Now()
	sessions := map[string]core.Kind{}
	var viewed []string
	l := newLink(Hooks{
		Sessions: func(time.Time) []Session {
			var out []Session
			for k, v := range sessions {
				out = append(out, Session{Key: k, Kind: v})
			}
			return out
		},
		Viewed: func(key string) { viewed = append(viewed, key); delete(sessions, key) },
	})
	tick := 0
	step := func(tasks map[string]bool, view string, focus bool) observation {
		tick++
		return l.step(observation{tasks: tasks, viewed: view, focusKnown: focus, badges: map[string]bool{}, badgeDriven: map[string]bool{}}, now.Add(time.Duration(tick)*time.Second))
	}
	// 启动时就在跑的会话和就在转的行不配对。
	sessions["old"] = core.KindBusy
	if out := step(map[string]bool{"1-row-a": true, "1-row-b": false}, "", true); len(out.tasks) != 2 {
		t.Fatalf("启动时误配对: %v", out.tasks)
	}
	// 用户在 b 里发了一条：行和会话同时开始，配上之后窗口不再重复上报这一行。
	sessions["s1"] = core.KindBusy
	if out := step(map[string]bool{"1-row-a": true, "1-row-b": true}, "1-row-b", true); len(out.tasks) != 1 || out.tasks["1-row-b"] {
		t.Fatalf("没有配对: %v", out.tasks)
	}
	// 切到别的对话后干完：对号留着。
	sessions["s1"] = core.KindDone
	step(map[string]bool{"1-row-a": true, "1-row-b": false}, "1-row-a", true)
	// 窗口不在前台时切回的证据不可靠，也不清。
	step(map[string]bool{"1-row-a": true, "1-row-b": false}, "1-row-b", false)
	if len(viewed) != 0 {
		t.Fatalf("没看就清了: %v", viewed)
	}
	step(map[string]bool{"1-row-a": true, "1-row-b": false}, "1-row-b", true)
	if len(viewed) != 1 || viewed[0] != "s1" {
		t.Fatalf("切回后没清: %v", viewed)
	}
	// hook 那边没有这路会话了，这一行交还给窗口。
	if out := step(map[string]bool{"1-row-b": false}, "1-row-b", true); len(out.tasks) != 1 {
		t.Fatalf("没有交还: %v", out.tasks)
	}
}

func TestLinkRefusesAmbiguousPair(t *testing.T) {
	now := time.Now()
	sessions := []Session{}
	l := newLink(Hooks{Sessions: func(time.Time) []Session { return sessions }, Viewed: func(string) { t.Fatal("不该清除") }})
	obs := func(tasks map[string]bool) observation {
		return observation{tasks: tasks, viewed: "1-row-a", focusKnown: true, badges: map[string]bool{}, badgeDriven: map[string]bool{}}
	}
	l.step(obs(map[string]bool{"1-row-a": false, "1-row-b": false}), now)
	// 两路会话同时开始，分不清谁是谁。
	sessions = []Session{{"s1", core.KindBusy}, {"s2", core.KindBusy}}
	l.step(obs(map[string]bool{"1-row-a": true, "1-row-b": false}), now.Add(time.Second))
	sessions = []Session{{"s1", core.KindDone}, {"s2", core.KindDone}}
	if out := l.step(obs(map[string]bool{"1-row-a": false, "1-row-b": false}), now.Add(2*time.Second)); len(out.tasks) != 2 || l.pairs.Load() != 0 {
		t.Fatalf("含糊时仍然配对: %v", l.session)
	}
}
