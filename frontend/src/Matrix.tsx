import { useMemo } from 'react'

// 屏幕上的 LED 和显示器的亮度响应不一样：拖尾那几格在键盘上是「暗一点的蓝」，
// 原样画到网页上却接近全黑。按 gamma 提一下，镜像看起来才和真机一致。
const GAMMA = 0.55

/** 把设备上的 rrggbb 换成网页上看着和实物一样亮的颜色。点阵和逐键背光共用。 */
export function lift(hex: string): string {
  const ch = (i: number) => Math.round(255 * Math.pow(parseInt(hex.slice(i, i + 2), 16) / 255, GAMMA))
  return `rgb(${ch(0)} ${ch(2)} ${ch(4)})`
}

interface Props {
  w: number
  h: number
  /** 每格 rrggbb，行优先 */
  pix: string
  /** 格子间距和发光半径，大屏和缩略图差一个数量级 */
  gap: number
  glow: number
  className?: string
}

/** 点阵屏。镜像和预览共用，画法只有这一份。 */
export function Matrix({ w, h, pix, gap, glow, className }: Props) {
  const cells = useMemo(() => pix.match(/.{6}/g) ?? [], [pix])
  return (
    <div
      className={className}
      style={{ display: 'grid', gridTemplateColumns: `repeat(${w}, 1fr)`, gap, aspectRatio: `${w} / ${h}` }}
    >
      {Array.from({ length: w * h }, (_, i) => {
        const c = cells[i] ?? '000000'
        if (c === '000000') return <i key={i} className="led" />
        const color = lift(c)
        return <i key={i} className="led" style={{ background: color, boxShadow: `0 0 ${glow}px ${color}` }} />
      })}
    </div>
  )
}
