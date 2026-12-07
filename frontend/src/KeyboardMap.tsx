import { useMemo } from 'react'
import type { KeyboardFrame, ModuleDef, Profile, SurfaceFrame } from './api'
import { Matrix, lift } from './Matrix'

// 键盘图：完全按键盘文件里的坐标画，不认识任何一把具体的键盘。
//
// 坐标单位是一个键宽。整张图用容器查询单位（cqw）缩放：容器宽 W 个键宽，
// 一个键宽就是 100/W cqw，字号、圆角、外发光都按它算，窗口多宽都是同一个比例。
//
// 这里不生成任何图案：每颗键的颜色就是后端帧里那颗灯的颜色，前端只负责涂上去。

const split = (pix: string | undefined) => pix?.match(/.{6}/g) ?? []

/** 熄灭（全黑）或帧里没有这颗灯 */
const dark = (c: string | undefined) => !c || c === '000000'

/** 校准灯位时的点选：键变成能点的，认过的键标出灯号。 */
export interface Pick {
  /** 键 id → 已经认给它的灯号 */
  assigned: Record<string, number>
  /** 当前这颗灯已经认给了哪个键 */
  current?: string
  onPick: (id: string) => void
}

/** 自己选键：键变成能点的开关。亮不亮照旧看后端的帧，这里只负责把点击报出去。 */
export interface Choose {
  chosen: string[]
  onToggle: (id: string) => void
}

interface Props {
  profile: Profile
  frame: KeyboardFrame | null
  pick?: Pick
  choose?: Choose
}

export function KeyboardMap({ profile, frame, pick, choose }: Props) {
  const modules = profile.modules ?? []
  const { W, H } = useMemo(() => {
    let W = 0
    let H = 0
    for (const r of [...profile.keys, ...modules]) {
      W = Math.max(W, r.x + r.w)
      H = Math.max(H, r.y + r.h)
    }
    return { W, H }
  }, [profile.keys, modules])

  // keys 面按 led 下标排。面的 id 在契约里就叫 keys；万一驱动起了别的名字，
  // 退而找一个只有 count 的面
  const keysSurface = frame?.surfaces.keys ?? Object.values(frame?.surfaces ?? {}).find((s) => s.count != null && s.w == null)
  const leds = useMemo(() => split(keysSurface?.pix), [keysSurface?.pix])
  const groupColor = frame?.surfaces.lighting?.pix
  const litCount = leds.filter((c) => !dark(c)).length

  if (W === 0 || H === 0) {
    return <p className="rounded-2xl bg-plate p-6 text-dim">这份键盘文件里没有按键，画不出来。</p>
  }

  const u = 100 / W // 一个键宽是多少 cqw
  const pct = (v: number, of: number) => `${(v / of) * 100}%`

  return (
    <div
      className="kb-plate rounded-[1.4rem] p-[2.2%]"
      role="img"
      aria-label={`${profile.name} 的示意图${keysSurface ? `，${litCount} 颗键灯亮着` : ''}`}
    >
      <div className="kb relative" style={{ aspectRatio: `${W} / ${H}`, containerType: 'inline-size' }}>
        {profile.keys.map((k) => {
          const c = groupColor ?? (k.led != null ? leds[k.led] : undefined)
          const on = !dark(c)
          const color = on ? lift(c!) : ''
          // 键帽上能放几个字：太窄的键（方向键旁的缝、1 键宽放长名字）宁可不写
          const fits = k.label.length <= Math.max(1, Math.floor(k.w * 5))
          if (choose && !pick) {
            const sel = choose.chosen.includes(k.id)
            return (
              <div
                key={k.id}
                className="absolute"
                style={{ left: pct(k.x, W), top: pct(k.y, H), width: pct(k.w, W), height: pct(k.h, H), padding: `${u * 0.045}cqw` }}
              >
                <button
                  type="button"
                  aria-pressed={sel}
                  aria-label={k.label || k.id}
                  onClick={() => choose.onToggle(k.id)}
                  className={`keycap h-full w-full cursor-pointer ${on ? 'keycap-on' : ''}`}
                  style={{
                    borderRadius: `${u * 0.14}cqw`,
                    fontSize: `${u * 0.24}cqw`,
                    padding: `${u * 0.1}cqw ${u * 0.12}cqw`,
                    ...(on
                      ? {
                          background: `color-mix(in srgb, ${color} 42%, #fbfbfc)`,
                          borderColor: `color-mix(in srgb, ${color} 70%, #fbfbfc)`,
                          boxShadow: `0 0 ${u * 0.32}cqw ${color}`,
                        }
                      : null),
                    // 选中了但帧还没回来（或者这颗键没有灯）时也要看得出选中了
                    ...(sel && !on ? { borderColor: '#111' } : null),
                  }}
                >
                  {fits && <span className="keycap-label">{k.label}</span>}
                </button>
              </div>
            )
          }
          if (pick) {
            const n = pick.assigned[k.id]
            const done = n != null
            const cur = pick.current === k.id
            return (
              <div
                key={k.id}
                className="absolute"
                style={{ left: pct(k.x, W), top: pct(k.y, H), width: pct(k.w, W), height: pct(k.h, H), padding: `${u * 0.045}cqw` }}
              >
                <button
                  type="button"
                  onClick={() => pick.onPick(k.id)}
                  aria-label={`${k.label || k.id}${done ? `，已认给第 ${n + 1} 颗灯` : '，还没认'}`}
                  className="keycap h-full w-full cursor-pointer"
                  style={{
                    borderRadius: `${u * 0.14}cqw`,
                    fontSize: `${u * 0.24}cqw`,
                    padding: `${u * 0.1}cqw ${u * 0.12}cqw`,
                    ...(done ? { background: '#d1fae5', borderColor: '#059669' } : null),
                    ...(cur ? { outline: `${u * 0.06}cqw solid #111` } : null),
                  }}
                >
                  {fits && <span className="keycap-label">{k.label}</span>}
                  {done && (
                    <span className="absolute right-[8%] bottom-[6%] text-emerald-800" style={{ fontSize: `${u * 0.2}cqw` }}>
                      {n + 1}
                    </span>
                  )}
                </button>
              </div>
            )
          }
          return (
            <div
              key={k.id}
              className="absolute"
              style={{ left: pct(k.x, W), top: pct(k.y, H), width: pct(k.w, W), height: pct(k.h, H), padding: `${u * 0.045}cqw` }}
            >
              <div
                className={`keycap ${on ? 'keycap-on' : ''}`}
                style={{
                  borderRadius: `${u * 0.14}cqw`,
                  fontSize: `${u * 0.24}cqw`,
                  padding: `${u * 0.1}cqw ${u * 0.12}cqw`,
                  ...(on
                    ? {
                        background: `color-mix(in srgb, ${color} 42%, #fbfbfc)`,
                        borderColor: `color-mix(in srgb, ${color} 70%, #fbfbfc)`,
                        boxShadow: `0 0 ${u * 0.32}cqw ${color}, inset 0 -${u * 0.05}cqw 0 color-mix(in srgb, ${color} 55%, #9aa1ad)`,
                      }
                    : null),
                }}
              >
                {fits && <span className="keycap-label">{k.label}</span>}
              </div>
            </div>
          )
        })}
        {modules.map((m) => (
          <div
            key={m.id}
            className="absolute"
            style={{ left: pct(m.x, W), top: pct(m.y, H), width: pct(m.w, W), height: pct(m.h, H), padding: `${u * 0.045}cqw` }}
          >
            <ModuleView m={m} u={u} frame={frame} />
          </div>
        ))}
      </div>
    </div>
  )
}

