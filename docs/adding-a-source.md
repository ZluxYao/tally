# 接入一个状态来源

任何能发 HTTP 请求的东西都能让 tally 亮灯：AI agent、CI、构建脚本、长任务。
接入只走本机环回 HTTP（`http://127.0.0.1:3456`），不要用共享目录传状态，原因见 AGENTS.md 硬规矩 4。

## 先拿到 token

所有 `/v1/*` 请求都要带请求头 `Authorization: Bearer <TOKEN>`。

token 在 tally 配置目录的 `config.json` 里（`"token"` 字段）：

| 平台 | 配置目录 |
|---|---|
| Windows | `%AppData%\tally` |
| macOS | `~/Library/Application Support/tally` |
| Linux | `$XDG_CONFIG_HOME/tally`，默认 `~/.config/tally` |

token 首次启动时随机生成，之后保持不变；它会被写进 hook 命令行，换掉就得重装所有 hook。
别把它贴到公开的地方，下文例子里一律用 `<TOKEN>` 占位。

## Windows 上一定写 `curl.exe`

PowerShell 里 `curl` 是 `Invoke-WebRequest` 的别名，参数完全不同。下文 Windows 例子都写 `curl.exe`，
丢弃输出用 `-o NUL`；macOS / Linux 写 `curl` 和 `-o /dev/null`。

## 两种方式

### 方式一：agent hook —— `POST /v1/hook/{source}/{action}`

适合 Claude Code、Codex 这类会把 hook 事件以 JSON 写进 stdin 的 agent。
hook 命令只需一行 curl，用 `--data-binary @-` 把 stdin **原样**转发过来，解析在服务端做，
不需要 jq / node / python。

- `{source}`：稳定的来源 id，例如 `claude-code`、`codex`
- `{action}`：
  - **`auto`（推荐）**：服务端读 JSON 里的 `hook_event_name` 等字段自己决定状态，见下文映射表。
    所有事件配同一条命令，映射以后改服务端即可，不用改用户配置
  - 显式动作 `busy` / `waiting` / `done` / `failed` / `end`：URL 写死状态，body 只用来取会话 id

```powershell
# Windows：所有事件都配这一条
curl.exe -s -m 2 -o NUL -X POST -H "Authorization: Bearer <TOKEN>" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto
```

```sh
# macOS / Linux
curl -s -m 2 -o /dev/null -X POST -H "Authorization: Bearer <TOKEN>" --data-binary @- http://127.0.0.1:3456/v1/hook/claude-code/auto
```

成功一律回 **204、无响应体**（包括被有意忽略的事件）。这点不会改：Claude Code 会把
`UserPromptSubmit` hook 的 stdout 塞进模型上下文。出错时回 4xx 和一段中文 JSON 说明，
所以命令里仍要 `-o NUL` / `-o /dev/null`。

hook 事件的 TTL 固定为一小时，会话 id 自动从 JSON 里取（见下文「TTL 和 Key」）。

完整可粘贴的配置：[hooks/claude-code](../hooks/claude-code/README.md)、[hooks/codex](../hooks/codex/README.md)。

#### auto 的映射

Claude Code 的事件名；Codex 同名事件同样适用。

| `hook_event_name` | 条件 | 状态 |
|---|---|---|
| `UserPromptSubmit` | | busy |
| `PostToolUse`、`PostToolUseFailure` | | busy |
| `PreToolUse` | `tool_name` 是 `AskUserQuestion`、`ExitPlanMode`、`request_user_input`、`functions.request_user_input` | waiting |
| `PreToolUse` | 其它工具 | busy |
| `PermissionRequest` | | waiting |
| `Notification` | `notification_type` 是 `permission_prompt` 或 `elicitation_dialog` | waiting |
| `Notification` | 其它类型（如闲置提醒） | 忽略，204 |
| `Stop` | | done |
| `StopFailure` | | failed |
| `SessionEnd` | | 清掉这一路（不亮对号） |
| 其它事件名 | | 忽略，204 |
| body 不是 JSON 对象，或没有 `hook_event_name` | | 400 |

