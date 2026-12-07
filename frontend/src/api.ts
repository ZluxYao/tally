// 和 tally 本地接口打交道的全部代码。类型和 internal/api 里的响应一一对应，
// 后端加字段时这里要同步。

const baked = document.querySelector<HTMLMetaElement>('meta[name="tally-token"]')?.content ?? ''
// 占位符没被替换，说明页面是 vite 开发服务器发的，token 改从环境变量取
// 只在开发构建里读：vite 会把 env 变量原样写进产物，生产构建要是也读，本机 token 就被打包进 dist 提交出去了
export const token: string = baked.startsWith('__')
  ? import.meta.env.DEV
    ? (import.meta.env.VITE_TALLY_TOKEN ?? '')
    : ''
  : baked

export interface AgentEvent {
  source: string
  kind: string
  key?: string
  at: string
}

export type ChatStatus = 'off' | 'permission' | 'waiting' | 'watching'

export interface Diag {
  claude?: ChatStatus
  chatgpt?: ChatStatus
  version: string
  uptime: string
  state: { kind: string; unread?: number; outstanding?: number; since: string | null; events: AgentEvent[] }
  sources: Record<string, string>
  device: {
    connected: boolean
    reason?: string
    device_id?: string
    warning?: string
    last_error?: string
  } | null
}

export interface Frame {
  w: number
  h: number
  /** 每格 rrggbb，行优先 */
  pix: string
  connected: boolean
}

/** 6x6 画板上的一格 [x, y]。数组顺序就是「画出来」时点亮的顺序。 */
export type Cell = [number, number]

export interface Rule {
  effect: string
  color: string
  period_ms?: number
  /** 自己画的图案；对号、叉号不带时用预设 */
  cells?: Cell[]
  /** 效果是 anim 时选的是动画库里的哪一个 */
  anim?: string
}

/** 动画库里的一个动画。名字由后端给，界面不维护这张表。 */
export interface Anim {
  id: string
  name: string
}

export interface RulesDoc {
  kinds: string[]
  effects: string[]
  anims: Anim[]
  rules: Record<string, Rule>
  /** 画板边长 */
  grid: number
  /** 对号、叉号的预设图案 */
  presets: Record<string, Cell[]>
}

export interface Preview {
  w: number
  h: number
  interval_ms: number
  frames: string[]
}

export interface Settings {
  brightness: number
  warning?: string
}

export interface Binding {
  /** 触发键，F13–F24 */
  key: string
  action: 'hold' | 'tap' | 'run' | 'none'
  /** 快捷键，例如 Ctrl+Shift+Space；hold 和 tap 用 */
  keys?: string
  /** 要运行的命令；run 用 */
  command?: string
}

export interface KeysDoc {
  bindings: Binding[]
  live: {
    supported: boolean
    reason?: string
    last_error?: string
    keys: Record<string, { pressed: boolean; last: string | null; count: number }>
  }
  triggers: string[]
  actions: string[]
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers: { Authorization: `Bearer ${token}`, ...(body ? { 'Content-Type': 'application/json' } : {}) },
      body: body ? JSON.stringify(body) : undefined,
    })
  } catch {
    throw new Error('连不上 tally，它可能已经退出了。重新打开 tally 后这里会自己恢复。')
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new Error(data?.error ?? `请求失败（${res.status}）`)
  return data as T
}

export const api = {
  desktopChat: (app: 'chatgpt' | 'claude', enabled: boolean) => call<void>('PUT', `/v1/${app}`, { enabled }),
  diag: () => call<Diag>('GET', '/v1/diag'),
  frame: () => call<Frame>('GET', '/v1/frame'),
  rules: () => call<RulesDoc>('GET', '/v1/rules'),
  saveRules: (rules: Record<string, Rule>) => call<RulesDoc>('PUT', '/v1/rules', rules),
  demo: (kind: string) => call<void>('POST', '/v1/demo', { kind, seconds: 4 }),
  settings: () => call<Settings>('GET', '/v1/settings'),
  saveSettings: (brightness: number) => call<Settings>('PUT', '/v1/settings', { brightness }),
  keys: () => call<KeysDoc>('GET', '/v1/keys'),
  saveKeys: (b: Binding[]) => call<KeysDoc>('PUT', '/v1/keys', b),
  preview: (r: Rule) => call<Preview>('POST', '/v1/preview', r),
}
