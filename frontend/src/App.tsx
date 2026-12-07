import { useCallback, useEffect, useRef, useState } from 'react'
import { api, token, type Anim, type ChatStatus, type Cell, type Diag, type Frame, type Preview, type Rule, type RulesDoc } from './api'
import { Matrix } from './Matrix'
import { PatternEditor } from './PatternEditor'
import { Keys } from './Keys'

const STATE_TEXT: Record<string, string> = {
  idle: '空闲',
  busy: '正在干活',
  busy_claude: '只有 Claude 在干活',
  waiting: '等你回话',
  done: '干完了',
  failed: '出错了',
  progress: '进行中',
}

const EFFECT_TEXT: Record<string, string> = {
  spinner: '转圈',
  claude: 'Claude 星号',
  anim: '动画库',
  breathe: '呼吸',
  check: '对号',
  cross: '叉号',
  pattern: '自己画',
  progress: '进度条',
  solid: '常亮',
  off: '不显示',
}

/** 每隔 ms 调一次 fn。上一次还没回来就不发下一次，免得 tally 卡住时请求越堆越多。 */
function usePoll<T>(fn: () => Promise<T>, ms: number): [T | null, string] {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let alive = true
    let timer = 0
    const tick = async () => {
      try {
        const v = await fn()
        if (alive) (setData(v), setError(''))
      } catch (e) {
        if (alive) setError((e as Error).message)
      }
      if (alive) timer = window.setTimeout(tick, ms)
    }
    tick()
    return () => {
      alive = false
      clearTimeout(timer)
    }
  }, [fn, ms])
  return [data, error]
}

function ago(iso: string | null | undefined): string {
  if (!iso) return ''
  const s = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000))
  if (s < 60) return `${s} 秒`
  if (s < 3600) return `${Math.floor(s / 60)} 分钟`
  return `${Math.floor(s / 3600)} 小时 ${Math.floor((s % 3600) / 60)} 分钟`
}

export function App() {
  const [diag, diagError] = usePoll<Diag>(api.diag, 1000)
  const [frame] = usePoll<Frame>(api.frame, 70)
  const [doc, setDoc] = useState<RulesDoc | null>(null)
  const [notice, setNotice] = useState('')

  useEffect(() => {
    api.rules().then(setDoc, (e: Error) => setNotice(e.message))
  }, [])

  const kind = diag?.state.kind ?? 'idle'
  const stateColor = kind !== 'idle' ? doc?.rules[kind]?.color : undefined
  useEffect(() => {
    document.documentElement.style.setProperty('--state', stateColor ?? '#171a21')
  }, [stateColor])

  const saveRule = useCallback(
    async (k: string, rule: Rule) => {
      if (!doc) return
      const next = { ...doc.rules, [k]: rule }
      setDoc({ ...doc, rules: next })
      try {
        setDoc(await api.saveRules(next))
        setNotice('')
      } catch (e) {
        setNotice((e as Error).message)
        api.rules().then(setDoc, () => {})
      }
    },
    [doc],
  )

  const setup = new URLSearchParams(location.hash.slice(1))
  const dev = diag?.device
  return (
    <main className="mx-auto grid max-w-5xl gap-10 px-6 py-10 md:grid-cols-[minmax(0,5fr)_minmax(0,6fr)] md:py-14">
      <section className="md:sticky md:top-14 md:self-start">
        <div className="glass rounded-[2rem] p-[9%]">
          <Matrix w={frame?.w ?? 6} h={frame?.h ?? 6} pix={frame?.pix ?? ''} gap={10} glow={22} />
        </div>
        <h1 className="mt-8 text-5xl leading-none font-semibold tracking-tight">{diag?.state.unread ? (diag.state.outstanding ? '部分任务已完成' : '任务已完成') : (STATE_TEXT[kind] ?? kind)}</h1>
        <p className="mt-3 text-dim">
          {diag?.state.unread ? `${diag.state.unread} 个完成的对话待查看，切回对应对话即可清除提醒。` : kind === 'idle' ? '没有软件在报状态，屏幕是灭的。' : `已经持续 ${ago(diag?.state.since)}`}
        </p>
        <p className="mt-6 flex items-center gap-2 text-sm">
          <span className={`size-2 rounded-full ${dev?.connected ? 'bg-emerald-500' : 'bg-line'}`} />
          {diagError
            ? diagError
            : dev?.connected
              ? `键盘已连接 ${dev.device_id ?? ''}`
              : '没找到键盘。插上后会自动接管，上面的画面是预演。'}
        </p>
        {dev?.warning && <p className="mt-2 text-sm text-amber-700">{dev.warning}</p>}
        {setup.has('codexError') && <p className="mt-2 text-sm text-red-700">Codex 自动接入失败。{setup.get('codexError')}</p>}
        {diag?.chatgpt && <ChatLink app="chatgpt" status={diag.chatgpt} />}
        {diag?.claude && <ChatLink app="claude" status={diag.claude} />}
        {!diag?.chatgpt && setup.get('codex') === 'ready' && diag && !diag.sources.codex && (
          <p className="mt-2 text-sm text-dim">已配置 Codex，等待首次上报。首次使用请在终端运行 codex，输入 /hooks，信任 tally 的 5 条命令后新开一个本地对话。</p>
        )}
        {token === '' && (
          <p className="mt-2 text-sm text-red-700">开发模式下没有 token，在 frontend/.env.local 里写 VITE_TALLY_TOKEN。</p>
        )}
      </section>

      <div className="grid gap-10">
        <section>
          <h2 className="text-lg font-semibold">每种状态怎么显示</h2>
          {notice && <p className="mt-2 text-sm text-red-700">{notice}</p>}
          <ul className="mt-4 divide-y divide-line rounded-2xl bg-plate">
            {doc?.kinds.map((k) => (
              <RuleRow
                key={k}
                kind={k}
                rule={doc.rules[k]}
                effects={doc.effects}
                anims={doc.anims ?? []}
                grid={doc.grid}
                presets={doc.presets}
                onChange={(r) => saveRule(k, r)}
                onError={setNotice}
              />
            ))}
          </ul>
        </section>

        <Brightness onNotice={setNotice} />

        <Keys />

        <section>
          <h2 className="text-lg font-semibold">谁在报状态</h2>
          <Sources diag={diag} />
        </section>

        <footer className="text-sm text-dim">tally {diag?.version} · 已运行 {diag?.uptime}</footer>
      </div>
    </main>
  )
}

