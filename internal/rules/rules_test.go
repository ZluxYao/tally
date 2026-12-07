package rules

import (
	"encoding/json"
	"errors"
	"reflect"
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

// is 判断点阵上的效果是不是 want 烤成帧之后的样子。
// 点阵库里现在只有逐帧动画，光看 Kind 分不出转圈和对号，要比帧。
func is(got, want core.Intent) bool {
	if want.Kind == core.IntentProgress || want.Kind == core.IntentOff {
		return got.Kind == want.Kind
	}
	return got.Kind == core.IntentFrames && reflect.DeepEqual(got.Frames, core.Bake(want).Frames)
}

// 开箱预设要和旧版本看起来一样：每个状态点阵上还是原来的效果。
func TestDefaultMatchesOldPresets(t *testing.T) {
	s := Default()
	want := map[core.Kind]core.IntentKind{
		core.KindBusy: core.IntentSpinner, core.KindWaiting: core.IntentBreathe,
		core.KindDone: core.IntentCheck, core.KindFailed: core.IntentCross, core.KindProgress: core.IntentProgress,
	}
	for kind, effect := range want {
		if got := s.Look(agg(kind, "codex")).Matrix; !is(got, core.Intent{Kind: effect}) {
			t.Errorf("%s 的点阵效果应该是 %s 烤成的帧，得到 %s（%d 帧）", kind, effect, got.Kind, len(got.Frames))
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
	claude := func(a core.Aggregate) bool {
		return is(s.Look(a).Matrix, core.Intent{Kind: core.IntentAnim, Anim: "spark_writing"})
	}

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
	if got := s.Look(agg(core.KindBusy, "x")).Matrix; !is(got, core.Intent{Kind: core.IntentCheck}) {
		t.Fatalf("应该用第一条匹配的事件，得到 %+v", got)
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
	// 旧的「一圈 900 毫秒」摊到呼吸的 24 帧上
	if !is(busy.Matrix, core.Intent{Kind: core.IntentBreathe}) || busy.Matrix.Color != (core.RGB{R: 0x11, G: 0x22, B: 0x33}) || busy.Matrix.FrameDur != 900*time.Millisecond/24 {
		t.Fatalf("改过的 busy 没带过来：%+v", busy.Matrix)
	}
	if busy.Keys.Kind != core.IntentBreathe {
		t.Fatalf("呼吸在背光上还应该是呼吸，得到 %s", busy.Keys.Kind)
	}
	if got := s.Look(agg(core.KindBusy, "claude-code")).Matrix; !is(got, core.Intent{Kind: core.IntentClaude}) {
		t.Fatalf("busy_claude 应该变成带来源的事件，得到 %+v", got)
	}
	done := s.Look(agg(core.KindDone, "codex"))
	if done.Matrix.Kind != core.IntentFrames || len(done.Matrix.Frames) != 2 || !done.Matrix.Once || done.Keys.Kind != core.IntentFill {
		t.Fatalf("自己画的图案没带过来：%+v", done)
	}
	if got := s.Look(agg(core.KindFailed, "codex")).Matrix; !is(got, core.Intent{Kind: core.IntentCross}) {
		t.Fatalf("旧文件里没写的状态应该用预设，得到 %+v", got)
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
		"id 重复":         func(d map[string]any) { first(d, "matrix")["id"] = "m-done" },
		"id 带大写":        func(d map[string]any) { first(d, "scenes")["id"] = "S-Busy" },
		"名字是空的":         func(d map[string]any) { first(d, "keys")["name"] = "  " },
		"点阵库里放背光效果":     func(d map[string]any) { first(d, "matrix")["effect"] = "rainbow" },
		"背光库里放点阵效果":     func(d map[string]any) { first(d, "keys")["effect"] = "spinner" },
		"事件的状态不存在":      func(d map[string]any) { first(d, "events")["kind"] = "idle" },
		"事件的来源是空串":      func(d map[string]any) { first(d, "events")["sources"] = []any{""} },
		"周期超出范围":        func(d map[string]any) { first(d, "keys")["period_ms"] = 999999 },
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

	if l, _ := st.Resolve(agg(core.KindDone, "x"), now); !is(l.Matrix, core.Intent{Kind: core.IntentCheck}) {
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
	if l, _ := st.Resolve(agg(core.KindBusy, "x"), now.Add(3*time.Second)); !is(l.Matrix, core.Intent{Kind: core.IntentSpinner}) {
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
	if l, ok := s.MatrixLook("m-done"); !ok || !is(l.Matrix, core.Intent{Kind: core.IntentCheck}) || l.Keys.Kind != core.IntentOff {
		t.Fatalf("只试点阵效果时背光应该不显示，得到 %+v", l)
	}
	if l, ok := s.KeysLook("k-done"); !ok || l.Keys.Kind != core.IntentFill || l.Matrix.Kind != core.IntentOff {
		t.Fatalf("只试背光效果时点阵应该不显示，得到 %+v", l)
	}
	if _, ok := s.SceneLook("nope"); ok {
		t.Fatal("不存在的场景应该报不存在")
	}
}

// 默认场景：没有事件对得上时显示它；动画要有起点，不能定在第一帧。
func TestIdleScene(t *testing.T) {
	s := Default()
	s.Idle = "s-scan"
	idle := core.Aggregate{Kind: core.KindIdle}
	if l := s.Look(idle); !is(l.Matrix, core.Intent{Kind: core.IntentAnim, Anim: "scan_line"}) || l.Keys.Kind != core.IntentSweep {
		t.Fatalf("空闲时应该显示默认场景，得到 %+v", l)
	}
	if l := s.Look(agg(core.KindDone, "x")); !is(l.Matrix, core.Intent{Kind: core.IntentCheck}) {
		t.Fatalf("有事件对得上时不该用默认场景，得到 %+v", l)
	}
	st := NewStore(s, nil)
	if _, since := st.Resolve(idle, time.Now()); since.IsZero() {
		t.Fatal("空闲时也要给动画一个起点")
	}
	raw, _ := json.Marshal(s)
	var back Set
	if err := json.Unmarshal(raw, &back); err != nil || back.Idle != "s-scan" {
		t.Fatalf("默认场景没存下来：%v %q", err, back.Idle)
	}
	s.Idle = "nope"
	raw, _ = json.Marshal(s)
	if json.Unmarshal(raw, &back) == nil {
		t.Fatal("默认场景指向不存在的场景应该被拒绝")
	}
}

// 新增的内置预设补给老用户一次；他们删掉的不会再回来。
func TestSeedBuiltinsOnce(t *testing.T) {
	old := `{"version":2,"matrix":[],"keys":[],"scenes":[],"events":[]}`
	var s Set
	if err := json.Unmarshal([]byte(old), &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Scenes) != 0 {
		t.Fatal("解析本身不该补预设，界面保存也走这条路")
	}
	s.Seed()
	if _, ok := s.SceneLook("s-question"); !ok || len(s.Matrix) != 4 || len(s.Keys) != 5 {
		t.Fatalf("老文件加载后应该补上后来加的五组预设：%+v", s.Scenes)
	}
	// 已经补过第二批的文件只补第三批，第二批里被删掉的不回来
	half := Set{Seeded: 2}
	half.Seed()
	if _, ok := half.SceneLook("s-idle"); !ok || len(half.Scenes) != 2 {
		t.Fatalf("只该补上待机和按下才亮：%+v", half.Scenes)
	}
	if l, ok := half.SceneLook("s-press"); !ok || l.Keys.Kind != core.IntentReactive || l.Matrix.Kind != core.IntentOff {
		t.Fatalf("按下才亮的场景应该点阵熄灭：%+v", l)
	}
	s.Scenes, s.Matrix, s.Keys = nil, nil, nil
	raw, _ := json.Marshal(s)
	var again Set
	if err := json.Unmarshal(raw, &again); err != nil {
		t.Fatal(err)
	}
	again.Seed()
	if len(again.Scenes) != 0 {
		t.Fatal("删掉的内置预设不该再回来")
	}
	if _, ok := Default().SceneLook("s-wave"); !ok {
		t.Fatal("开箱预设里应该有新的内置场景")
	}
}

func TestPickKeys(t *testing.T) {
	in, err := ParseKeys([]byte(`{"effect":"pick","color":"#ff0000","lit":["w","a","s","d"]}`))
	if err != nil || len(in.Steps) != 1 || len(in.Steps[0]) != 4 {
		t.Fatalf("旧的 lit 应该读成只有一步，得到 %+v %v", in, err)
	}
	in, err = ParseKeys([]byte(`{"effect":"pick","color":"#ff0000","frame_ms":250,"steps":[["w"],[],["a","s"]]}`))
	if err != nil || len(in.Steps) != 3 || in.FrameDur != 250*time.Millisecond {
		t.Fatalf("得到 %+v %v", in, err)
	}
	raw, _ := json.Marshal(Effect{ID: "k-x", Name: "x", Intent: in})
	if !strings.Contains(string(raw), `"steps":[["w"],[],["a","s"]]`) || strings.Contains(string(raw), `"lit"`) {
		t.Fatalf("落盘应该写 steps，不再写 lit：%s", raw)
	}
	for _, bad := range []string{
		`{"effect":"pick","color":"#ff0000"}`,
		`{"effect":"pick","color":"#ff0000","lit":["w","w"]}`,
		`{"effect":"pick","color":"#ff0000","lit":["W A"]}`,
		`{"effect":"pick","color":"#ff0000","steps":[[],[]]}`,
		`{"effect":"pick","color":"#ff0000","steps":[["w"]],"frame_ms":5}`,
	} {
		if _, err := ParseKeys([]byte(bad)); err == nil {
			t.Errorf("应该拒绝 %s", bad)
		}
	}
	// 别的效果带了 lit 就丢掉；点阵库里没有这个效果
	if in, _ := ParseKeys([]byte(`{"effect":"solid","color":"#ff0000","lit":["w"]}`)); in.Steps != nil {
		t.Error("别的效果不该留着选的键")
	}
	if _, err := ParseMatrix([]byte(`{"effect":"pick","color":"#ff0000","lit":["w"]}`)); err == nil {
		t.Error("点阵库里不该有自己选键")
	}
}

// 逐帧动画：每格一位十六进制，读写要对得上；写坏的要拒绝。
func TestFrames(t *testing.T) {
	one := "f00000 0a0000 000000 000000 000000 000001"
	in, err := ParseMatrix([]byte(`{"effect":"frames","color":"#00ff00","frame_ms":80,"once":true,"frames":["` + one + `","` + strings.ReplaceAll(one, " ", "") + `"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if in.Kind != core.IntentFrames || len(in.Frames) != 2 || !in.Once || in.FrameDur != 80*time.Millisecond {
		t.Fatalf("得到 %+v", in)
	}
	if g := in.Frames[0]; g[0] != 255 || g[7] != 170 || g[35] != 17 || !reflect.DeepEqual(g, in.Frames[1]) {
		t.Fatalf("帧解错了：%v", in.Frames)
	}
	raw, _ := json.Marshal(Effect{ID: "m-x", Name: "x", Intent: in})
	if !strings.Contains(string(raw), `"`+one+`"`) || !strings.Contains(string(raw), `"frame_ms":80`) {
		t.Fatalf("写出来应该是原来的样子：%s", raw)
	}
	for _, bad := range []string{
		`{"effect":"frames","color":"#00ff00"}`,
		`{"effect":"frames","color":"#00ff00","frames":["f0"]}`,
		`{"effect":"frames","color":"#00ff00","frames":["` + strings.Replace(one, "a", "g", 1) + `"]}`,
		`{"effect":"frames","color":"#00ff00","frame_ms":5,"frames":["` + one + `"]}`,
	} {
		if _, err := ParseMatrix([]byte(bad)); err == nil {
			t.Errorf("应该拒绝 %s", bad)
		}
	}
	// 旧写法照收，读进来就是帧：库里不再留公式效果
	old, err := ParseMatrix([]byte(`{"effect":"spinner","color":"#008cff"}`))
	if err != nil || !is(old, core.Intent{Kind: core.IntentSpinner}) {
		t.Fatalf("旧的转圈应该烤成帧，得到 %+v %v", old, err)
	}
	for _, e := range Default().Matrix {
		if e.Intent.Kind != core.IntentFrames && e.Intent.Kind != core.IntentProgress {
			t.Errorf("开箱预设「%s」还是公式效果 %s", e.Name, e.Intent.Kind)
		}
	}
	if len(MatrixTemplates()) < 10 || len(MatrixPresets()) != len(Default().Matrix) {
		t.Fatal("模板和预设没给全")
	}
}

func TestKeysDirectionAndWidth(t *testing.T) {
	in, err := ParseKeys([]byte(`{"effect":"sweep","color":"#ff0000","reverse":true,"width":0.4}`))
	if err != nil || !in.Reverse || in.Width != 0.4 {
		t.Fatalf("得到 %+v %v", in, err)
	}
	if _, err := ParseKeys([]byte(`{"effect":"sweep","color":"#ff0000","width":2}`)); err == nil {
		t.Error("宽度超出范围应该拒绝")
	}
	if in, _ := ParseKeys([]byte(`{"effect":"solid","color":"#ff0000","reverse":true,"width":0.4}`)); in.Reverse || in.Width != 0 {
		t.Error("不按位置算的效果不该留着方向和宽度")
	}
}
