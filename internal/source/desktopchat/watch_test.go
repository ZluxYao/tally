package desktopchat

import (
	"reflect"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/device"
	"github.com/ZluxYao/tally/internal/render"
	"github.com/ZluxYao/tally/internal/rules"
)

func TestUnreadAcrossTwoChats(t *testing.T) {
	a := newActivity()
	agg := core.NewAggregator()
	now := time.Now()
	step := func(minutes int, tasks map[string]bool, view string, known bool, want core.Kind, unread int, blink bool) {
		t.Helper()
		at := now.Add(time.Duration(minutes) * time.Minute)
		a.update("chatgpt", observation{tasks: tasks, viewed: view, focusKnown: known}, at, agg.Put)
		snap := agg.Snapshot(at)
		in := rules.Default().Look(snap).Matrix
		if snap.Kind != want || snap.Unread != unread || in.Blink != blink {
			t.Fatalf("第 %d 分钟：状态 %s，未读 %d，闪烁 %t", minutes, snap.Kind, snap.Unread, in.Blink)
		}
		if unread > 0 {
			caps := device.Caps{Width: 6, Height: 6, Color: device.ColorRGB}
			for _, elapsed := range []time.Duration{2 * time.Second, 2750 * time.Millisecond} {
				f := render.Render(in, caps, elapsed)
				lit := 0
				for _, p := range f.Pix {
					if p != (core.RGB{}) {
						lit++
					}
				}
				if (lit > 0) != (elapsed == 2*time.Second || !blink) {
					t.Fatalf("点亮像素 %d", lit)
				}
			}
		}
	}
	step(0, map[string]bool{"a": true, "b": true}, "", true, core.KindBusy, 0, false)
	step(1, map[string]bool{"a": false, "b": true}, "", true, core.KindDone, 1, true)
	step(2, map[string]bool{"a": false, "b": false}, "", true, core.KindDone, 2, false)
	step(80, nil, "", true, core.KindDone, 2, false)
	step(81, map[string]bool{"b": false}, "b", true, core.KindDone, 1, false)
	step(82, map[string]bool{"a": false}, "a", false, core.KindDone, 1, false)
	step(83, map[string]bool{"a": false}, "a", true, core.KindIdle, 0, false)
}

func TestReadInForegroundThenStartAnotherChat(t *testing.T) {
	a := newActivity()
	agg := core.NewAggregator()
	now := time.Now()
	for i, step := range []struct {
		s      observation
		unread int
		kind   core.Kind
	}{
		{observation{tasks: map[string]bool{"a": true, "b": true}, viewed: "a", focusKnown: true}, 0, core.KindBusy},
		{observation{tasks: map[string]bool{"a": false, "b": false}, viewed: "a", focusKnown: true}, 1, core.KindDone},
		{observation{tasks: map[string]bool{"a": false, "b": false}, viewed: "b", focusKnown: true}, 0, core.KindIdle},
		{observation{tasks: map[string]bool{"c": true}, viewed: "c", focusKnown: true}, 0, core.KindBusy},
	} {
		at := now.Add(time.Duration(i) * time.Second)
		a.update("claude", step.s, at, agg.Put)
		snap := agg.Snapshot(at)
		if snap.Unread != step.unread || snap.Kind != step.kind {
			t.Fatalf("步骤 %d: %+v", i, snap)
		}
	}
}

func TestBriefVisitBetweenPolls(t *testing.T) {
	a := newActivity()
	agg := core.NewAggregator()
	now := time.Now()
	for i, step := range []struct {
		s      observation
		unread int
	}{
		{observation{tasks: map[string]bool{"a": true, "b": true}}, 0},
		{observation{tasks: map[string]bool{"a": false, "b": false}, badges: map[string]bool{"a": true, "b": false}}, 2},
		{observation{tasks: map[string]bool{"new": true}, viewed: "new", focusKnown: true}, 2},
		{observation{tasks: map[string]bool{"new": true}, badges: map[string]bool{"a": false, "b": false}, viewed: "new", focusKnown: true}, 1},
	} {
		at := now.Add(time.Duration(i) * time.Second)
		a.update("chatgpt", step.s, at, agg.Put)
		if agg.Snapshot(at).Unread != step.unread {
			t.Fatalf("步骤 %d: %v", i, a.unread)
		}
	}
	a.reset("chatgpt", agg.Put)
	if len(agg.Snapshot(now).Events) != 0 {
		t.Fatal("关闭联动后仍有提醒")
	}
}

func TestWindowDisappearingDoesNotAnnounceCompletion(t *testing.T) {
	a := newActivity()
	agg := core.NewAggregator()
	now := time.Now()
	a.update("claude", observation{tasks: map[string]bool{"closed": true}}, now, agg.Put)
	a.update("claude", observation{}, now.Add(time.Second), agg.Put)
	if len(agg.Snapshot(now.Add(time.Second)).Events) != 0 {
		t.Fatal("关窗误报完成")
	}
}

func TestReadChatWithClaudeStillRunning(t *testing.T) {
	a := newActivity()
	agg := core.NewAggregator()
	start := time.Now()
	agg.Put(core.Event{Source: "claude-code", Key: "session", Kind: core.KindBusy, At: start, TTL: time.Hour})
	for i, step := range []struct {
		project, recent, other, badge bool
		view                          string
		wantUnread                    int
	}{
		{true, true, true, false, "project", 0},
		// 选择卡片出现，项目仍在运行，「最近」里的运行图标先消失。
		{true, false, true, false, "project", 0},
		// 后台另一项完成，客户端的未读标记比运行图标晚一拍。
		{false, false, false, false, "project", 0},
		{false, false, false, true, "project", 1},
		{false, false, false, true, "new", 1},
		{false, false, false, false, "other", 0},
		{false, false, false, false, "new", 0},
	} {
		at := start.Add(time.Duration(i+1) * time.Second)
		a.update("chatgpt", observation{
			tasks:  map[string]bool{"project": step.project, "recent": step.recent, "other": step.other},
			viewed: step.view, focusKnown: true,
			badgeDriven: map[string]bool{"recent": true, "other": step.view != "other"},
			badges:      map[string]bool{"recent": false, "other": step.badge},
		}, at, agg.Put)
		snap := agg.Snapshot(at)
		intent := rules.Default().Look(snap).Matrix
		want := core.Intent{Kind: core.IntentSpinner}
		if i >= 2 {
			// ChatGPT 这边没有在跑的了，只剩 Claude Code：换成 Claude 星芒
			want = core.Intent{Kind: core.IntentAnim, Anim: "spark_writing"}
		}
		if step.wantUnread > 0 {
			want = core.Intent{Kind: core.IntentCheck}
		}
		if snap.Unread != step.wantUnread || !reflect.DeepEqual(intent.Frames, core.Bake(want).Frames) || intent.Blink != (step.wantUnread > 0) {
			t.Fatalf("采样 %d：未读 %d，灯效 %s（%d 帧）", i, snap.Unread, intent.Kind, len(intent.Frames))
		}
		if i >= 2 && snap.Outstanding != 1 {
			t.Fatalf("采样 %d：仍在运行的应只有 Claude，得到 %+v", i, snap.Events)
		}
		if i == 1 {
			for _, e := range snap.Events {
				if e.Key == "project" && !e.At.Equal(start.Add(time.Second)) {
					t.Fatal("观察器续期重置了转圈时间")
				}
			}
		}
	}
}
