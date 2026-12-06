import { useEffect, useState } from 'react'
import type { Cell } from './api'

interface Props {
  grid: number
  color: string
  cells: Cell[]
  /** 预设图案；有的话显示「恢复预设」 */
  preset?: Cell[]
  onChange: (cells: Cell[]) => void
}

const same = (a: Cell, b: Cell) => a[0] === b[0] && a[1] === b[1]

/**
 * 逐格画图案。点一下点亮、再点一下熄灭；点亮的先后就是键盘上「画出来」的顺序，
 * 所以格子上标着序号。
 */
export function PatternEditor({ grid, color, cells, preset, onChange }: Props) {
  // 一格都没有时不能保存（后端会拒），先在本地画着，点亮第一格再提交
  const [draft, setDraft] = useState<Cell[]>(cells)
  useEffect(() => setDraft(cells), [cells])

  const commit = (next: Cell[]) => {
    setDraft(next)
    if (next.length > 0) onChange(next)
  }

  const toggle = (c: Cell) => {
    const at = draft.findIndex((d) => same(d, c))
    commit(at >= 0 ? draft.filter((_, i) => i !== at) : [...draft, c])
  }

  return (
    <div className="flex flex-wrap items-start gap-5">
      <div
        className="grid w-56 gap-1.5 rounded-xl bg-glass p-3"
        style={{ gridTemplateColumns: `repeat(${grid}, 1fr)` }}
        role="grid"
        aria-label="画板"
      >
        {Array.from({ length: grid * grid }, (_, i) => {
          const c: Cell = [i % grid, Math.floor(i / grid)]
          const order = draft.findIndex((d) => same(d, c))
          const on = order >= 0
          return (
            <button
              key={i}
              type="button"
              aria-label={`第 ${c[1] + 1} 行第 ${c[0] + 1} 列${on ? `，第 ${order + 1} 笔` : ''}`}
              aria-pressed={on}
              onClick={() => toggle(c)}
              className="led grid place-items-center text-[10px] font-semibold text-black/55 hover:outline hover:outline-white/40"
              style={on ? { background: color, boxShadow: `0 0 6px ${color}` } : undefined}
            >
              {on ? order + 1 : ''}
            </button>
          )
        })}
      </div>
      <div className="grid max-w-56 gap-3 text-sm">
        <p className="text-dim">点格子点亮，再点一次熄灭。数字是点亮的先后，键盘上就按这个顺序一格一格画出来。</p>
        {draft.length === 0 && <p className="text-amber-700">至少点亮一格才会保存。</p>}
        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            className="rounded-lg border border-line px-3 py-1.5 hover:bg-white"
            onClick={() => setDraft([])}
          >
            清空重画
          </button>
          {preset && (
            <button
              type="button"
              className="rounded-lg border border-line px-3 py-1.5 hover:bg-white"
              onClick={() => commit(preset)}
            >
              恢复预设
            </button>
          )}
        </div>
      </div>
    </div>
  )
}
