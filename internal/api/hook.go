package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/ZluxYao/tally/internal/core"
)

// hookTTL 是 hook 上报状态的存活时间。
//
// hook 只在状态变化时触发，agent 进程被强杀时不会有任何收尾事件。
// 不给 TTL 的话，屏幕会永远停在「在忙」上。一小时是前身项目跑下来的值：
// 足够盖住一轮很长的任务，又不至于让一个死掉的会话占着屏幕一整天。
const hookTTL = time.Hour

// hookActions 把 URL 里的动作名映射成事件类型。
//
// 多出一个 end：会话结束时清掉这一路，**不**亮对号——
// 用户主动关掉的会话不需要「干完了」的提示。
var hookActions = map[string]core.Kind{
	"busy":    core.KindBusy,
	"waiting": core.KindWaiting,
	"done":    core.KindDone,
	"failed":  core.KindFailed,
	"end":     core.KindIdle,
}

// sessionFields 是各家 agent 在 hook JSON 里放会话 id 的字段名，按顺序取第一个非空的。
// Claude Code 用 session_id，Codex 的不同事件用过 thread_id / session_id 等几种写法。
var sessionFields = []string{
	"session_id", "sessionId", "thread_id", "threadId", "conversation_id", "conversationId",
}

// handleHook 收 agent hook 原样转发过来的 JSON：POST /v1/hook/{source}/{action}。
//
// 为什么不让 hook 直接调 /v1/event：那样 hook 得先从 stdin 里把会话 id 抠出来、
// 再拼一个新 JSON，就又需要 node/jq/PowerShell 之类的东西，而各平台各 shell
// 能用的工具不一样。现在 hook 只要一行 `curl.exe --data-binary @-`，解析放服务端做。
//
// 成功回 204、没有响应体，这一点不能改：Claude Code 会把 UserPromptSubmit
// hook 的 stdout 塞进模型上下文，回一段 JSON 就等于每轮对话都往上下文里灌一条状态。
func (s *Server) handleHook(w http.ResponseWriter, r *http.Request) {
	source := r.PathValue("source")
	action := r.PathValue("action")

	kind, ok := hookActions[action]
	if !ok && action != hookAutoAction {
		writeError(w, http.StatusBadRequest,
			fmt.Sprintf("不认识的 hook 动作 %q，可用：auto、busy、waiting、done、failed、end。", action))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "hook 请求体太大或读取失败。")
		return
	}

	if action == hookAutoAction {
		var publish bool
		kind, publish, err = autoHookKind(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if !publish {
			// 有意忽略的事件同样回 204 无响应体，理由见本函数注释。
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}

	ev := core.Event{
		Source: source,
		Kind:   kind,
		Key:    sessionKey(raw),
		At:     time.Now(),
		TTL:    hookTTL,
	}

	s.Publish(ev)
	w.WriteHeader(http.StatusNoContent)
}

// sessionKey 从 hook JSON 里取会话 id。
//
// 取不到（空 body、不是 JSON、字段名没见过）就返回空串，而不是报错：
// 那样整个 source 合成一路，多会话并发时状态会互相覆盖，但至少屏幕还在工作。
// 因为解析不了一个字段就让屏幕不亮，是更糟的结果。
func sessionKey(raw []byte) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	for _, f := range sessionFields {
		if v, ok := m[f].(string); ok && v != "" {
			return v
		}
	}
	return ""
}
