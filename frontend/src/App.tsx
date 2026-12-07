import { useCallback, useEffect, useState } from 'react'
import { api, type Diag, type Rule, type RulesDoc } from './api'
import { Effects } from './Effects'
import { Keyboard } from './Keyboard'
import { Keys } from './Keys'
import { usePoll } from './poll'
import { Sources } from './Sources'

// 页面不放进 location.hash：hash 已经被桌面版拿来传接入结果（#codex=ready、#codexError=…）
const PAGES = [
  { id: 'keyboard', name: '键盘' },
  { id: 'effects', name: '灯效' },
  { id: 'keys', name: '按键' },
  { id: 'sources', name: '来源' },
] as const
type Page = (typeof PAGES)[number]['id']

export function App() {
  const [page, setPage] = useState<Page>('keyboard')
  const [diag, diagError] = usePoll<Diag>(api.diag, 1000)
  const [doc, setDoc] = useState<RulesDoc | null>(null)
  const [notice, setNotice] = useState('')

  useEffect(() => {
    api.rules().then(setDoc, (e: Error) => setNotice(e.message))
  }, [])

  // 当前状态的灯光颜色就是界面的强调色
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

  return (
    <div className="mx-auto flex min-h-screen max-w-6xl flex-col sm:flex-row">
      <nav
        aria-label="页面"
        className="sticky top-0 z-10 flex shrink-0 gap-1 border-b border-line bg-case/90 px-3 py-2 backdrop-blur sm:h-screen sm:w-40 sm:flex-col sm:border-r sm:border-b-0 sm:px-4 sm:py-8"
      >
        <span className="hidden px-3 pb-6 text-lg font-semibold tracking-tight sm:flex sm:items-center sm:gap-2">
          <span className="tally-dot size-2.5 rounded-full" aria-hidden />
          tally
        </span>
        {PAGES.map((p) => (
          <button
            key={p.id}
            aria-current={page === p.id ? 'page' : undefined}
            onClick={() => setPage(p.id)}
            className={`flex-1 rounded-lg px-3 py-2 text-center text-sm sm:flex-none sm:text-left ${
              page === p.id ? 'bg-white font-semibold shadow-sm' : 'text-dim hover:bg-white/60 hover:text-ink'
            }`}
          >
            {p.name}
          </button>
        ))}
        <span className="mt-auto hidden px-3 text-xs leading-relaxed text-dim sm:block">
          tally {diag?.version}
          <br />
          已运行 {diag?.uptime}
        </span>
      </nav>

      <main className="min-w-0 flex-1 px-5 py-8 sm:px-10 sm:py-10">
        {notice && page !== 'effects' && (
          <p role="alert" className="mb-6 text-sm text-red-700">
            {notice}
          </p>
        )}
        {page === 'keyboard' && <Keyboard diag={diag} diagError={diagError} onNotice={setNotice} />}
        {page === 'effects' && <Effects doc={doc} notice={notice} onSave={saveRule} onError={setNotice} />}
        {page === 'keys' && <Keys />}
        {page === 'sources' && <Sources diag={diag} />}
      </main>
    </div>
  )
}
