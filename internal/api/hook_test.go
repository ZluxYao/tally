package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/ZluxYao/tally/internal/core"
)

func TestHook(t *testing.T) {
	bearer := "Bearer " + testToken
	cases := []struct {
		name     string
		path     string
		auth     string
		body     string
		wantCode int
		wantKind core.Kind // 空表示不检查聚合结果
		wantKey  string
	}{
		{"Claude 的 session_id 取作会话 key", "/v1/hook/claude-code/busy", bearer,
			`{"session_id":"s1","hook_event_name":"UserPromptSubmit"}`, http.StatusNoContent, core.KindBusy, "s1"},
		{"Codex 的 thread_id 也认", "/v1/hook/codex/waiting", bearer,
			`{"thread_id":"t9"}`, http.StatusNoContent, core.KindWaiting, "t9"},
		{"body 不是 JSON 也照收，只是合成一路", "/v1/hook/claude-code/done", bearer,
			`not json`, http.StatusNoContent, core.KindDone, ""},
		{"空 body 也照收", "/v1/hook/claude-code/busy", bearer,
			``, http.StatusNoContent, core.KindBusy, ""},
		{"不认识的动作返回 400", "/v1/hook/claude-code/explode", bearer,
			`{}`, http.StatusBadRequest, "", ""},
		{"没带 token 被拒", "/v1/hook/claude-code/busy", "",
			`{}`, http.StatusUnauthorized, "", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, agg := newTestServer()
			rec := do(t, srv.Handler(), http.MethodPost, c.path, c.auth, c.body)
			if rec.Code != c.wantCode {
				t.Fatalf("状态码 = %d，期望 %d，响应: %s", rec.Code, c.wantCode, rec.Body.String())
			}
			// 204 必须没有响应体：Claude Code 会把 UserPromptSubmit hook 的 stdout 塞进模型上下文
			if c.wantCode == http.StatusNoContent && rec.Body.Len() != 0 {
				t.Fatalf("204 不该带响应体，实际: %q", rec.Body.String())
			}
			if c.wantKind == "" {
				return
			}
			snap := agg.Snapshot(time.Now())
			if snap.Kind != c.wantKind || len(snap.Events) != 1 {
				t.Fatalf("聚合结果 = %s（%d 条），期望 %s（1 条）", snap.Kind, len(snap.Events), c.wantKind)
			}
			ev := snap.Events[0]
			if ev.Key != c.wantKey {
				t.Errorf("Key = %q，期望 %q", ev.Key, c.wantKey)
			}
			if ev.TTL != hookTTL {
				t.Errorf("TTL = %v，期望 %v：hook 事件必须会过期，否则进程被杀后屏幕永远停在原状态", ev.TTL, hookTTL)
			}
		})
	}
}

func TestHookEndClearsSession(t *testing.T) {
	srv, agg := newTestServer()
	h := srv.Handler()
	bearer := "Bearer " + testToken

	do(t, h, http.MethodPost, "/v1/hook/claude-code/busy", bearer, `{"session_id":"s1"}`)
	rec := do(t, h, http.MethodPost, "/v1/hook/claude-code/end", bearer, `{"session_id":"s1"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("状态码 = %d", rec.Code)
	}
	// end 是清掉这一路，而不是亮对号
	if snap := agg.Snapshot(time.Now()); snap.Kind != core.KindIdle {
		t.Fatalf("end 之后应回到 idle，实际 %s", snap.Kind)
	}
}
