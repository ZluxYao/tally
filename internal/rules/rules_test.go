package rules

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
)

func agg(kind core.Kind, sources ...string) core.Aggregate {
	a := core.Aggregate{Kind: kind}
	for _, s := range sources {
		a.Events = append(a.Events, core.Event{Source: s, Kind: kind})
	}
	return a
}

// 开箱预设要和旧版本看起来一样：每个状态点阵上还是原来的效果。
func TestDefaultMatchesOldPresets(t *testing.T) {
	s := Default()
	want := map[core.Kind]core.IntentKind{
		core.KindBusy: core.IntentSpinner, core.KindWaiting: core.IntentBreathe,
		core.KindDone: core.IntentCheck, core.KindFailed: core.IntentCross, core.KindProgress: core.IntentProgress,
	}
	for kind, effect := range want {
		if got := s.Look(agg(kind, "codex")).Matrix.Kind; got != effect {
			t.Errorf("%s 的点阵效果应该是 %s，得到 %s", kind, effect, got)
		}
	}
	if got := s.Look(agg(core.KindBusy, "codex")).Keys.Kind; got != core.IntentSweep {
		t.Errorf("在忙时背光应该是流光，得到 %s", got)
	}
	if got := s.Look(core.Aggregate{Kind: core.KindIdle}); got.Matrix.Kind != core.IntentOff || got.Keys.Kind != core.IntentOff {
		t.Errorf("空闲应该什么都不显示，得到 %+v", got)
	}
}

func TestSourceEventNeedsAllFromSources(t *testing.T) {
	s := Default()
	claude := func(a core.Aggregate) bool { return s.Look(a).Matrix.Kind == core.IntentAnim }

	if !claude(agg(core.KindBusy, "claude-code")) || !claude(agg(core.KindBusy, "claude-code", "claude")) {
		t.Fatal("只有 Claude 在干活时应该用 Claude 的场景")
	}
	if claude(agg(core.KindBusy, "claude-code", "codex")) {
		t.Fatal("Claude 和别家一起干活时应该用通用的场景")
	}
	// 别家刚干完不妨碍「现在只有 Claude 在跑」
	a := agg(core.KindBusy, "claude-code")
	a.Events = append(a.Events, core.Event{Source: "codex", Kind: core.KindDone})
	if !claude(a) {
		t.Fatal("别家的 done 不该让 Claude 的场景失效")
	}
	// 别家在跑进度条就妨碍
	a.Events = append(a.Events, core.Event{Source: "ci", Kind: core.KindProgress})
	if claude(a) {
		t.Fatal("别家在跑进度条时不算只有 Claude")
	}
	// 没有任何事件（比如只知道主状态）时，挑来源的事件不该匹配
	if claude(core.Aggregate{Kind: core.KindBusy}) {
		t.Fatal("没有事件时不该匹配带来源的那条")
	}
}

func TestEventOrderFirstMatchWins(t *testing.T) {
	s := Default()
	s.Events = []Event{
		{Kind: core.KindBusy, Scene: "s-done"},
		{Kind: core.KindBusy, Scene: "s-failed"},
	}
	if got := s.Look(agg(core.KindBusy, "x")).Matrix.Kind; got != core.IntentCheck {
		t.Fatalf("应该用第一条匹配的事件，得到 %s", got)
	}
	if got := s.Look(agg(core.KindDone, "x")).Matrix.Kind; got != core.IntentOff {
		t.Fatalf("没有事件匹配时应该不显示，得到 %s", got)
	}
}