function ChatLink({ app, status }: { app: 'chatgpt' | 'claude'; status: ChatStatus }) {
  const name = app === 'claude' ? 'Claude' : 'ChatGPT'
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const change = async (enabled: boolean) => {
    setPending(true)
    setError('')
    try {
      await api.desktopChat(app, enabled)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setPending(false)
    }
  }
  const enabled = status !== 'off'
  return (
    <section className="mt-5 text-sm" aria-label={`${name} 桌面联动`}>
      <button disabled={pending} onClick={() => change(!enabled)}
        className="rounded-lg border border-line bg-white px-3 py-2 font-medium disabled:opacity-50">
        {enabled ? '关闭' : '开启'} {name} 联动
      </button>
      <p className="mt-2 text-dim" role="status">{{
        off: app === 'claude' ? '让键盘跟随 Claude 桌面窗口里的对话。' : '让键盘跟随 Mac 桌面窗口里的普通聊天和 Codex 对话。',
        permission: '请在系统设置 → 隐私与安全性 → 辅助功能里允许 tally，允许后会自动连接。',
        waiting: `联动已开启，等待 ${name} 窗口显示对话输入框。`,
        watching: `联动已开启，正在跟随 ${name} 窗口里的对话。`,
      }[status]}</p>
      {error && <p role="alert" className="mt-2 text-red-700">{error}</p>}
    </section>
  )
}

