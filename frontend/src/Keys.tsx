import { useCallback, useEffect, useRef, useState } from 'react'
import { api, type Binding, type KeysDoc } from './api'

const ACTION_TEXT: Record<string, string> = {
  hold: '按住时按住快捷键',
  tap: '按一下发快捷键',
  run: '按一下运行命令',
  none: '不用',
}

/** 按行的位置说是哪个实体键：触发键是用户自己选的，不能按键名对应 */
const ROW_HINT = ['上面的独立键', '下面的独立键']

/** 浏览器的 KeyboardEvent.key 到后端快捷键名的映射；没列的单字符直接转大写。 */
const KEY_NAME: Record<string, string> = {
  ' ': 'Space', Enter: 'Enter', Tab: 'Tab', Escape: 'Esc', Backspace: 'Backspace',
  Delete: 'Delete', Insert: 'Insert', Home: 'Home', End: 'End', PageUp: 'PageUp', PageDown: 'PageDown',
  ArrowUp: 'Up', ArrowDown: 'Down', ArrowLeft: 'Left', ArrowRight: 'Right',
}
const MOD_KEYS = new Set(['Control', 'Shift', 'Alt', 'Meta'])

function comboOf(e: KeyboardEvent): string {
  const parts: string[] = []
  if (e.ctrlKey) parts.push('Ctrl')
  if (e.shiftKey) parts.push('Shift')
  if (e.altKey) parts.push('Alt')
  if (e.metaKey) parts.push('Win')
  if (!MOD_KEYS.has(e.key)) {
    // 用 code 认字母数字：按着 Shift 时 key 会变成符号
    const m = /^(Key|Digit)(.)$/.exec(e.code)
    const name = m ? m[2] : (KEY_NAME[e.key] ?? (/^F\d{1,2}$/.test(e.key) ? e.key : ''))
    if (name) parts.push(name)
  }
  return parts.join('+')
}

/**
 * 录一个快捷键。修饰键单独按下再松开也算（按住说话常用单独一个 Ctrl），
 * 所以松开时才定稿，而不是按下第一个键就结束。
 */
function Recorder({ value, onDone }: { value: string; onDone: (v: string) => void }) {
  const [rec, setRec] = useState(false)
  const [live, setLive] = useState('')
  const best = useRef('')

  useEffect(() => {
    if (!rec) return
    best.current = ''
    const down = (e: KeyboardEvent) => {
      e.preventDefault()
      if (e.key === 'Escape' && !e.ctrlKey && !e.shiftKey && !e.altKey) return setRec(false)
      const c = comboOf(e)
      // 只增不减：先松开字母再松开 Ctrl 时，留下的应是 Ctrl+字母
      if (c.split('+').length >= best.current.split('+').length) best.current = c
      setLive(best.current)
    }
    const up = (e: KeyboardEvent) => {
      e.preventDefault()
      if (!e.ctrlKey && !e.shiftKey && !e.altKey && !e.metaKey && best.current) {
        onDone(best.current)
        setRec(false)
      }
    }
    window.addEventListener('keydown', down, true)
    window.addEventListener('keyup', up, true)
    return () => {
      window.removeEventListener('keydown', down, true)
      window.removeEventListener('keyup', up, true)
      setLive('')
    }
  }, [rec, onDone])

  return (
    <button
      type="button"
      onClick={() => setRec(!rec)}
      className={`min-w-36 rounded-lg border px-3 py-1.5 text-left font-medium tabular-nums ${
        rec ? 'border-[var(--state)] bg-white' : 'border-line hover:bg-white'
      }`}
    >
      {rec ? live || '按下快捷键…' : value || '点这里录快捷键'}
    </button>
  )
}

