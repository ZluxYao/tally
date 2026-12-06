import { useCallback, useEffect, useRef, useState } from 'react'
import { api, token, type Cell, type Diag, type Frame, type Preview, type Rule, type RulesDoc } from './api'
import { Matrix } from './Matrix'
import { PatternEditor } from './PatternEditor'
import { Keys } from './Keys'

const STATE_TEXT: Record<string, string> = {
  idle: '空闲',
  busy: '正在干活',
  waiting: '等你回话',
  done: '干完了',
  failed: '出错了',
  progress: '进行中',
}

const EFFECT_TEXT: Record<string, string> = {
  spinner: '转圈',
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

  const dev = diag?.device
  return (
    <main className="mx-auto grid max-w-5xl gap-10 px-6 py-10 md:grid-cols-[minmax(0,5fr)_minmax(0,6fr)] md:py-14">
      <section className="md:sticky md:top-14 md:self-start">
        <div className="glass rounded-[2rem] p-[9%]">
          <Matrix w={frame?.w ?? 6} h={frame?.h ?? 6} pix={frame?.pix ?? ''} gap={10} glow={22} />
        </div>
        <h1 className="mt-8 text-5xl leading-none font-semibold tracking-tight">{STATE_TEXT[kind] ?? kind}</h1>
        <p className="mt-3 text-dim">
          {kind === 'idle' ? '没有软件在报状态，屏幕是灭的。' : `已经持续 ${ago(diag?.state.since)}`}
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

function RuleRow(p: {
  kind: string
  rule: Rule
  effects: string[]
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
  }, [rule.effect, rule.color, rule.period_ms, JSON.stringify(rule.cells)])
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

function Sources({ diag }: { diag: Diag | null }) {
  const names = Object.keys(diag?.sources ?? {}).sort()
  const [copied, setCopied] = useState(false)
  const sink = navigator.userAgent.includes('Windows') ? 'NUL' : '/dev/null'
  const curl = navigator.userAgent.includes('Windows') ? 'curl.exe' : 'curl'
  const cmd = `${curl} -s -m 2 -o ${sink} -X POST -H "Authorization: Bearer ${token}" --data-binary @- ${location.origin}/v1/hook/claude-code/busy`

  return (
    <div className="mt-4 rounded-2xl bg-plate p-4">
      {names.length === 0 ? (
        <p className="text-dim">这次启动以来还没有软件报过状态。把下面的命令配成 agent 的 hook 就能接上。</p>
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
        <p className="mt-3 text-dim">
          把这条命令配成 hook。地址最后一段是状态：busy、waiting、done、failed、end；倒数第二段是来源名，可以随便起。
          命令里带着访问凭证，别贴到公开的地方。
        </p>
        <pre className="mt-2 overflow-x-auto rounded-lg bg-glass p-3 font-mono text-xs text-white/85">{cmd}</pre>
        <button
          className="mt-2 rounded-lg border border-line px-3 py-1.5 hover:bg-white"
          onClick={() => navigator.clipboard.writeText(cmd).then(() => setCopied(true))}
        >
          {copied ? '已复制' : '复制命令'}
        </button>
      </details>
    </div>
  )
}
