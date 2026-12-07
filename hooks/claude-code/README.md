# Claude Code 接入

把下面的 `hooks` 合并进 `~/.claude/settings.json` 已有的 `"hooks"` 里（没有就整段加上），重开会话生效。

所有事件用**同一条命令**，打到 `/v1/hook/claude-code/auto`：服务端读 Claude Code 原样转发的
hook JSON，按事件名决定亮什么。以后映射要细分，改 tally 就行，不用再动这份配置。
映射表见 [docs/adding-a-source.md](../../docs/adding-a-source.md#auto-的映射)。

先把 `<TOKEN>` 换成你的 token（在 tally 配置目录的 `config.json` 里，`"token"` 字段；
桌面版界面的「接入」页生成的片段已经填好了）。端口默认 3456，改过的话一并换掉。

## Windows

PowerShell 里 `curl` 是 `Invoke-WebRequest` 的别名，所以必须写 `curl.exe`；丢弃输出用 `NUL`。

```json
{
  "hooks": {
    "UserPromptSubmit": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "PreToolUse": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "PostToolUse": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "PostToolUseFailure": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "PermissionRequest": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "Notification": [
      { "matcher": "permission_prompt|elicitation_dialog", "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "Stop": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "StopFailure": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "SessionEnd": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ]
  }
}
```

## macOS / Linux

同上，只是命令换成 `curl` 和 `/dev/null`：

```json
{
  "hooks": {
    "UserPromptSubmit": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "PreToolUse": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "PostToolUse": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "PostToolUseFailure": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "PermissionRequest": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "Notification": [
      { "matcher": "permission_prompt|elicitation_dialog", "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "Stop": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "StopFailure": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ],
    "SessionEnd": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto", "timeout": 5 }] }
    ]
  }
}
```

## 几个看着多余但别删的地方

- **`-o NUL` / `-o /dev/null`**：Claude Code 会把 `UserPromptSubmit` hook 的 stdout 塞进模型上下文。
  tally 成功时回 204 不带响应体，但出错时会回一段中文 JSON，丢掉输出才不会污染对话。
- **`-m 2`**：tally 没开时 curl 两秒内放弃，不拖慢 agent。
- **`Notification` 的 matcher**：不加的话，一轮结束后闲置 60 秒的「等你输入」提醒也会发过来。
  服务端其实也会忽略这类通知，matcher 只是让它连 curl 都不必跑。
- **`PreToolUse` / `PostToolUse` 也要配**：用户批准权限之后没有专门的事件，
  要靠下一次工具调用把「等你」顶回「在忙」。
- **`PermissionRequest` 和 `Notification` 都报「等你」**：两者会同时触发，重复无害；
  哪个版本只有其中一个也照样能亮。

## 已经装过旧版（每个事件一个显式动作）的

旧的 `/v1/hook/claude-code/busy` 之类照样能用，不用急着换。换成 auto 的好处是：
能分出「在向你提问」（`AskUserQuestion`、`ExitPlanMode`）和「出错停下」（`StopFailure`）。
换的时候把旧条目删掉，别两份并存。