export function Keys() {
  const [doc, setDoc] = useState<KeysDoc | null>(null)
  const [notice, setNotice] = useState('')

  // 每 300ms 拉一次实时状态：在键盘上按一下，这里要立刻亮，才能判断键到底有没有到 tally
  useEffect(() => {
    let alive = true
    let timer = 0
    const tick = async () => {
      try {
        const d = await api.keys()
        if (alive) setDoc((old) => (old ? { ...old, live: d.live } : d))
      } catch {
        /* 连不上的提示已经在左边显示了 */
      }
      if (alive) timer = window.setTimeout(tick, 300)
    }
    tick()
    return () => {
      alive = false
      clearTimeout(timer)
    }
  }, [])

  const save = useCallback(
    async (key: string, patch: Partial<Binding>) => {
      if (!doc) return
      const next = doc.bindings.map((b) => (b.key === key ? { ...b, ...patch } : b))
      setDoc({ ...doc, bindings: next })
      try {
        setDoc(await api.saveKeys(next))
        setNotice('')
      } catch (e) {
        setNotice((e as Error).message)
        api.keys().then(setDoc, () => {})
      }
    },
    [doc],
  )

  const live = doc?.live
  return (
    <section>
      <h2 className="text-lg font-semibold">实体按键</h2>
      <p className="mt-2 text-sm text-dim">
        先在 ATK HUB 的改键里把独立键改成某个 F 键，再在这里选同一个键。选了 F11，键盘上原本的 F11
        也会交给 tally 处理（没配动作时照常放行）。
      </p>
      {live && !live.supported && <p className="mt-2 text-sm text-amber-700">{live.reason}</p>}
      {live?.last_error && <p className="mt-2 text-sm text-amber-700">上次出错：{live.last_error}</p>}
      {notice && <p className="mt-2 text-sm text-red-700">{notice}</p>}
      <ul className="mt-4 divide-y divide-line rounded-2xl bg-plate">
        {doc?.bindings.map((b, i) => {
          const st = live?.keys[b.key]
          return (
            <li key={b.key} className="grid gap-3 p-4">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-3">
                  <span
                    className={`size-2.5 rounded-full ${st?.pressed ? 'bg-emerald-500' : 'bg-line'}`}
                    aria-label={st?.pressed ? '正按着' : '没按'}
                  />
                  <span className="text-sm text-dim">{ROW_HINT[i] ?? '触发键'}</span>
                  <select
                    className="rounded-lg border border-line bg-transparent px-2 py-1.5 font-semibold"
                    value={b.key}
                    aria-label={`${ROW_HINT[i] ?? '触发键'}改成了哪个键`}
                    onChange={(e) => save(b.key, { key: e.target.value })}
                  >
                    {doc.triggers.map((t) => (
                      <option key={t} value={t} disabled={t !== b.key && doc.bindings.some((x) => x.key === t)}>
                        {t}
                      </option>
                    ))}
                  </select>
                </div>
                <select
                  className="rounded-lg border border-line bg-transparent px-2 py-1.5"
                  value={b.action}
                  aria-label={`${b.key} 的动作`}
                  onChange={(e) => save(b.key, { action: e.target.value as Binding['action'] })}
                >
                  {doc.actions.map((a) => (
                    <option key={a} value={a}>
                      {ACTION_TEXT[a] ?? a}
                    </option>
                  ))}
                </select>
              </div>
              {(b.action === 'hold' || b.action === 'tap') && (
                <div className="flex flex-wrap items-center gap-3">
                  <Recorder value={b.keys ?? ''} onDone={(v) => save(b.key, { keys: v })} />
                  <span className="text-sm text-dim">
                    {b.action === 'hold' ? '填成语音软件的按住说话键' : '比如静音、截图'}
                  </span>
                </div>
              )}
              {b.action === 'run' && (
                <input
                  className="rounded-lg border border-line bg-transparent px-3 py-1.5 font-mono text-sm"
                  placeholder="例如 start https://example.com"
                  defaultValue={b.command}
                  aria-label={`${b.key} 要运行的命令`}
                  onBlur={(e) => e.target.value !== (b.command ?? '') && save(b.key, { command: e.target.value })}
                />
              )}
              <p className="text-xs text-dim">
                {st?.count
                  ? `这次启动以来收到 ${st.count} 次`
                  : '还没收到过。在键盘上按一下它，左边的点会亮；不亮说明改键没生效。'}
              </p>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