func TestLookCarriesRuntimeData(t *testing.T) {
	a := agg(core.KindProgress, "ci")
	a.Progress, a.Unread, a.Outstanding = 0.4, 1, 1
	l := Default().Look(a)
	if l.Matrix.Progress != 0.4 || l.Keys.Progress != 0.4 || !l.Matrix.Blink || !l.Keys.Blink {
		t.Fatalf("进度和闪烁应该填到两个面上，得到 %+v", l)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	raw, err := json.Marshal(Default())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"version":2`) {
		t.Fatalf("落盘应该带版本号：%s", raw)
	}
	var back Set
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(back)
	if string(again) != string(raw) {
		t.Fatalf("读回来再写应该一样\n%s\n%s", raw, again)
	}
}

// 旧文件自动迁移：用户改过的状态保留，没写的状态用预设，busy_claude 变成带来源的事件。
func TestLegacyMigration(t *testing.T) {
	var s Set
	old := `{"busy":{"effect":"breathe","color":"#112233","period_ms":900},
	         "busy_claude":{"effect":"claude","color":"#ff6030"},
	         "done":{"effect":"pattern","color":"#00ff00","cells":[[0,0],[1,1]]}}`
	if err := json.Unmarshal([]byte(old), &s); err != nil {
		t.Fatal(err)
	}
	busy := s.Look(agg(core.KindBusy, "codex"))
	if busy.Matrix.Kind != core.IntentBreathe || busy.Matrix.Color != (core.RGB{R: 0x11, G: 0x22, B: 0x33}) || busy.Matrix.Period != 900*time.Millisecond {
		t.Fatalf("改过的 busy 没带过来：%+v", busy.Matrix)
	}
	if busy.Keys.Kind != core.IntentBreathe {
		t.Fatalf("呼吸在背光上还应该是呼吸，得到 %s", busy.Keys.Kind)
	}
	if got := s.Look(agg(core.KindBusy, "claude-code")).Matrix.Kind; got != core.IntentClaude {
		t.Fatalf("busy_claude 应该变成带来源的事件，得到 %s", got)
	}
	done := s.Look(agg(core.KindDone, "codex"))
	if done.Matrix.Kind != core.IntentPattern || len(done.Matrix.Cells) != 2 || done.Keys.Kind != core.IntentFill {
		t.Fatalf("自己画的图案没带过来：%+v", done)
	}
	if got := s.Look(agg(core.KindFailed, "codex")).Matrix.Kind; got != core.IntentCross {
		t.Fatalf("旧文件里没写的状态应该用预设，得到 %s", got)
	}

	for _, bad := range []string{
		`{"nope":{"effect":"solid","color":"#000000"}}`,
		`{"busy":{"effect":"sweep","color":"#000000"}}`, // 旧格式里没有背光效果
		`{"busy":{"effect":"solid","color":"blue"}}`,
		`{"busy":{"effect":"anim","color":"#000000","anim":"nope"}}`,
	} {
		if err := json.Unmarshal([]byte(bad), &s); err == nil {
			t.Errorf("应该拒绝 %s", bad)
		}
	}
}

func TestValidation(t *testing.T) {
	edit := func(f func(d map[string]any)) error {
		raw, _ := json.Marshal(Default())
		var d map[string]any
		_ = json.Unmarshal(raw, &d)
		f(d)
		raw, _ = json.Marshal(d)
		var s Set
		return json.Unmarshal(raw, &s)
	}
	first := func(d map[string]any, lib string) map[string]any { return d[lib].([]any)[0].(map[string]any) }

	cases := map[string]func(d map[string]any){
		"删掉还被场景用着的点阵效果": func(d map[string]any) { d["matrix"] = d["matrix"].([]any)[1:] },
		"删掉还被场景用着的背光效果": func(d map[string]any) { d["keys"] = d["keys"].([]any)[1:] },
		"删掉还被事件用着的场景":   func(d map[string]any) { d["scenes"] = []any{} },
		"id 重复":           func(d map[string]any) { first(d, "matrix")["id"] = "m-done" },
		"id 带大写":          func(d map[string]any) { first(d, "scenes")["id"] = "S-Busy" },
		"名字是空的":          func(d map[string]any) { first(d, "keys")["name"] = "  " },
		"点阵库里放背光效果":      func(d map[string]any) { first(d, "matrix")["effect"] = "rainbow" },
		"背光库里放点阵效果":      func(d map[string]any) { first(d, "keys")["effect"] = "spinner" },
		"事件的状态不存在":       func(d map[string]any) { first(d, "events")["kind"] = "idle" },
		"事件的来源是空串":       func(d map[string]any) { first(d, "events")["sources"] = []any{""} },
		"周期超出范围":         func(d map[string]any) { first(d, "keys")["period_ms"] = 999999 },
	}
	for name, f := range cases {
		if err := edit(f); err == nil {
			t.Errorf("%s：应该被拒绝", name)
		}
	}
	// 场景的任一面可以为空；彩虹不带颜色也收
	if err := edit(func(d map[string]any) {
		first(d, "scenes")["matrix"] = ""
		k := first(d, "keys")
		k["effect"], k["color"] = "rainbow", ""
	}); err != nil {
		t.Fatalf("合法的改动被拒绝了：%v", err)
	}
}

func TestStore(t *testing.T) {
	var saved int
	st := NewStore(Set{}, func(Set) error { saved++; return nil })
	now := time.Now()

	if l, _ := st.Resolve(agg(core.KindDone, "x"), now); l.Matrix.Kind != core.IntentCheck {
		t.Fatalf("零值应该用开箱预设，得到 %+v", l)
	}

	// 试一下盖住真实状态，到点自己恢复；进度条要有东西可看
	look, ok := st.Get().SceneLook("s-progress")
	if !ok {
		t.Fatal("预设里应该有进度条场景")
	}
	st.Demo(look, 2*time.Second, now)
	l, since := st.Resolve(agg(core.KindBusy, "x"), now.Add(time.Second))
	if l.Matrix.Kind != core.IntentProgress || l.Matrix.Progress == 0 || !since.Equal(now) {
		t.Fatalf("演示期间应该显示演示的场景并从演示开始计时，得到 %+v %v", l, since)
	}
	if l, _ := st.Resolve(agg(core.KindBusy, "x"), now.Add(3*time.Second)); l.Matrix.Kind != core.IntentSpinner {
		t.Fatalf("演示过后应该回到真实状态，得到 %+v", l)
	}

	// 存盘失败时屏幕上的不能变
	next := st.Get()
	next.Events = nil
	failing := NewStore(Default(), func(Set) error { return errors.New("盘满了") })
	if err := failing.Put(next); err == nil || len(failing.Get().Events) == 0 {
		t.Fatal("存盘失败时不该换上新的灯效")
	}
	if err := st.Put(next); err != nil || saved != 1 || len(st.Get().Events) != 0 {
		t.Fatalf("Put 应该落盘并生效，saved=%d err=%v", saved, err)
	}

	// Get 给的是副本，改它不影响仓库
	got := st.Get()
	got.Matrix[0].Name = "改了"
	if st.Get().Matrix[0].Name == "改了" {
		t.Fatal("Get 应该返回副本")
	}
}

func TestSingleEffectLooks(t *testing.T) {
	s := Default()
	if l, ok := s.MatrixLook("m-done"); !ok || l.Matrix.Kind != core.IntentCheck || l.Keys.Kind != core.IntentOff {
		t.Fatalf("只试点阵效果时背光应该不显示，得到 %+v", l)
	}
	if l, ok := s.KeysLook("k-done"); !ok || l.Keys.Kind != core.IntentFill || l.Matrix.Kind != core.IntentOff {
		t.Fatalf("只试背光效果时点阵应该不显示，得到 %+v", l)
	}
	if _, ok := s.SceneLook("nope"); ok {
		t.Fatal("不存在的场景应该报不存在")
	}
}
