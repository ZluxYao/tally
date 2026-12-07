# Codex 接入

**桌面版 tally 启动时会自动把 hook 合并进 `~/.codex/hooks.json`**（设了 `CODEX_HOME` 就是那个目录），
一般不用手动配。下面是手动配置或无头 `tallyd` 场景用的完整片段。

所有事件用**同一条命令**，打到 `/v1/hook/codex/auto`：服务端读 Codex 原样转发的 hook JSON，
按事件名决定亮什么。映射表见 [docs/adding-a-source.md](../../docs/adding-a-source.md#auto-的映射)。

先把 `<TOKEN>` 换成你的 token（在 tally 配置目录的 `config.json` 里，`"token"` 字段）。
端口默认 3456，改过的话一并换掉。

**配好或命令有改动之后**，在 Codex 终端版里输入 `/hooks`，审阅并信任这些命令，否则 Codex 不会执行它们。

## Windows

PowerShell 里 `curl` 是 `Invoke-WebRequest` 的别名，所以必须写 `curl.exe`；丢弃输出用 `NUL`。

```json
{
  "hooks": {
    "UserPromptSubmit": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 5 }] }
    ],
    "PreToolUse": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 5 }] }
    ],
    "PostToolUse": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 5 }] }
    ],
    "PermissionRequest": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 5 }] }
    ],
    "Stop": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 5 }] }
    ],
    "SessionEnd": [
      { "hooks": [{ "type": "command", "command": "curl.exe -s -m 2 -o NUL -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 3 }] }
    ]
  }
}
```

## macOS / Linux

```json
{
  "hooks": {
    "UserPromptSubmit": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 5 }] }
    ],
    "PreToolUse": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 5 }] }
    ],
    "PostToolUse": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 5 }] }
    ],
    "PermissionRequest": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 5 }] }
    ],
    "Stop": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 5 }] }
    ],
    "SessionEnd": [
      { "hooks": [{ "type": "command", "command": "curl -s -m 2 -o /dev/null -X POST -H \"Authorization: Bearer <TOKEN>\" --data-binary @- http://127.0.0.1:3456/v1/hook/codex/auto", "timeout": 3 }] }
    ]
  }
}
```

Codex 以后新增的事件（比如 `StopFailure`）也可以照样配上这一条命令：
tally 认识的会亮对应状态，不认识的回 204 直接忽略，不会让 hook 报错。

## 和桌面版自动接入的关系

目前桌面版自动写入的仍是**每个事件一个显式动作**的旧形式（`/v1/hook/codex/busy` 等），
它只认得并更新自己生成的那几条命令。如果你手动换成了上面的 auto 版本，
请把旧的那几条删掉，否则同一个事件会报两次；但桌面版下次启动时发现旧条目不在，
会把它们**重新加回来**。在自动接入改成 auto 之前，手动切换意义不大，建议维持自动接入的配置。

## 几个看着多余但别删的地方

- **`-o NUL` / `-o /dev/null`**：出错时 tally 会回一段中文 JSON，丢掉输出才不会混进 agent 的输出里。
- **`-m 2`**：tally 没开时 curl 两秒内放弃，不拖慢 agent。
- **`PreToolUse` / `PostToolUse` 也要配**：用户批准权限之后没有专门的事件，
  要靠下一次工具调用把「等你」顶回「在忙」。
