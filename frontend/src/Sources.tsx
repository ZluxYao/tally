import { useState } from 'react'
import { token, type Diag } from './api'
import { BTN, STATE_TEXT, ago } from './text'

// AGENT_HOOKS 是各家 agent 的 hook 接入方式。Claude Code 和 Codex 的 hooks 配置格式相同，
// 只是文件位置和事件名不同。
//
// Claude Code：所有事件配同一条命令，动作是 auto —— 服务端看 hook JSON 里的
// hook_event_name（以及工具名、通知类型）自己判断是 busy / waiting / done / failed / end。
// 这样以后细分状态只改服务端，用户不用再改配置。
//
// PreToolUse / PostToolUse 也要报，看着多余但不能删：用户批准权限之后没有专门的事件，
// 不靠下一次工具调用把这一路改回「正在干活」，屏幕会一直停在「等你」上直到这一轮结束。
// 另外 AskUserQuestion 这类「在问你」的工具也是从 PreToolUse 认出来的。
//
// Codex 暂时保持显式动作，不改成 auto：桌面版启动时会自动往 ~/.codex/hooks.json 写这五条
// 显式动作的命令（internal/config/codex.go）。界面要是给出 auto 版本，用户粘贴后会和自动写入的
// 旧条目并存，一个事件报两次；而且换了命令要在 Codex 里重新信任。是否迁移留给用户决定。
interface AgentHook {
  id: string
  name: string
  file: string
  note: string
  /** 事件名 → 动作。Claude Code 全是 auto。 */
  events: Record<string, string>
  matchers: Record<string, string>
}

const AGENT_HOOKS: AgentHook[] = [
  {
    id: 'claude-code',
    name: 'Claude Code',
    file: '~/.claude/settings.json',
    note: '合并进文件里已有的 "hooks"，重开会话生效。',
    events: Object.fromEntries(
      [
        'UserPromptSubmit',
        'PreToolUse',
        'PostToolUse',
        'PostToolUseFailure',
        'PermissionRequest',
        'Notification',
        'Stop',
        'StopFailure',
        'SessionEnd',
      ].map((e) => [e, 'auto']),
    ),
    // Notification 不加 matcher 的话，一轮结束后闲置 60 秒的「等你输入」提醒也会触发。
    // 服务端也会按通知类型再筛一遍，这里先挡住，省得每次都发一个没用的请求。
    matchers: { Notification: 'permission_prompt|elicitation_dialog' },
  },
  {
    id: 'codex',
    name: 'Codex',
    file: '~/.codex/hooks.json',
    note: '桌面版启动时会自动写好这些条目，一般不用手动粘贴。首次接入或命令变更后，在 Codex 终端版输入 /hooks，审阅并信任 tally 命令。',
    events: { UserPromptSubmit: 'busy', PreToolUse: 'busy', PermissionRequest: 'waiting', Stop: 'done', SessionEnd: 'end' },
    matchers: {},
  },
]

// hookCommand 拼一条 hook 命令。Windows 的 curl 必须写 curl.exe（PowerShell 里 curl 是
// Invoke-WebRequest 的别名），丢弃输出用 NUL；macOS / Linux 是 curl 和 /dev/null。
// 输出必须丢掉：Claude Code 会把 UserPromptSubmit hook 的 stdout 塞进模型上下文。
// --data-binary @- 把 agent 从 stdin 给的 hook JSON 原样转发，auto 靠它判断状态、取会话 id。
function hookCommand(source: string, action: string) {
  const win = navigator.userAgent.includes('Windows')
  return `${win ? 'curl.exe' : 'curl'} -s -m 2 -o ${win ? 'NUL' : '/dev/null'} -X POST -H "Authorization: Bearer ${token}" --data-binary @- ${location.origin}/v1/hook/${source}/${action}`
}

function hookConfig(agent: AgentHook) {
  const hooks = Object.fromEntries(
    Object.entries(agent.events).map(([ev, action]) => [
      ev,
      [
        {
          ...(agent.matchers[ev] ? { matcher: agent.matchers[ev] } : {}),
          hooks: [{ type: 'command', command: hookCommand(agent.id, action), timeout: 5 }],
        },
      ],
    ]),
  )
  return JSON.stringify({ hooks }, null, 2)
}

export function Sources({ diag }: { diag: Diag | null }) {
  const names = Object.keys(diag?.sources ?? {}).sort()
  const [copied, setCopied] = useState('')
  const [agentIdx, setAgentIdx] = useState(0)
  const agent = AGENT_HOOKS[agentIdx]
  const cmd = hookConfig(agent)

  return (
    <div className="grid gap-10">
      <section>
        <h2 className="text-lg font-semibold">谁在报状态</h2>
        <div className="mt-4 rounded-2xl bg-plate p-4">
          {names.length === 0 ? (
            <p className="text-dim">这次启动以来还没有软件报过状态。</p>
          ) : (
            <ul className="grid gap-2">
              {names.map((n) => {
                const live = diag!.state.events.filter((e) => e.source === n)
                return (
                  <li key={n} className="flex items-baseline justify-between gap-4">
                    <span className="font-medium">{n}</span>
                    <span className="text-sm text-dim">
                      {live.length > 0 ? live.map((e) => STATE_TEXT[e.kind] ?? e.kind).join('、') + ' · ' : ''}
                      {ago(diag!.sources[n])}前报过
                    </span>
                  </li>
                )
              })}
            </ul>
          )}
        </div>
      </section>

      <section className="text-sm">
        <h2 className="text-lg font-semibold">接入一个 agent</h2>
        <div className="mt-4 flex gap-2" role="tablist" aria-label="选择 agent">
          {AGENT_HOOKS.map((a, i) => (
            <button
              key={a.id}
              role="tab"
              aria-selected={i === agentIdx}
              className={`rounded-lg border px-3 py-1.5 ${i === agentIdx ? 'border-ink bg-white font-medium' : 'border-line hover:bg-white'}`}
              onClick={() => setAgentIdx(i)}
            >
              {a.name}
            </button>
          ))}
        </div>
        <p className="mt-3 text-dim">
          写进 <code className="font-mono">{agent.file}</code>。{agent.note}
          配置里带着访问凭证，别贴到公开的地方。
        </p>
        <pre className="mt-2 max-h-96 overflow-auto rounded-lg bg-glass p-3 font-mono text-xs text-white/85">{cmd}</pre>
        <button className={`mt-2 ${BTN}`} onClick={() => navigator.clipboard.writeText(cmd).then(() => setCopied(agent.id))}>
          {copied === agent.id ? '已复制' : '复制配置'}
        </button>
        <p className="mt-3 text-dim">
          其它软件：地址最后一段是状态（busy、waiting、done、failed、end），倒数第二段是来源名，可以随便起。
          能把 Claude Code 格式的 hook JSON 原样转发过来的，最后一段也可以写 auto。
        </p>
      </section>
    </div>
  )
}