为什么 `PreToolUse` / `PostToolUse` 也要报 busy：用户批准权限之后没有专门的事件，
要靠下一次工具调用把「等你」顶回「在忙」。不认识的事件回 204 而不是报错：agent 以后加新事件，
用户照样配上也不会让 hook 开始报错。

### 方式二：任意脚本 —— `POST /v1/event`

适合 CI、构建、自己写的脚本：自己拼一个 JSON 发过来。请求体字段：

| 字段 | 必填 | 说明 |
|---|---|---|
| `source` | 是 | 稳定的来源 id，例如 `github-actions`、`nightly-build` |
| `kind` | 是 | `busy`、`waiting`、`done`、`failed`、`progress`、`idle` 之一；`idle` 清掉这一路的记录 |
| `key` | 否 | 并发单元 id（任务 id、会话 id），见下文 |
| `ttl` | 否 | 秒；省略或 0 表示不过期，负数报错。**强烈建议给** |
| `progress` | 否 | 0 到 1 的小数，60% 填 `0.6` |
| `data` | 否 | 字符串到字符串的附加信息，只放状态，别塞日志正文 |

不收事件时间：一律取服务端时间，避免跑偏的时钟把「忙了多久」算成负数。
请求体上限 64 KiB。成功回 200 和当前聚合状态（JSON），方便一眼确认有没有上屏。

```powershell
# Windows PowerShell：单引号里的 JSON 原样传给 curl.exe
curl.exe -s -X POST -H "Authorization: Bearer <TOKEN>" -H "Content-Type: application/json" -d '{\"source\":\"nightly-build\",\"kind\":\"busy\",\"key\":\"job-42\",\"ttl\":3600}' http://127.0.0.1:3456/v1/event
```

```sh
# macOS / Linux
curl -s -X POST -H "Authorization: Bearer <TOKEN>" -H "Content-Type: application/json" \
  -d '{"source":"nightly-build","kind":"done","key":"job-42","ttl":600}' \
  http://127.0.0.1:3456/v1/event
```

PowerShell 5.1 把参数传给原生程序时会吃掉 JSON 里的双引号，所以上面写成 `\"`；
嫌麻烦就把 JSON 写进文件再 `-d "@body.json"`。

不想拼 JSON 的脚本也可以直接用方式一的显式动作，body 留空即可：

```sh
curl -s -m 2 -o /dev/null -X POST -H "Authorization: Bearer <TOKEN>" http://127.0.0.1:3456/v1/hook/nightly-build/done
```

此时 TTL 固定一小时，没有 key（整个 source 算一路）。

## TTL 和 Key

- **TTL**：事件的存活时间。来源崩了、被强杀、hook 来不及发收尾事件时，过期后屏幕自己恢复，
  不会永远停在「在忙」。所有会中途死掉的来源都该给 TTL
- **Key**：同一个 source 下区分多路并发（多个会话、多个任务）。聚合层按 `source + key` 分别记状态；
  不给 key 时整个 source 合成一路，后到的状态会覆盖先到的。hook 方式会依次从 JSON 里找
  `session_id`、`sessionId`、`thread_id`、`threadId`、`conversation_id`、`conversationId` 当 key

## 隐私

hook 方式下 agent 转发的 JSON 里有提示词、命令、工具参数，tally **只取**这几样，其余直接丢弃，
不保存、不写日志：

- `hook_event_name`（事件名）
- `tool_name`（工具名，仅 auto 用来判断是否在向用户提问）
- `notification_type`（通知类型，仅 auto 用）
- 会话 id（上面列的几个字段之一）

API 只绑 `127.0.0.1`，不回任何 CORS 头，网页无法跨源调用；token 不会出现在 tally 的日志里。

## 写成内置 Source

如果要在 tally 进程内部轮询某个服务（例如 CI 状态），而不是让外部推送，按 AGENTS.md
「新增一个 Source」实现 `source.Source`：事件必须带 TTL，并发单元填进 `Event.Key`。
示例域名请用 `example.com`。