function ModuleView({ m, u, frame }: { m: ModuleDef; u: number; frame: KeyboardFrame | null }) {
  if (m.type === 'matrix') {
    // 面的 id 和模块 id 对得上就用它；对不上时退回契约里的默认名 matrix
    const s: SurfaceFrame | undefined = frame?.surfaces[m.id] ?? frame?.surfaces.matrix
    const w = s?.w ?? m.cols ?? 1
    const h = s?.h ?? m.rows ?? 1
    return (
      <div className="glass grid h-full place-items-center" style={{ borderRadius: `${u * 0.16}cqw`, padding: `${u * 0.12}cqw` }}>
        <div className="h-full" style={{ aspectRatio: `${w} / ${h}`, maxWidth: '100%' }}>
          <Matrix w={w} h={h} pix={s?.pix ?? ''} gap={2} glow={5} />
        </div>
      </div>
    )
  }
  if (m.type === 'knob') {
    return (
      <div className="grid h-full place-items-center">
        <div className="knob h-full max-w-full" style={{ aspectRatio: '1' }} title="旋钮" />
      </div>
    )
  }
  if (m.type === 'macro') {
    const n = Math.max(1, m.count ?? 1)
    const vertical = m.h >= m.w
    return (
      <div className="flex h-full" style={{ flexDirection: vertical ? 'column' : 'row', gap: `${u * 0.09}cqw` }}>
        {Array.from({ length: n }, (_, i) => (
          <div key={i} className="keycap flex-1" style={{ borderRadius: `${u * 0.14}cqw` }} title="宏键" />
        ))}
      </div>
    )
  }
  // 以后新增的模块种类：先画个占位框，别让整张图因此画不出来
  return <div className="h-full rounded-md border border-dashed border-line" title={m.type} />
}
