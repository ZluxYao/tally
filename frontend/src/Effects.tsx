import { useEffect, useRef, useState } from 'react'
import { api, type Preview, type Rule, type RulesDoc } from './api'
import { Matrix } from './Matrix'
import { PatternEditor } from './PatternEditor'
import { BTN, EFFECT_TEXT, SELECT, STATE_TEXT } from './text'

/**
 * 预览：帧由后端渲染（POST /v1/preview），这里只负责按后端给的间隔轮播，
 * 所以和键盘上画的一定一样。前端不自己画任何图案。
 */
function RulePreview({ rule, big }: { rule: Rule; big?: boolean }) {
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
    const id = setInterval(() => {
      if (!document.hidden) setI((n) => (n + 1) % pv.frames.length)
    }, pv.interval_ms)
    return () => clearInterval(id)
  }, [pv])
  return (
    <div className={big ? 'glass w-full max-w-64 rounded-[1.6rem] p-[9%]' : 'w-11 shrink-0 rounded-lg bg-glass p-1'}>
      <Matrix w={pv?.w ?? 6} h={pv?.h ?? 6} pix={pv?.frames[i] ?? ''} gap={big ? 7 : 2} glow={big ? 14 : 3} />
    </div>
  )
}

interface Props {
  doc: RulesDoc | null
  notice: string
  onSave: (kind: string, rule: Rule) => void
  onError: (msg: string) => void
}

/** 灯效页：左边状态列表，右边是选中状态的编辑区和大预览。 */
export function Effects({ doc, notice, onSave, onError }: Props) {
  const [sel, setSel] = useState<string>('')
  const kind = sel && doc?.kinds.includes(sel) ? sel : (doc?.kinds[0] ?? '')

  return (
    <div>
      <h2 className="text-lg font-semibold">每种状态怎么显示</h2>
      <p className="mt-1 text-sm text-dim">同一个设置会同时用在点阵屏和按键背光上，各自按自己的形状画。</p>
      {notice && <p role="alert" className="mt-2 text-sm text-red-700">{notice}</p>}
      {!doc ? (
        <p className="mt-6 text-dim">正在读取规则…</p>
      ) : (
        <div className="mt-5 grid gap-5 lg:grid-cols-[minmax(0,14rem)_minmax(0,1fr)]">
          <ul className="grid content-start gap-1 rounded-2xl bg-plate p-2" aria-label="状态">
            {doc.kinds.map((k) => {
              const r = doc.rules[k]
              const active = k === kind
              return (
                <li key={k}>
                  <button
                    aria-current={active}
                    onClick={() => setSel(k)}
                    className={`flex w-full items-center gap-3 rounded-xl px-2 py-1.5 text-left ${active ? 'bg-white shadow-sm' : 'hover:bg-white/60'}`}
                  >
                    <RulePreview rule={r} />
                    <span className="min-w-0">
                      <span className="block truncate font-medium">{STATE_TEXT[k] ?? k}</span>
                      <span className="block truncate text-xs text-dim">{EFFECT_TEXT[r.effect] ?? r.effect}</span>
                    </span>
                  </button>
                </li>
              )
            })}
          </ul>
          {kind && (
            <RuleEditor
              key={kind}
              kind={kind}
              rule={doc.rules[kind]}
              doc={doc}
              onChange={(r) => onSave(kind, r)}
              onError={onError}
            />
          )}
        </div>
      )}
    </div>
  )
}

