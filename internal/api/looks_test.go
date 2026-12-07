package api

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
	"github.com/ZluxYao/tally/internal/rules"
)

func looksServer(t *testing.T) (http.Handler, *rules.Store, *fakeKeyboard, *core.Aggregator) {
	t.Helper()
	store := rules.NewStore(rules.Default(), nil)
	kb := twoKeyboards(t)
	agg := core.NewAggregator()
	h := New(Options{Aggregator: agg, Token: testToken, Rules: store, Keyboard: kb}).Handler()
	return h, store, kb, agg
}

func getLooks(t *testing.T, h http.Handler) map[string]json.RawMessage {
	t.Helper()
	rec := do(t, h, "GET", "/v1/looks", "Bearer "+testToken, "")
	var out map[string]json.RawMessage
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("GET /v1/looks 得到 %d：%s", rec.Code, rec.Body.String())
	}
	return out
}

func TestLooksNeedToken(t *testing.T) {
	h, _, _, _ := looksServer(t)
	for _, c := range []struct{ m, p string }{
		{"GET", "/v1/looks"}, {"PUT", "/v1/looks"}, {"POST", "/v1/demo"}, {"POST", "/v1/preview/keyboard"},
	} {
		if rec := do(t, h, c.m, c.p, "", `{}`); rec.Code != 401 {
			t.Fatalf("%s %s 没带 token 应该 401，得到 %d", c.m, c.p, rec.Code)
		}
	}
}

// is 判断点阵上的效果是不是 want 烤成帧之后的样子。
// 点阵库里现在只有逐帧动画，光看 Kind 分不出转圈和对号，要比帧。
func is(got, want core.Intent) bool {
	if want.Kind == core.IntentProgress || want.Kind == core.IntentOff {
		return got.Kind == want.Kind
	}
	return got.Kind == core.IntentFrames && reflect.DeepEqual(got.Frames, core.Bake(want).Frames)
}

func TestLooksGetShape(t *testing.T) {
	h, _, _, agg := looksServer(t)
	// 正在上报的陌生来源也要能在事件里选到
	agg.Put(core.Event{Source: "my-ci", Kind: core.KindBusy, At: time.Now(), TTL: time.Minute})

	out := getLooks(t, h)
	for _, k := range []string{"kinds", "matrix_effects", "keys_effects", "grid", "matrix_templates", "matrix_presets", "sources", "matrix", "keys", "scenes", "events"} {
		if _, ok := out[k]; !ok {
			t.Errorf("响应里缺 %q", k)
		}
	}
	if _, ok := out["version"]; ok {
		t.Error("version 是落盘用的，不该出现在接口里")
	}
	src := string(out["sources"])
	if !strings.Contains(src, `"claude-code"`) || !strings.Contains(src, `"my-ci"`) {
		t.Errorf("来源里应该有内置的和正在上报的：%s", src)
	}
	if strings.Contains(string(out["kinds"]), "busy_claude") {
		t.Error("busy_claude 已经不是一种状态了")
	}
}

func TestLooksPut(t *testing.T) {
	h, store, _, _ := looksServer(t)
	bearer := "Bearer " + testToken
	cur := getLooks(t, h)
	body := func(edit func(m map[string]json.RawMessage)) string {
		m := map[string]json.RawMessage{}
		for _, k := range []string{"matrix", "keys", "scenes", "events"} {
			m[k] = cur[k]
		}
		edit(m)
		raw, _ := json.Marshal(m)
		return string(raw)
	}

	// 原样存回去应该成功；多带的可选项字段不该碍事
	if rec := do(t, h, "PUT", "/v1/looks", bearer, body(func(map[string]json.RawMessage) {})); rec.Code != 200 {
		t.Fatalf("原样存回应该成功，得到 %d：%s", rec.Code, rec.Body.String())
	}

	// 加一条带来源的事件并排到最前
	ok := body(func(m map[string]json.RawMessage) {
		m["events"] = json.RawMessage(`[{"sources":["codex"],"kind":"busy","scene":"s-done"}]`)
	})
	if rec := do(t, h, "PUT", "/v1/looks", bearer, ok); rec.Code != 200 {
		t.Fatalf("得到 %d：%s", rec.Code, rec.Body.String())
	}
	a := core.Aggregate{Kind: core.KindBusy, Events: []core.Event{{Source: "codex", Kind: core.KindBusy}}}
	if got := store.Get().Look(a).Matrix; !is(got, core.Intent{Kind: core.IntentCheck}) {
		t.Fatalf("新事件应该立刻生效，得到 %s", got.Kind)
	}

	before, _ := json.Marshal(store.Get())
	for name, bad := range map[string]string{
		"漏了一个库":   `{"matrix":[],"keys":[],"scenes":[]}`,
		"悬空引用":    body(func(m map[string]json.RawMessage) { m["matrix"] = json.RawMessage(`[]`) }),
		"不是 JSON": `{`,
	} {
		if rec := do(t, h, "PUT", "/v1/looks", bearer, bad); rec.Code != 400 {
			t.Errorf("%s：应该 400，得到 %d", name, rec.Code)
		}
	}
	if after, _ := json.Marshal(store.Get()); string(after) != string(before) {
		t.Fatal("被拒绝的请求不该改动灯效")
	}
}