function RuleRow(p: {
  kind: string
  rule: Rule
  effects: string[]
  anims: Anim[]
  grid: number
  presets: Record<string, Cell[]>
  onChange: (r: Rule) => void
  onError: (msg: string) => void
}) {
  const { kind, rule } = p
  const [drawing, setDrawing] = useState(false)
  const drawable = rule.effect === 'check' || rule.effect === 'cross' || rule.effect === 'pattern'
  const preset = p.presets[rule.effect]

  // 换效果时图案不跟着走：对号的图案带到叉号上，叉号就画成了对号。
  // 切到「自己画」时拿对号当起点，空画板不知道从哪下手。
  const pickEffect = (effect: string) => {
    const next: Rule = { effect, color: rule.color, period_ms: rule.period_ms }
    if (effect === 'pattern') next.cells = rule.cells?.length ? rule.cells : p.presets.check
    // 动画库必须指明是哪一个，后端不收空的；先给第一个，用户再换
    if (effect === 'anim') next.anim = rule.anim ?? p.anims[0]?.id
    p.onChange(next)
  }
  // 拖动取色器时每一帧都会触发 change，先改本地、停手后再保存
  const [color, setColor] = useState(rule.color)
  useEffect(() => setColor(rule.color), [rule.color])
  const timer = useRef(0)
  const pickColor = (c: string) => {
    setColor(c)
    clearTimeout(timer.current)
    timer.current = window.setTimeout(() => p.onChange({ ...rule, color: c }), 250)
  }

  return (
    <li className="p-4">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
      <MiniPreview rule={{ ...rule, color }} />
      <span className="w-20 font-medium">{STATE_TEXT[kind] ?? kind}</span>
      <select
        aria-label={`${STATE_TEXT[kind]}的效果`}
        className="rounded-lg border border-line bg-white px-2 py-1.5"
        value={rule.effect}
        onChange={(e) => pickEffect(e.target.value)}
      >
        {p.effects.map((e) => (
          <option key={e} value={e}>
            {EFFECT_TEXT[e] ?? e}
          </option>
        ))}
      </select>
      {rule.effect === 'anim' && (
        <select
          aria-label={`${STATE_TEXT[kind]}用哪个动画`}
          className="rounded-lg border border-line bg-white px-2 py-1.5"
          value={rule.anim ?? ''}
          onChange={(e) => p.onChange({ ...rule, anim: e.target.value })}
        >
          {p.anims.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name}
            </option>
          ))}
        </select>
      )}
      <input
        type="color"
        aria-label={`${STATE_TEXT[kind]}的颜色`}
        className="size-9 cursor-pointer rounded-lg border border-line bg-white p-0.5"
        value={color}
        onChange={(e) => pickColor(e.target.value)}
      />
      {drawable && (
        <button
          className="rounded-lg border border-line px-3 py-1.5 text-sm hover:bg-white"
          aria-expanded={drawing}
          onClick={() => setDrawing(!drawing)}
        >
          {drawing ? '收起画板' : '改图案'}
        </button>
      )}
      <button
        className="ml-auto rounded-lg border border-line px-3 py-1.5 text-sm hover:bg-white"
        onClick={() => api.demo(kind).catch((e: Error) => p.onError(e.message))}
      >
        在键盘上试试
      </button>
      </div>
      {drawable && drawing && (
        <div className="mt-4">
          <PatternEditor
            grid={p.grid}
            color={color}
            cells={rule.cells?.length ? rule.cells : (preset ?? [])}
            preset={preset}
            onChange={(cells) => p.onChange({ ...rule, cells })}
          />
        </div>
      )}
    </li>
  )
}

/** 小预览：帧由后端渲染，这里只负责轮播，所以和键盘上画的一定一样。 */
function MiniPreview({ rule }: { rule: Rule }) {
  const [pv, setPv] = useState<Preview | null>(null)
  const [i, setI] = useState(0)
  useEffect(() => {
    let alive = true
    api.preview(rule).then((v) => alive && (setPv(v), setI(0)), () => {})
    return () => {
      alive = false
    }
    // 只在规则内容变化时重新取：rule 每次渲染都是新对象，直接放进依赖会无限请求
  }, [rule.effect, rule.color, rule.period_ms, rule.anim, JSON.stringify(rule.cells)])
  useEffect(() => {
    if (!pv || pv.frames.length < 2) return
    // 用户要求减少动效时停在最后一帧（对号画完的样子）
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      setI(pv.frames.length - 1)
      return
    }
    const id = setInterval(() => setI((n) => (n + 1) % pv.frames.length), pv.interval_ms)
    return () => clearInterval(id)
  }, [pv])
  return (
    <div className="w-14 shrink-0 rounded-lg bg-glass p-1.5">
      <Matrix w={pv?.w ?? 6} h={pv?.h ?? 6} pix={pv?.frames[i] ?? ''} gap={2} glow={4} />
    </div>
  )
}

