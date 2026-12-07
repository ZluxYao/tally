package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
)

func TestAutoHookKind(t *testing.T) {
	cases := []struct {
		name        string
		body        string
		wantKind    core.Kind
		wantPublish bool
		wantErr     bool
	}{
		{"UserPromptSubmit 报 busy", `{"hook_event_name":"UserPromptSubmit","prompt":"秘密"}`, core.KindBusy, true, false},
		{"PostToolUse 报 busy", `{"hook_event_name":"PostToolUse","tool_name":"Bash"}`, core.KindBusy, true, false},
		{"PostToolUseFailure 报 busy", `{"hook_event_name":"PostToolUseFailure","tool_name":"Bash"}`, core.KindBusy, true, false},
		{"PreToolUse 普通工具报 busy", `{"hook_event_name":"PreToolUse","tool_name":"Bash"}`, core.KindBusy, true, false},
		{"PreToolUse 没有工具名也报 busy", `{"hook_event_name":"PreToolUse"}`, core.KindBusy, true, false},
		{"PreToolUse AskUserQuestion 报 waiting", `{"hook_event_name":"PreToolUse","tool_name":"AskUserQuestion"}`, core.KindWaiting, true, false},
		{"PreToolUse ExitPlanMode 报 waiting", `{"hook_event_name":"PreToolUse","tool_name":"ExitPlanMode"}`, core.KindWaiting, true, false},
		{"Codex request_user_input 报 waiting", `{"hook_event_name":"PreToolUse","tool_name":"request_user_input"}`, core.KindWaiting, true, false},
		{"Codex functions.request_user_input 报 waiting", `{"hook_event_name":"PreToolUse","tool_name":"functions.request_user_input"}`, core.KindWaiting, true, false},
		{"PermissionRequest 报 waiting", `{"hook_event_name":"PermissionRequest","tool_name":"Bash"}`, core.KindWaiting, true, false},
		{"权限确认通知报 waiting", `{"hook_event_name":"Notification","notification_type":"permission_prompt"}`, core.KindWaiting, true, false},
		{"elicitation 通知报 waiting", `{"hook_event_name":"Notification","notification_type":"elicitation_dialog"}`, core.KindWaiting, true, false},
		{"闲置提醒忽略", `{"hook_event_name":"Notification","notification_type":"idle_prompt"}`, "", false, false},
		{"没有类型的通知忽略", `{"hook_event_name":"Notification"}`, "", false, false},
		{"Stop 报 done", `{"hook_event_name":"Stop"}`, core.KindDone, true, false},
		{"StopFailure 报 failed", `{"hook_event_name":"StopFailure"}`, core.KindFailed, true, false},
		{"SessionEnd 清掉这一路", `{"hook_event_name":"SessionEnd"}`, core.KindIdle, true, false},
		{"不认识的事件忽略", `{"hook_event_name":"SubagentStop"}`, "", false, false},
		{"不是 JSON 报错", `not json`, "", false, true},
		{"空 body 报错", ``, "", false, true},
		{"JSON 数组报错", `[1,2]`, "", false, true},
		{"没有 hook_event_name 报错", `{"session_id":"s1"}`, "", false, true},
		{"hook_event_name 不是字符串报错", `{"hook_event_name":3}`, "", false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kind, publish, err := autoHookKind([]byte(c.body))
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v，期望出错 = %v", err, c.wantErr)
			}
			if kind != c.wantKind || publish != c.wantPublish {
				t.Fatalf("得到 (%q, %v)，期望 (%q, %v)", kind, publish, c.wantKind, c.wantPublish)
			}
		})
	}
}

func TestHookAuto(t *testing.T) {
	bearer := "Bearer " + testToken
	cases := []struct {
		name     string
		body     string
		wantCode int
		wantKind core.Kind // 空表示不该发事件
		wantKey  string
	}{
		{"Claude 的 session_id 取作 key", `{"session_id":"s1","hook_event_name":"UserPromptSubmit"}`,
			http.StatusNoContent, core.KindBusy, "s1"},
		{"Codex 的 thread_id 取作 key", `{"thread_id":"t9","hook_event_name":"PermissionRequest"}`,
			http.StatusNoContent, core.KindWaiting, "t9"},
		{"没有会话 id 就合成一路", `{"hook_event_name":"StopFailure"}`,
			http.StatusNoContent, core.KindFailed, ""},
		{"提问工具报 waiting", `{"session_id":"s2","hook_event_name":"PreToolUse","tool_name":"AskUserQuestion"}`,
			http.StatusNoContent, core.KindWaiting, "s2"},
		{"闲置提醒回 204 不发事件", `{"session_id":"s1","hook_event_name":"Notification","notification_type":"idle_prompt"}`,
			http.StatusNoContent, "", ""},
		{"不认识的事件回 204 不发事件", `{"session_id":"s1","hook_event_name":"SomethingNew"}`,
			http.StatusNoContent, "", ""},
		{"不是 JSON 回 400", `not json`, http.StatusBadRequest, "", ""},
		{"没有事件名回 400", `{"session_id":"s1"}`, http.StatusBadRequest, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, agg := newTestServer()
			rec := do(t, srv.Handler(), http.MethodPost, "/v1/hook/claude-code/auto", bearer, c.body)
			if rec.Code != c.wantCode {
				t.Fatalf("状态码 = %d，期望 %d，响应: %s", rec.Code, c.wantCode, rec.Body.String())
			}
			// 204 必须没有响应体：Claude Code 会把 UserPromptSubmit hook 的 stdout 塞进模型上下文
			if c.wantCode == http.StatusNoContent && rec.Body.Len() != 0 {
				t.Fatalf("204 不该带响应体，实际: %q", rec.Body.String())
			}
			snap := agg.Snapshot(time.Now())
			if c.wantKind == "" {
				if len(snap.Events) != 0 {
					t.Fatalf("不该发事件，实际有 %d 条", len(snap.Events))
				}
				return
			}
			if snap.Kind != c.wantKind || len(snap.Events) != 1 {
				t.Fatalf("聚合结果 = %s（%d 条），期望 %s（1 条）", snap.Kind, len(snap.Events), c.wantKind)
			}
			ev := snap.Events[0]
			if ev.Source != "claude-code" || ev.Key != c.wantKey || ev.TTL != hookTTL {
				t.Errorf("事件 = %+v，期望 source=claude-code key=%q TTL=%v", ev, c.wantKey, hookTTL)
			}
		})
	}
}

func TestHookAutoSessionEndClears(t *testing.T) {
	srv, agg := newTestServer()
	h := srv.Handler()
	bearer := "Bearer " + testToken

	do(t, h, http.MethodPost, "/v1/hook/codex/auto", bearer, `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"Bash"}`)
	rec := do(t, h, http.MethodPost, "/v1/hook/codex/auto", bearer, `{"session_id":"s1","hook_event_name":"SessionEnd"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	if snap := agg.Snapshot(time.Now()); snap.Kind != core.KindIdle {
		t.Fatalf("SessionEnd 之后应回到 idle，实际 %s", snap.Kind)
	}
}