func TestDemoByID(t *testing.T) {
	h, store, _, _ := looksServer(t)
	bearer := "Bearer " + testToken
	busy := core.Aggregate{Kind: core.KindBusy}

	if rec := do(t, h, "POST", "/v1/demo", bearer, `{"keys":"k-done","seconds":5}`); rec.Code != 204 {
		t.Fatalf("得到 %d：%s", rec.Code, rec.Body.String())
	}
	if l, _ := store.Resolve(busy, time.Now()); l.Keys.Kind != core.IntentFill || l.Matrix.Kind != core.IntentOff {
		t.Fatalf("只试背光效果时点阵应该不显示，得到 %+v", l)
	}
	if rec := do(t, h, "POST", "/v1/demo", bearer, `{"scene":"s-failed"}`); rec.Code != 204 {
		t.Fatalf("得到 %d", rec.Code)
	}
	if l, _ := store.Resolve(busy, time.Now()); !is(l.Matrix, core.Intent{Kind: core.IntentCross}) || l.Keys.Kind != core.IntentBurst {
		t.Fatalf("试场景时两个面都该有，得到 %s %s", l.Matrix.Kind, l.Keys.Kind)
	}
	for _, bad := range []string{`{}`, `{"scene":"nope"}`, `{"scene":"s-done","keys":"k-done"}`, `{"kind":"done"}`} {
		if rec := do(t, h, "POST", "/v1/demo", bearer, bad); rec.Code != 400 {
			t.Errorf("%s 应该 400，得到 %d", bad, rec.Code)
		}
	}
}

func TestPreviewKeyboard(t *testing.T) {
	h, _, kb, _ := looksServer(t)
	bearer := "Bearer " + testToken

	rec := do(t, h, "POST", "/v1/preview/keyboard", bearer,
		`{"matrix":{"effect":"spinner","color":"#008cff"},"keys":{"effect":"rainbow"}}`)
	var out struct {
		IntervalMs int64 `json:"interval_ms"`
		Frames     []map[string]struct {
			W     int    `json:"w"`
			Count int    `json:"count"`
			Pix   string `json:"pix"`
		} `json:"frames"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("得到 %d：%s", rec.Code, rec.Body.String())
	}
	if out.IntervalMs != 66 || len(out.Frames) != 2 {
		t.Fatalf("帧数和间隔应该照键盘入口给的回，得到 %+v", out)
	}
	if f := out.Frames[0]; f["matrix"].W != 6 || f["keys"].Count != 2 || len(f["keys"].Pix) != 12 {
		t.Fatalf("每帧的形状应该和 /v1/keyboard/frame 一样，得到 %+v", f)
	}
	if !is(kb.previewed.Matrix, core.Intent{Kind: core.IntentSpinner}) || kb.previewed.Keys.Kind != core.IntentRainbow {
		t.Fatalf("两个效果都该传到渲染那边，得到 %s %s", kb.previewed.Matrix.Kind, kb.previewed.Keys.Kind)
	}

	// null 的那一面按不显示处理
	if rec := do(t, h, "POST", "/v1/preview/keyboard", bearer, `{"matrix":null,"keys":{"effect":"sweep","color":"#ff0000"}}`); rec.Code != 200 {
		t.Fatalf("得到 %d：%s", rec.Code, rec.Body.String())
	}
	if kb.previewed.Matrix.Kind != core.IntentOff || kb.previewed.Keys.Kind != core.IntentSweep {
		t.Fatalf("得到 %+v", kb.previewed)
	}
	// 效果放错库要拒绝
	for _, bad := range []string{
		`{"matrix":{"effect":"rainbow"}}`,
		`{"keys":{"effect":"spinner","color":"#000000"}}`,
		`{"keys":{"effect":"sweep","color":"red"}}`,
	} {
		if rec := do(t, h, "POST", "/v1/preview/keyboard", bearer, bad); rec.Code != 400 {
			t.Errorf("%s 应该 400，得到 %d", bad, rec.Code)
		}
	}
}
