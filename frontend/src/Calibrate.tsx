import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api, type KeyboardInfo, type Profile } from './api'
import { KeyboardMap } from './KeyboardMap'
import { BTN } from './text'

// 校准灯位：键盘上一次只亮一颗灯，用户指出它在哪个键下面。
//
// 灯号和键的对应关系协议里读不出来，每个型号、甚至每个批次的走线都可能不一样，
// 只能一颗一颗认。认完存成这把键盘自己的键盘文件。

// 一颗灯在后端最多亮两分钟（界面关了没人收拾时的兜底），所以亮着的时候隔一会儿续一次
const KEEP_MS = 45_000

const CODES: Record<string, string> = {
  Escape: 'esc', Backquote: 'grave', Minus: 'minus', Equal: 'equal', Backspace: 'backspace',
  Tab: 'tab', BracketLeft: 'lbracket', BracketRight: 'rbracket', Backslash: 'backslash',
  CapsLock: 'capslock', Semicolon: 'semicolon', Quote: 'quote', Enter: 'enter',
  ShiftLeft: 'lshift', ShiftRight: 'rshift', Comma: 'comma', Period: 'period', Slash: 'slash',
  ControlLeft: 'lctrl', ControlRight: 'rctrl', AltLeft: 'lalt', AltRight: 'ralt',
  MetaLeft: 'lwin', MetaRight: 'rwin', Space: 'space', ContextMenu: 'menu',
  ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right',
  Home: 'home', End: 'end', PageUp: 'pageup', PageDown: 'pagedown',
  Insert: 'insert', Delete: 'delete', PrintScreen: 'printscreen',
}

/** 浏览器的按键位置码 → 键盘文件里键的 id。认不出来返回空串。 */
function keyId(code: string): string {
  const letter = /^Key([A-Z])$/.exec(code)
  if (letter) return letter[1].toLowerCase()
  const digit = /^Digit(\d)$/.exec(code)
  if (digit) return `n${digit[1]}`
  const fn = /^F(\d{1,2})$/.exec(code)
  if (fn) return `f${fn[1]}`
  return CODES[code] ?? ''
}

interface Props {
  profile: Profile
  /** 背光一共几颗灯 */
  count: number
  onDone: (k: KeyboardInfo | null) => void
  onNotice: (m: string) => void
}

export function Calibrate({ profile, count, onDone, onNotice }: Props) {
  const [led, setLed] = useState(0)
  const [assigned, setAssigned] = useState<Record<string, number>>({})
  const [busy, setBusy] = useState(false)
  const ids = useMemo(() => new Set(profile.keys.map((k) => k.id)), [profile.keys])

  // 点亮当前这颗，并隔一会儿续一次
  useEffect(() => {
    const light = () => api.calibrate(led).catch((e: Error) => onNotice(e.message))
    light()
    const t = setInterval(light, KEEP_MS)
    return () => clearInterval(t)
  }, [led, onNotice])
  // 离开校准（存了、取消了、切到别的页面）都要把背光还回去
  useEffect(() => () => void api.calibrate(null).catch(() => {}), [])

  const used = useMemo(() => new Set(Object.values(assigned)), [assigned])
  const owner = Object.keys(assigned).find((id) => assigned[id] === led)
  const left = profile.keys.length - Object.keys(assigned).length

  const pick = useCallback(
    (id: string) => {
      setAssigned((cur) => {
        const next: Record<string, number> = {}
        // 一颗灯只能在一个键下面：这颗灯之前认给别的键的，作废
        for (const [k, v] of Object.entries(cur)) if (v !== led && k !== id) next[k] = v
        next[id] = led
        return next
      })
      // 跳到下一颗还没认的灯
      for (let i = 1; i <= count; i++) {
        const n = (led + i) % count
        if (!used.has(n) && n !== led) {
          setLed(n)
          return
        }
      }
    },
    [led, count, used],
  )

  // 直接按键盘上亮着的那个键，比在图上找快得多
  const pickRef = useRef(pick)
  pickRef.current = pick
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      const id = keyId(e.code)
      if (!id || !ids.has(id) || e.repeat) return
      e.preventDefault()
      pickRef.current(id)
    }
    window.addEventListener('keydown', down)
    return () => window.removeEventListener('keydown', down)
  }, [ids])

  const save = async () => {
    setBusy(true)
    try {
      const k = await api.saveLEDs(assigned)
      onNotice('')
      onDone(k)
    } catch (e) {
      onNotice((e as Error).message)
      setBusy(false)
    }
  }

  return (
    <section className="grid gap-4 rounded-2xl bg-plate p-4" aria-label="校准灯位">
      <div className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1">
        <h2 className="text-lg font-semibold">
          第 {led + 1} / {count} 颗灯
          {owner && <span className="ml-2 text-sm font-normal text-dim">已认给 {label(profile, owner)}</span>}
        </h2>
        <p className="text-sm text-dim">
          {left > 0 ? `还有 ${left} 个键没认` : '每个键都认过了，可以保存'}
        </p>
      </div>
      <p className="text-sm">
        键盘上现在只有一颗白灯亮着。<strong className="font-semibold">按一下它上面的那个键</strong>
        ，或者在下面的图上点它。按键没反应（比如 Fn）就在图上点；哪个键下面都没亮就点「跳过」。
      </p>

      <KeyboardMap profile={profile} frame={null} pick={{ assigned, current: owner, onPick: pick }} />

      <div className="flex flex-wrap items-center gap-2">
        <button type="button" className={BTN} disabled={busy} onClick={() => setLed((led + count - 1) % count)}>
          上一颗
        </button>
        <button type="button" className={BTN} disabled={busy} onClick={() => setLed((led + 1) % count)}>
          跳过
        </button>
        <span className="flex-1" />
        <button type="button" className={BTN} disabled={busy} onClick={() => onDone(null)}>
          取消
        </button>
        <button
          type="button"
          className={`${BTN} font-semibold`}
          disabled={busy || Object.keys(assigned).length === 0}
          onClick={save}
          title={left > 0 ? '没认的键会被记成没有灯，之后可以再校准' : undefined}
        >
          保存
        </button>
      </div>
    </section>
  )
}

function label(p: Profile, id: string) {
  const k = p.keys.find((x) => x.id === id)
  return k?.label || id
}