function Brightness({ onNotice }: { onNotice: (msg: string) => void }) {
  const [value, setValue] = useState<number | null>(null)
  useEffect(() => {
    api.settings().then((s) => setValue(s.brightness), () => {})
  }, [])
  const save = (v: number) =>
    api.saveSettings(v).then(
      (s) => onNotice(s.warning ?? ''),
      (e: Error) => onNotice(e.message),
    )
  return (
    <section>
      <h2 className="text-lg font-semibold">屏幕亮度</h2>
      <div className="mt-4 flex items-center gap-4 rounded-2xl bg-plate p-4">
        <input
          type="range"
          min={1}
          max={100}
          aria-label="屏幕亮度"
          className="flex-1"
          disabled={value === null}
          value={value ?? 75}
          onChange={(e) => setValue(Number(e.target.value))}
          onPointerUp={(e) => save(Number(e.currentTarget.value))}
          onKeyUp={(e) => save(Number(e.currentTarget.value))}
        />
        <span className="w-10 text-right tabular-nums">{value ?? '–'}</span>
      </div>
    </section>
  )
}

// AGENT_HOOKS 是各家 agent 的 hook 事件 → tally 状态。Claude Code 和 Codex 的
// hooks 配置格式相同，只是文件位置和「等你确认」的事件名不同。
//
// PreToolUse 也报 busy 看着多余，但不能删：用户批准权限之后没有专门的事件，
// 不靠下一次工具调用把这一路改回 busy，屏幕会一直停在「等你」上直到这一轮结束。
const AGENT_HOOKS = [
  {
    id: 'claude-code',
    name: 'Claude Code',
    file: '~/.claude/settings.json',
    note: '合并进文件里已有的 "hooks"，重开会话生效。',
    events: { UserPromptSubmit: 'busy', PreToolUse: 'busy', Notification: 'waiting', Stop: 'done', SessionEnd: 'end' },
    // Notification 不加 matcher 的话，一轮结束后闲置 60 秒的「等你输入」提醒也会触发，
    // 把刚画好的对号改成「等你」。只认权限确认这一种。
    matchers: { Notification: 'permission_prompt' } as Record<string, string>,
  },
  {
    id: 'codex',
    name: 'Codex',
    file: '~/.codex/hooks.json',
    note: '首次接入或命令变更后，在 Codex 终端版输入 /hooks，审阅并信任 tally 命令。',
    events: { UserPromptSubmit: 'busy', PreToolUse: 'busy', PermissionRequest: 'waiting', Stop: 'done', SessionEnd: 'end' },
    matchers: {} as Record<string, string>,
  },
] as const

// hookCommand 拼一条 hook 命令。Windows 的 curl 必须写 curl.exe（PowerShell 里 curl 是
// Invoke-WebRequest 的别名），丢弃输出用 NUL；macOS / Linux 是 curl 和 /dev/null。
// 输出必须丢掉：Claude Code 会把 UserPromptSubmit hook 的 stdout 塞进模型上下文。
function hookCommand(source: string, action: string) {
  const win = navigator.userAgent.includes('Windows')
  return `${win ? 'curl.exe' : 'curl'} -s -m 2 -o ${win ? 'NUL' : '/dev/null'} -X POST -H "Authorization: Bearer ${token}" --data-binary @- ${location.origin}/v1/hook/${source}/${action}`
}

function hookConfig(agent: (typeof AGENT_HOOKS)[number]) {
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

function Sources({ diag }: { diag: Diag | null }) {
  const names = Object.keys(diag?.sources ?? {}).sort()
  const [copied, setCopied] = useState('')
  const [agentIdx, setAgentIdx] = useState(0)
  const agent = AGENT_HOOKS[agentIdx]
  const cmd = hookConfig(agent)

  return (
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
      <details className="mt-4 text-sm">
        <summary className="cursor-pointer text-dim">接入一个 agent</summary>
        <div className="mt-3 flex gap-2">
          {AGENT_HOOKS.map((a, i) => (
            <button
              key={a.id}
              className={`rounded-lg border border-line px-3 py-1.5 ${i === agentIdx ? 'bg-white font-medium' : 'hover:bg-white'}`}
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
        <pre className="mt-2 max-h-72 overflow-auto rounded-lg bg-glass p-3 font-mono text-xs text-white/85">{cmd}</pre>
        <button
          className="mt-2 rounded-lg border border-line px-3 py-1.5 hover:bg-white"
          onClick={() => navigator.clipboard.writeText(cmd).then(() => setCopied(agent.id))}
        >
          {copied === agent.id ? '已复制' : '复制配置'}
        </button>
        <p className="mt-3 text-dim">
          其它软件：地址最后一段是状态（busy、waiting、done、failed、end），倒数第二段是来源名，可以随便起。
        </p>
      </details>
    </div>
  )
}
