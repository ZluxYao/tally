package api

import (
	"encoding/json"
	"errors"

	"github.com/ZluxYao/tally/internal/core"
)

// hookAutoAction 是「让服务端看 hook JSON 自己判断」的动作名：POST /v1/hook/{source}/auto。
//
// 显式动作把映射写死在用户的 hook 配置里，想细分（比如分出「在向用户提问」）就得
// 让每个用户改配置、在 Codex 里重新信任。auto 让所有事件配同一条 curl，映射改服务端就行。
const hookAutoAction = "auto"

// hookPayload 只声明我们要的三个字段。
//
// 刻意不解析成 map：hook JSON 里有提示词、命令、工具参数，解析到结构体时这些字段
// 直接被丢掉，不会被保存、也不会被谁顺手打进日志。会话 id 另由 sessionKey 取。
type hookPayload struct {
	HookEventName    string `json:"hook_event_name"`
	ToolName         string `json:"tool_name"`
	NotificationType string `json:"notification_type"`
}

// askUserTools 是「调用即表示在等用户回答」的工具。
// AskUserQuestion / ExitPlanMode 是 Claude Code 的，request_user_input 是 Codex 的
// （不同版本带或不带 functions. 前缀）。
var askUserTools = map[string]bool{
	"AskUserQuestion":              true,
	"ExitPlanMode":                 true,
	"request_user_input":           true,
	"functions.request_user_input": true,
}

// waitingNotifications 是真正需要用户处理的通知类型。
// 其它类型（典型是闲置 60 秒的「等你输入」）不能把刚画好的对号改成「等你」。
var waitingNotifications = map[string]bool{
	"permission_prompt":  true,
	"elicitation_dialog": true,
}

// errNoHookEvent 表示 body 不是 JSON 对象或没有 hook_event_name。
var errNoHookEvent = errors.New("auto 需要 agent 原样转发的 hook JSON，且其中要有 hook_event_name。" +
	"请确认 hook 命令用的是 --data-binary @-（把 stdin 原样发过来），或者改用显式动作 busy/waiting/done/failed/end。")

// autoHookKind 根据 hook JSON 决定事件类型。publish 为 false 表示这个事件不该改屏幕，
// 调用方应直接回 204。
//
// 不认识的事件名返回 publish=false 而不是报错：agent 以后加了新事件，
// 用户若把它也配上 auto，hook 不能因此开始报错。
func autoHookKind(raw []byte) (kind core.Kind, publish bool, err error) {
	var p hookPayload
	if json.Unmarshal(raw, &p) != nil || p.HookEventName == "" {
		return "", false, errNoHookEvent
	}
	switch p.HookEventName {
	case "UserPromptSubmit", "PostToolUse", "PostToolUseFailure":
		return core.KindBusy, true, nil
	case "PreToolUse":
		// 其它工具也要报 busy：用户批准权限后没有专门的事件，
		// 靠下一次工具调用把 waiting 顶回 busy。
		if askUserTools[p.ToolName] {
			return core.KindWaiting, true, nil
		}
		return core.KindBusy, true, nil
	case "PermissionRequest":
		return core.KindWaiting, true, nil
	case "Notification":
		if waitingNotifications[p.NotificationType] {
			return core.KindWaiting, true, nil
		}
		return "", false, nil
	case "Stop":
		return core.KindDone, true, nil
	case "StopFailure":
		return core.KindFailed, true, nil
	case "SessionEnd":
		// 清掉这一路，不亮对号，见 hookActions 里 end 的说明。
		return core.KindIdle, true, nil
	}
	return "", false, nil
}
