import { useEffect, useState, type Dispatch, type SetStateAction } from 'react'

/**
 * 每隔 ms 调一次 fn。上一次还没回来就不发下一次，免得 tally 卡住时请求越堆越多。
 *
 * 页面隐藏（最小化、切到别的标签页）时停下：帧轮询一秒十几次，没人看时没必要让
 * tally 一直渲染给空气看。重新可见时立刻补一次。
 *
 * fn 必须是稳定的引用（模块级函数或 useCallback），否则每次渲染都会重启轮询。
 */
export function usePoll<T>(
  fn: () => Promise<T>,
  ms: number,
  enabled = true,
): [T | null, Error | null, Dispatch<SetStateAction<T | null>>] {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<Error | null>(null)
  useEffect(() => {
    if (!enabled) return
    let alive = true
    let timer = 0
    let inflight = false
    const tick = async () => {
      timer = 0
      if (document.hidden) return
      inflight = true
      try {
        const v = await fn()
        if (alive) (setData(v), setError(null))
      } catch (e) {
        if (alive) setError(e as Error)
      }
      inflight = false
      if (alive && !document.hidden) timer = window.setTimeout(tick, ms)
    }
    const wake = () => {
      if (alive && !document.hidden && !timer && !inflight) tick()
    }
    document.addEventListener('visibilitychange', wake)
    tick()
    return () => {
      alive = false
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', wake)
    }
  }, [fn, ms, enabled])
  return [data, error, setData]
}