function RuleEditor(p: { kind: string; rule: Rule; doc: RulesDoc; onChange: (r: Rule) => void; onError: (msg: string) => void }) {
  const { kind, rule, doc } = p
  const name = STATE_TEXT[kind] ?? kind
  const anims = doc.anims ?? []
  const [drawing, setDrawing] = useState(false)
  const drawable = rule.effect === 'check' || rule.effect === 'cross' || rule.effect === 'pattern'
  const preset = doc.presets[rule.effect]

  // 换效果时图案不跟着走：对号的图案带到叉号上，叉号就画成了对号。
  // 切到「自己画」时拿对号当起点，空画板不知道从哪下手。
  const pickEffect = (effect: string) => {
    const next: Rule = { effect, color: rule.color, period_ms: rule.period_ms }
    if (effect === 'pattern') next.cells = rule.cells?.length ? rule.cells : doc.presets.check
    // 动画库必须指明是哪一个，后端不收空的；先给第一个，用户再换
    if (effect === 'anim') next.anim = rule.anim ?? anims[0]?.id
    p.onChange(next)
  }

  // 拖动取色器、周期滑块时每一帧都会触发 change，先改本地、停手后再保存
  const [color, setColor] = useState(rule.color)
  useEffect(() => setColor(rule.color), [rule.color])
  const [period, setPeriod] = useState(rule.period_ms ?? 0)
  useEffect(() => setPeriod(rule.period_ms ?? 0), [rule.period_ms])
  const timer = useRef(0)
  const later = (r: Rule) => {
    clearTimeout(timer.current)
    timer.current = window.setTimeout(() => p.onChange(r), 250)
  }
  const local: Rule = { ...rule, color, period_ms: period || undefined }

  const [tried, setTried] = useState(false)
  const demo = () =>
    api.demo(kind).then(
      () => {
        setTried(true)
        setTimeout(() => setTried(false), 4000)
      },
      (e: Error) => p.onError(e.message),
    )

  return (
    <section className="rounded-2xl bg-plate p-5" aria-label={`${name}的设置`}>
      <div className="flex flex-wrap items-start gap-6">
        <div className="grid w-full max-w-64 justify-items-center gap-2">
          <RulePreview rule={local} big />
          <span className="text-xs text-dim">预览 · 和键盘上画的是同一份</span>
        </div>
        <div className="grid min-w-56 flex-1 content-start gap-4">
          <h3 className="text-2xl font-semibold tracking-tight">{name}</h3>
          <label className="grid gap-1 text-sm">
            <span className="text-dim">效果</span>
            <select className={SELECT} value={rule.effect} onChange={(e) => pickEffect(e.target.value)}>
              {doc.effects.map((e) => (
                <option key={e} value={e}>
                  {EFFECT_TEXT[e] ?? e}
                </option>
              ))}
            </select>
          </label>
          {rule.effect === 'anim' && (
            <label className="grid gap-1 text-sm">
              <span className="text-dim">用哪个动画</span>
              <select className={SELECT} value={rule.anim ?? ''} onChange={(e) => p.onChange({ ...rule, anim: e.target.value })}>
                {anims.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </label>
          )}
          <label className="flex items-center gap-3 text-sm">
            <span className="w-12 text-dim">颜色</span>
            <input
              type="color"
              className="size-9 cursor-pointer rounded-lg border border-line bg-white p-0.5"
              value={color}
              onChange={(e) => {
                setColor(e.target.value)
                later({ ...rule, color: e.target.value })
              }}
            />
            <span className="font-mono text-xs text-dim">{color}</span>
          </label>
          {rule.effect !== 'off' && rule.effect !== 'solid' && (
            <label className="grid gap-1 text-sm">
              <span className="flex justify-between text-dim">
                <span>一圈多久</span>
                <span className="tabular-nums">{period ? `${(period / 1000).toFixed(1)} 秒` : '默认速度'}</span>
              </span>
              <input
                type="range"
                min={0}
                max={6000}
                step={100}
                value={period}
                onChange={(e) => {
                  const v = Number(e.target.value)
                  setPeriod(v)
                  later({ ...rule, color, period_ms: v || undefined })
                }}
              />
            </label>
          )}
          <div className="flex flex-wrap gap-2">
            {drawable && (
              <button className={BTN} aria-expanded={drawing} onClick={() => setDrawing(!drawing)}>
                {drawing ? '收起画板' : '改图案'}
              </button>
            )}
            <button className={BTN} onClick={demo}>
              {tried ? '键盘上正在演示 4 秒…' : '在键盘上试试'}
            </button>
          </div>
        </div>
      </div>
      {drawable && drawing && (
        <div className="mt-6 border-t border-line pt-5">
          <PatternEditor
            grid={doc.grid}
            color={color}
            cells={rule.cells?.length ? rule.cells : (preset ?? [])}
            preset={preset}
            onChange={(cells) => p.onChange({ ...rule, cells })}
          />
        </div>
      )}
    </section>
  )
}
