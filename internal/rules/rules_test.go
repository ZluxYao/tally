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

func TestSetJSON(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		wantErr string // 空表示应当成功
	}{
		{"只写一个状态，其余保持预设", `{"busy":{"effect":"breathe","color":"#ff00ff"}}`, ""},
		{"不认识的状态被拒", `{"sleeping":{"effect":"solid","color":"#ffffff"}}`, "不认识的状态"},
		{"不存在的效果被拒", `{"busy":{"effect":"fireworks","color":"#ffffff"}}`, "效果"},
		{"颜色格式不对被拒", `{"busy":{"effect":"solid","color":"red"}}`, "#rrggbb"},
		{"周期填成负数被拒", `{"busy":{"effect":"spinner","color":"#ffffff","period_ms":-1}}`, "周期"},
		{"自己画却一格没点被拒", `{"busy":{"effect":"pattern","color":"#ffffff"}}`, "至少要点亮一格"},
		{"格子画出画板被拒", `{"busy":{"effect":"pattern","color":"#ffffff","cells":[[6,0]]}}`, "超出"},
		{"动画库里没有的动画被拒", `{"busy":{"effect":"anim","color":"#ffffff","anim":"nope"}}`, "不在动画库里"},
		{"选了动画库却没说哪一个被拒", `{"busy":{"effect":"anim","color":"#ffffff"}}`, "不在动画库里"},
		{"同一格点两次被拒", `{"busy":{"effect":"pattern","color":"#ffffff","cells":[[1,1],[1,1]]}}`, "两次"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var s Set
			err := json.Unmarshal([]byte(c.in), &s)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("错误 = %v，期望包含 %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := s.ByKind[core.KindBusy]; got.Kind != core.IntentBreathe || got.Color != (core.RGB{R: 255, B: 255}) {
				t.Errorf("busy = %+v", got)
			}
			// 老规则文件里没写的状态不能变成「什么都不显示」
			if got := s.ByKind[core.KindDone].Kind; got != core.IntentCheck {
				t.Errorf("没写的 done 应保持预设对号，实际 %s", got)
			}
			// 写出去再读回来不走样
			raw, _ := json.Marshal(s)
			var back Set
			if err := json.Unmarshal(raw, &back); err != nil || !reflect.DeepEqual(back.ByKind[core.KindBusy], s.ByKind[core.KindBusy]) {
				t.Errorf("往返后不一致: %v %s", err, raw)
			}
		})
	}
}

func TestStore(t *testing.T) {
	now := time.Now()
	busy := core.Aggregate{Kind: core.KindBusy, Since: now.Add(-time.Minute)}

	t.Run("试一下期间盖住真实状态，到点恢复", func(t *testing.T) {
		st := NewStore(Default(), nil)
		st.Demo(core.KindDone, 4*time.Second, now)
		if in, since := st.Resolve(busy, now.Add(time.Second)); in.Kind != core.IntentCheck || !since.Equal(now) {
			t.Fatalf("试的时候应显示对号、动画从点下去那一刻算起，实际 %s %v", in.Kind, since)
		}
		if in, _ := st.Resolve(busy, now.Add(5*time.Second)); in.Kind != core.IntentSpinner {
			t.Fatalf("到点后应回到真实状态，实际 %s", in.Kind)
		}
	})

	t.Run("落盘失败时规则不生效", func(t *testing.T) {
		st := NewStore(Default(), func(Set) error { return errors.New("盘满了") })
		next := Default()
		next.ByKind[core.KindBusy] = core.Intent{Kind: core.IntentSolid}
		if err := st.Put(next); err == nil {
			t.Fatal("应当报错")
		}
		if got := st.Get().ByKind[core.KindBusy].Kind; got != core.IntentSpinner {
			t.Fatalf("没存成功屏幕就不该变，实际 %s", got)
		}
	})
}

func TestOnlyClaudeBusyUsesClaudeEffect(t *testing.T) {
	s := Default()
	busy := func(src string) core.Event { return core.Event{Source: src, Kind: core.KindBusy} }
	cases := []struct {
		name   string
		events []core.Event
		want   core.IntentKind
	}{
		{"只有 Claude Code 在忙", []core.Event{busy("claude-code")}, core.IntentAnim},
		{"Claude Code 和 Claude 桌面一起忙", []core.Event{busy("claude-code"), busy("claude")}, core.IntentAnim},
		{"Codex 也在忙就用普通转圈", []core.Event{busy("claude-code"), busy("codex")}, core.IntentSpinner},
		{"别家只是干完了不算", []core.Event{busy("claude-code"), {Source: "codex", Kind: core.KindDone}}, core.IntentAnim},
		{"只有别家在忙", []core.Event{busy("codex")}, core.IntentSpinner},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := s.Intent(core.Aggregate{Kind: core.KindBusy, Events: c.events}).Kind
			if got != c.want {
				t.Fatalf("效果 = %s，期望 %s", got, c.want)
			}
		})
	}
}

func TestAnimRuleRoundTrip(t *testing.T) {
	var s Set
	if err := json.Unmarshal([]byte(`{"done":{"effect":"anim","color":"#00ff78","anim":"spark_entrance"},"busy":{"effect":"spinner","color":"#008cff","anim":"spark_writing"}}`), &s); err != nil {
		t.Fatal(err)
	}
	if got := s.ByKind[core.KindDone]; got.Kind != core.IntentAnim || got.Anim != "spark_entrance" {
		t.Fatalf("done = %+v", got)
	}
	// 别的效果顺手带过来的 anim 要丢掉，不然换回动画库时会冒出一个没选过的动画
	if got := s.ByKind[core.KindBusy].Anim; got != "" {
		t.Fatalf("转圈不该带着 anim=%q", got)
	}
	raw, _ := json.Marshal(s)
	var back Set
	if err := json.Unmarshal(raw, &back); err != nil || back.ByKind[core.KindDone].Anim != "spark_entrance" {
		t.Fatalf("往返后不一致: %v %s", err, raw)
	}
}
