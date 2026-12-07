package desktopchat

import (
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
		in := rules.Default().Intent(snap)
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

func TestSameForegroundDoesNotAcknowledgeANewCompletion(t *testing.T) {
	a := newActivity()
	agg := core.NewAggregator()
	now := time.Now()
	for i, busy := range []bool{true, false, false} {
		a.update("claude", observation{tasks: map[string]bool{"a": busy}, viewed: "a", focusKnown: true}, now.Add(time.Duration(i)*time.Second), agg.Put)
	}
	if len(a.unread) != 1 {
		t.Fatal("完成必须等用户切回后才清除")
	}
	a.reset("claude", agg.Put)
	if len(agg.Snapshot(now).Events) != 0 {
		t.Fatal("关闭后仍有提醒")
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
